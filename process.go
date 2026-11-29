package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

type PROCESSENTRY32W struct {
	DwSize              uint32
	CntUsage            uint32
	Th32ProcessID       uint32
	Th32DefaultHeapID   uintptr
	Th32ModuleID        uint32
	CntThreads          uint32
	Th32ParentProcessID uint32
	PcPriClassBase      int32
	DwFlags             uint32
	SzExeFile           [260]uint16
}

type processSnapshot struct {
	parentMap map[uint32]uint32
	nameMap   map[uint32]string
}

func buildProcessSnapshot() processSnapshot {
	snap := processSnapshot{
		parentMap: make(map[uint32]uint32),
		nameMap:   make(map[uint32]string),
	}
	const TH32CS_SNAPPROCESS = 0x00000002
	h, _, _ := procCreateToolhelp32Snapshot.Call(TH32CS_SNAPPROCESS, 0)
	if h == 0 || h == ^uintptr(0) {
		return snap
	}
	defer procCloseHandle.Call(h)

	var pe PROCESSENTRY32W
	pe.DwSize = uint32(unsafe.Sizeof(pe))
	ret, _, _ := procProcess32First.Call(h, uintptr(unsafe.Pointer(&pe)))
	for ret != 0 {
		name := strings.ToLower(filepath.Base(syscall.UTF16ToString(pe.SzExeFile[:])))
		snap.parentMap[pe.Th32ProcessID] = pe.Th32ParentProcessID
		snap.nameMap[pe.Th32ProcessID] = name
		ret, _, _ = procProcess32Next.Call(h, uintptr(unsafe.Pointer(&pe)))
	}
	return snap
}

func (snap *processSnapshot) walkAncestors(pid uint32, fn func(currPid uint32, name string) bool) {
	if pid == 0 || pid == 4 {
		return
	}
	curr := pid
	for visited := 0; curr != 0 && curr != 4 && visited < 16; visited++ {
		name, ok := snap.nameMap[curr]
		if !ok {
			name = getProcessName(curr)
		}
		if fn(curr, name) {
			return
		}
		parent, hasParent := snap.parentMap[curr]
		if !hasParent || parent == curr || parent == 0 || parent == 4 {
			break
		}
		curr = parent
	}
}

func (snap *processSnapshot) isDescendantOf(pid uint32, targetProc string) bool {
	targetProc = strings.ToLower(strings.TrimSpace(targetProc))
	if targetProc == "" {
		return false
	}
	targetBase := strings.TrimSuffix(targetProc, ".exe")
	matched := false
	snap.walkAncestors(pid, func(_ uint32, name string) bool {
		if name != "" && (strings.EqualFold(name, targetProc) || strings.EqualFold(strings.TrimSuffix(name, ".exe"), targetBase)) {
			matched = true
			return true
		}
		return false
	})
	return matched
}

func (snap *processSnapshot) getRootAppName(pid uint32) string {
	bestName := ""
	snap.walkAncestors(pid, func(_ uint32, name string) bool {
		if name != "" && !isIgnoredExternalApp(name) {
			bestName = name
		}
		return false
	})
	if bestName != "" {
		return bestName
	}
	return getProcessName(pid)
}

func (snap *processSnapshot) findManagedAncestor(pid uint32, managed map[string]bool) string {
	if len(managed) == 0 {
		return ""
	}
	found := ""
	snap.walkAncestors(pid, func(_ uint32, name string) bool {
		if name == "" {
			return false
		}
		nameBase := strings.TrimSuffix(name, ".exe")
		for p := range managed {
			if strings.EqualFold(name, p) || strings.EqualFold(nameBase, strings.TrimSuffix(p, ".exe")) {
				found = strings.ToLower(strings.TrimSpace(p))
				return true
			}
		}
		return false
	})
	return found
}

func getProcNameByToolhelp(pid uint32) string {
	const TH32CS_SNAPPROCESS = 0x00000002
	h, _, _ := procCreateToolhelp32Snapshot.Call(TH32CS_SNAPPROCESS, 0)
	if h == 0 || h == ^uintptr(0) {
		return ""
	}
	defer procCloseHandle.Call(h)

	var pe PROCESSENTRY32W
	pe.DwSize = uint32(unsafe.Sizeof(pe))
	ret, _, _ := procProcess32First.Call(h, uintptr(unsafe.Pointer(&pe)))
	for ret != 0 {
		if pe.Th32ProcessID == pid {
			return syscall.UTF16ToString(pe.SzExeFile[:])
		}
		ret, _, _ = procProcess32Next.Call(h, uintptr(unsafe.Pointer(&pe)))
	}
	return ""
}

func getProcessName(pid uint32) string {
	if pid == 0 || pid == 4 {
		return "system"
	}
	if pid == uint32(os.Getpid()) {
		return "automute.exe"
	}
	const PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
	h, _, _ := procOpenProcess.Call(PROCESS_QUERY_LIMITED_INFORMATION, 0, uintptr(pid))
	if h != 0 {
		var buf [1024]uint16
		size := uint32(len(buf))
		ret, _, _ := procQueryFullProcessImageName.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		procCloseHandle.Call(h)
		if ret != 0 {
			return strings.ToLower(filepath.Base(syscall.UTF16ToString(buf[:size])))
		}
	}
	if name := getProcNameByToolhelp(pid); name != "" {
		return strings.ToLower(filepath.Base(name))
	}
	return fmt.Sprintf("[elevated:%d]", pid)
}

var (
	uwpEnumMu       sync.Mutex
	uwpEnumHostPid  uint32
	uwpEnumFound    string
	uwpEnumFoundPid uint32
	uwpChildEnumCb  = syscall.NewCallback(func(childHwnd uintptr, _ uintptr) uintptr {
		var childPid uint32
		procGetWindowThreadProcId.Call(childHwnd, uintptr(unsafe.Pointer(&childPid)))
		if childPid != 0 && childPid != uwpEnumHostPid {
			name := getProcessName(childPid)
			if name != "" && name != "applicationframehost.exe" && !strings.HasPrefix(name, "[") {
				uwpEnumFound = name
				uwpEnumFoundPid = childPid
				return 0
			}
		}
		return 1
	})
)

func resolveProcessInfoFromWindow(hwnd uintptr) (string, uint32) {
	if hwnd == 0 {
		return "system", 0
	}
	var pid uint32
	procGetWindowThreadProcId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == uint32(os.Getpid()) {
		return "automute.exe", pid
	}
	name := getProcessName(pid)
	if name == "applicationframehost.exe" {
		uwpEnumMu.Lock()
		uwpEnumHostPid = pid
		uwpEnumFound = ""
		uwpEnumFoundPid = 0
		procEnumChildWindows.Call(hwnd, uwpChildEnumCb, 0)
		found := uwpEnumFound
		foundPid := uwpEnumFoundPid
		uwpEnumMu.Unlock()
		if found != "" {
			name = found
			if foundPid != 0 {
				pid = foundPid
			}
		}
	}
	if isIgnoredExternalApp(name) {
		return name, pid
	}
	if strings.EqualFold(name, "msedgewebview2.exe") {
		snap := buildProcessSnapshot()
		if root := snap.getRootAppName(pid); root != "" && !strings.EqualFold(root, "msedgewebview2.exe") {
			return root, pid
		}
	}
	return name, pid
}

func cleanProcessName(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return ""
	}
	name = filepath.Base(name)
	name = strings.Trim(name, `/\ `)
	if name == "" || strings.Trim(name, ".") == "" || name == ".exe" || strings.Contains(name, ":") {
		return ""
	}
	if !strings.HasSuffix(name, ".exe") {
		name += ".exe"
	}
	if name == ".exe" {
		return ""
	}
	return name
}

func isIgnoredExternalApp(name string) bool {
	if name == "" || strings.HasPrefix(name, "[") {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == ".exe" {
		return true
	}
	baseSelf := strings.TrimSuffix(app.selfName, ".exe")
	if lower == app.selfName || (baseSelf != "" && (lower == baseSelf || lower == baseSelf+".exe")) {
		return true
	}
	if lower == "system" || lower == "system.exe" || lower == "automute.exe" || lower == "automute" {
		return true
	}
	if len(app.ignored) > 0 {
		return app.ignored[lower] || app.ignored[strings.TrimSuffix(lower, ".exe")] || app.ignored[lower+".exe"]
	}
	for _, def := range defaultIgnoredProcesses {
		if lower == def || lower == strings.TrimSuffix(def, ".exe") {
			return true
		}
	}
	return false
}
