package main

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed app.ico
var embeddedIconBytes []byte

// Win32 API DLLs
var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modOle32    = syscall.NewLazyDLL("ole32.dll")
	modComdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")

	// User32
	procDefWindowProc            = modUser32.NewProc("DefWindowProcW")
	procRegisterClassEx          = modUser32.NewProc("RegisterClassExW")
	procCreateWindowEx           = modUser32.NewProc("CreateWindowExW")
	procShowWindow               = modUser32.NewProc("ShowWindow")
	procUpdateWindow             = modUser32.NewProc("UpdateWindow")
	procSetForegroundWindow      = modUser32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = modUser32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcId    = modUser32.NewProc("GetWindowThreadProcessId")
	procEnumChildWindows         = modUser32.NewProc("EnumChildWindows")
	procPostQuitMessage          = modUser32.NewProc("PostQuitMessage")
	procGetMessage               = modUser32.NewProc("GetMessageW")
	procTranslateMessage         = modUser32.NewProc("TranslateMessage")
	procDispatchMessage          = modUser32.NewProc("DispatchMessageW")
	procPostMessage              = modUser32.NewProc("PostMessageW")
	procSendMessage              = modUser32.NewProc("SendMessageW")
	procSetWinEventHook          = modUser32.NewProc("SetWinEventHook")
	procUnhookWinEvent           = modUser32.NewProc("UnhookWinEvent")
	procGetCursorPos             = modUser32.NewProc("GetCursorPos")
	procCreatePopupMenu          = modUser32.NewProc("CreatePopupMenu")
	procAppendMenu               = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu           = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu              = modUser32.NewProc("DestroyMenu")
	procLoadImage                = modUser32.NewProc("LoadImageW")
	procLoadIcon                 = modUser32.NewProc("LoadIconW")
	procCreateIconFromResourceEx = modUser32.NewProc("CreateIconFromResourceEx")
	procMessageBox               = modUser32.NewProc("MessageBoxW")
	procSetWindowText            = modUser32.NewProc("SetWindowTextW")
	procGetWindowText            = modUser32.NewProc("GetWindowTextW")
	procSetTimer                 = modUser32.NewProc("SetTimer")
	procKillTimer                = modUser32.NewProc("KillTimer")
	procDestroyWindow            = modUser32.NewProc("DestroyWindow")
	procLoadCursor               = modUser32.NewProc("LoadCursorW")
	procFindWindow               = modUser32.NewProc("FindWindowW")

	// Gdi32
	procCreateFont     = modGdi32.NewProc("CreateFontW")
	procGetStockObject = modGdi32.NewProc("GetStockObject")

	// Shell32
	procShellNotifyIcon = modShell32.NewProc("Shell_NotifyIconW")
	procShellExecute    = modShell32.NewProc("ShellExecuteW")

	// Kernel32
	procGetModuleHandle           = modKernel32.NewProc("GetModuleHandleW")
	procOpenProcess               = modKernel32.NewProc("OpenProcess")
	procCloseHandle               = modKernel32.NewProc("CloseHandle")
	procQueryFullProcessImageName = modKernel32.NewProc("QueryFullProcessImageNameW")
	procCreateToolhelp32Snapshot  = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32First            = modKernel32.NewProc("Process32FirstW")
	procProcess32Next             = modKernel32.NewProc("Process32NextW")
	procCreateMutex               = modKernel32.NewProc("CreateMutexW")

	// Comdlg32
	procGetOpenFileName = modComdlg32.NewProc("GetOpenFileNameW")

	// Advapi32 (Registry Autostart)
	procRegOpenKeyEx    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegSetValueEx   = modAdvapi32.NewProc("RegSetValueExW")
	procRegDeleteValue  = modAdvapi32.NewProc("RegDeleteValueW")
	procRegQueryValueEx = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey     = modAdvapi32.NewProc("RegCloseKey")

	// Ole32
	procCoInitialize   = modOle32.NewProc("CoInitializeEx")
	procCoCreateInst   = modOle32.NewProc("CoCreateInstance")
	procCoUninitialize = modOle32.NewProc("CoUninitialize")
	procCoTaskMemFree  = modOle32.NewProc("CoTaskMemFree")
)

// Win32 Constants
const (
	WS_OVERLAPPEDWINDOW = 0x00CF0000
	WS_VISIBLE          = 0x10000000
	WS_CHILD            = 0x40000000
	WS_BORDER           = 0x00800000
	WS_VSCROLL          = 0x00200000
	WS_THICKFRAME       = 0x00040000
	WS_MAXIMIZEBOX      = 0x00010000
	ES_AUTOHSCROLL      = 0x00000080

	BS_AUTOCHECKBOX = 0x00000003
	BS_PUSHBUTTON   = 0x00000000
	LBS_NOTIFY      = 0x00000001
	LB_ADDSTRING    = 0x0180
	LB_RESETCONTENT = 0x0184
	LB_GETCURSEL    = 0x0188
	LB_GETTEXT      = 0x0189
	BM_SETCHECK     = 0x00F1
	BST_CHECKED     = 0x0001
	BST_UNCHECKED   = 0x0000

	WM_DESTROY         = 0x0002
	WM_ACTIVATE        = 0x0006
	WM_CLOSE           = 0x0010
	WM_QUERYENDSESSION = 0x0011
	WM_ENDSESSION      = 0x0016
	WM_COMMAND         = 0x0111
	WM_TIMER           = 0x0113
	WM_SETFONT         = 0x0030
	WM_APP             = 0x8000
	WM_TRAYICON        = WM_APP + 1
	WM_LBUTTONUP       = 0x0202
	WM_LBUTTONDBL      = 0x0203
	WM_RBUTTONUP       = 0x0205

	IDT_FOCUS_TIMER = 1

	SW_HIDE    = 0
	SW_SHOW    = 5
	SW_RESTORE = 9

	NIM_ADD    = 0x00000000
	NIM_DELETE = 0x00000002

	NIF_MESSAGE = 0x00000001
	NIF_ICON    = 0x00000002
	NIF_TIP     = 0x00000004

	MF_STRING    = 0x00000000
	MF_SEPARATOR = 0x00000800
	MF_CHECKED   = 0x00000008

	TPM_BOTTOMALIGN = 0x0020
	TPM_RIGHTALIGN  = 0x0008

	EVENT_SYSTEM_FOREGROUND = 0x0003
	WINEVENT_OUTOFCONTEXT   = 0x0000
	WINEVENT_SKIPOWNPROCESS = 0x0002

	IMAGE_ICON      = 1
	LR_LOADFROMFILE = 0x0010
	LR_DEFAULTSIZE  = 0x0040

	IDI_APPLICATION = 32512
	IDC_ARROW       = 32512

	HKEY_CURRENT_USER = 0x80000001
	KEY_READ          = 0x20019
	KEY_WRITE         = 0x20006
	REG_SZ            = 1

	ERROR_ACCESS_DENIED  = 5
	ERROR_ALREADY_EXISTS = 183

	OFN_EXPLORER      = 0x00080000
	OFN_FILEMUSTEXIST = 0x00001000
	OFN_PATHMUSTEXIST = 0x00000800
	OFN_NOCHANGEDIR   = 0x00000008

	// Win32 MessageBox & Static Constants
	MB_OK              = 0x00000000
	MB_OKCANCEL        = 0x00000001
	MB_YESNO           = 0x00000004
	MB_ICONERROR       = 0x00000010
	MB_ICONQUESTION    = 0x00000020
	MB_ICONWARNING     = 0x00000030
	MB_ICONINFORMATION = 0x00000040
	MB_DEFBUTTON2      = 0x00000100

	IDOK     = 1
	IDCANCEL = 2
	IDYES    = 6
	IDNO     = 7

	SS_LEFT   = 0x00000000
	SS_CENTER = 0x00000001
	SS_RIGHT  = 0x00000002
)

// UI Control IDs
const (
	IDC_LST_MANAGED = 101 + iota
	IDC_EDT_PROCESS
	IDC_BTN_BROWSE
	IDC_BTN_ADD
	IDC_BTN_ADDFG
	IDC_BTN_REMOVE
	IDC_BTN_CLEAR
	IDC_BTN_OPEN_CONFIG
	IDC_BTN_RESET_AUDIO
	IDC_CHK_ENABLE
	IDC_CHK_FADE
	IDC_CHK_AUTOSTART
	IDC_LBL_STATUS
	IDC_LBL_COUNT
)

// Tray Menu IDs
const (
	IDM_TRAY_SHOW = 201 + iota
	IDM_TRAY_TOGGLE
	IDM_TRAY_FADE
	IDM_TRAY_AUTOSTART
	IDM_TRAY_EXIT
)

type GUID [16]byte

var (
	CLSID_MMDeviceEnumerator  = GUID{149, 3, 222, 188, 47, 229, 124, 70, 142, 61, 196, 87, 146, 145, 105, 46}
	IID_IMMDeviceEnumerator   = GUID{210, 100, 86, 169, 20, 150, 53, 79, 167, 70, 222, 141, 182, 54, 23, 230}
	IID_IAudioSessionManager2 = GUID{160, 153, 170, 119, 214, 27, 79, 72, 139, 199, 44, 101, 76, 154, 155, 111}
	IID_ISimpleAudioVolume    = GUID{152, 84, 206, 135, 214, 104, 229, 68, 146, 21, 109, 164, 126, 248, 131, 216}
	IID_IChannelAudioVolume   = GUID{0x61, 0x88, 0x15, 0x1C, 0x33, 0xB5, 0x30, 0x4B, 0xB1, 0xCF, 0xE8, 0x53, 0xE5, 0x1C, 0x59, 0xB8}
	IID_IAudioSessionControl2 = GUID{136, 255, 183, 191, 57, 114, 201, 79, 143, 162, 7, 201, 80, 190, 156, 109}
)

type POINT struct {
	X, Y int32
}

type MSG struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type NOTIFYICONDATAW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	TimeoutOrVersion uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         GUID
	HBalloonIcon     uintptr
}

type OPENFILENAMEW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}

var defaultIgnoredProcesses = []string{
	"applicationframehost.exe",
	"explorer.exe",
	"searchhost.exe",
	"shellexperiencehost.exe",
	"shellhost.exe",
	"startmenuexperiencehost.exe",
	"systemsettings.exe",
}

type ConfigData struct {
	Enabled          bool     `json:"enabled"`
	Fade             bool     `json:"fade"`
	Processes        []string `json:"processes"`
	IgnoredProcesses []string `json:"ignored_processes"`
}

type App struct {
	config            ConfigData
	configPath        string
	lastConfigModTime time.Time
	managed           map[string]bool
	ignored           map[string]bool
	currentFg         string
	externalFg        string // Tracks the most recent non-AutoMute foreground application
	lastSuggestedFg   string // Tracks last auto-filled text in edtProcess
	selfName          string // Lowercased name of AutoMute executable

	hwnd   uintptr
	nid    NOTIFYICONDATAW
	hHook  uintptr
	hMutex uintptr
	exited bool

	// UI Controls (only dynamic controls requiring runtime access)
	lstManaged uintptr
	edtProcess uintptr
	btnAddFg   uintptr
	chkEnable  uintptr
	chkFade    uintptr
	chkAuto    uintptr
	lblStatus  uintptr
	lblCount   uintptr

	// Fade Concurrency State
	fadeMu  sync.Mutex
	fadeSeq map[string]uint64

	// Per-session Channel Volume & Fallback Mute State (preserves user's MasterVolume in Windows Mixer)
	audioOpMu       sync.Mutex
	volMu           sync.Mutex
	sessionBases    map[string][]float32
	sessionProc     map[string]string
	touchedSessions map[string]string
	fallbackMuted   map[string]bool
}

var app = App{
	fadeSeq:         make(map[string]uint64),
	ignored:         make(map[string]bool),
	sessionBases:    make(map[string][]float32),
	sessionProc:     make(map[string]string),
	touchedSessions: make(map[string]string),
	fallbackMuted:   make(map[string]bool),
}

func callCOM(obj uintptr, index int, args ...uintptr) (uintptr, uintptr, error) {
	if obj == 0 {
		return 0, 0, syscall.EINVAL
	}
	pObj := *(***[100]uintptr)(unsafe.Pointer(&obj))
	if pObj == nil {
		return 0, 0, syscall.EINVAL
	}
	pVtbl := *pObj
	if pVtbl == nil {
		return 0, 0, syscall.EINVAL
	}
	method := pVtbl[index]
	allArgs := make([]uintptr, 1+len(args))
	allArgs[0] = obj
	copy(allArgs[1:], args)
	return syscall.SyscallN(method, allArgs...)
}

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
	parentMap map[uint32]uint32 // childPid -> parentPid
	nameMap   map[uint32]string // pid -> lowercase process name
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

func (snap *processSnapshot) isDescendantOf(pid uint32, targetProc string) bool {
	targetProc = strings.ToLower(strings.TrimSpace(targetProc))
	if targetProc == "" {
		return false
	}
	curr := pid
	visited := 0
	for curr != 0 && curr != 4 && visited < 16 {
		name, ok := snap.nameMap[curr]
		if !ok {
			name = getProcessName(curr)
		}
		if name != "" {
			if strings.EqualFold(name, targetProc) || strings.EqualFold(strings.TrimSuffix(name, ".exe"), strings.TrimSuffix(targetProc, ".exe")) {
				return true
			}
		}
		parent, hasParent := snap.parentMap[curr]
		if !hasParent || parent == curr || parent == 0 || parent == 4 {
			break
		}
		curr = parent
		visited++
	}
	return false
}

func (snap *processSnapshot) getRootAppName(pid uint32) string {
	curr := pid
	visited := 0
	bestName := ""
	for curr != 0 && curr != 4 && visited < 16 {
		name, ok := snap.nameMap[curr]
		if !ok {
			name = getProcessName(curr)
		}
		if name != "" && !isIgnoredExternalApp(name) {
			bestName = name
		}
		parent, hasParent := snap.parentMap[curr]
		if !hasParent || parent == curr || parent == 0 || parent == 4 {
			break
		}
		curr = parent
		visited++
	}
	if bestName != "" {
		return bestName
	}
	return getProcessName(pid)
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
			path := syscall.UTF16ToString(buf[:size])
			return strings.ToLower(filepath.Base(path))
		}
	}
	// Fallback to Toolhelp32 snapshot for elevated/protected processes
	if name := getProcNameByToolhelp(pid); name != "" {
		return strings.ToLower(filepath.Base(name))
	}
	return fmt.Sprintf("[elevated:%d]", pid)
}

var (
	uwpEnumMu      sync.Mutex
	uwpEnumHostPid uint32
	uwpEnumFound   string
	uwpChildEnumCb = syscall.NewCallback(func(childHwnd uintptr, _ uintptr) uintptr {
		var childPid uint32
		procGetWindowThreadProcId.Call(childHwnd, uintptr(unsafe.Pointer(&childPid)))
		if childPid != 0 && childPid != uwpEnumHostPid {
			name := getProcessName(childPid)
			if name != "" && name != "applicationframehost.exe" && !strings.HasPrefix(name, "[") {
				uwpEnumFound = name
				return 0
			}
		}
		return 1
	})
)

func getForegroundProcess() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "system"
	}
	var pid uint32
	procGetWindowThreadProcId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == uint32(os.Getpid()) {
		return "automute.exe"
	}
	name := getProcessName(pid)
	if name == "applicationframehost.exe" {
		uwpEnumMu.Lock()
		uwpEnumHostPid = pid
		uwpEnumFound = ""
		procEnumChildWindows.Call(hwnd, uwpChildEnumCb, 0)
		found := uwpEnumFound
		uwpEnumMu.Unlock()
		if found != "" {
			name = found
		}
	}
	if isIgnoredExternalApp(name) {
		return name
	}
	// If the foreground window belongs to an embedded child renderer (such as msedgewebview2.exe),
	// trace up to its parent/root user-facing application name.
	if strings.EqualFold(name, "msedgewebview2.exe") {
		snap := buildProcessSnapshot()
		if root := snap.getRootAppName(pid); root != "" && !strings.EqualFold(root, "msedgewebview2.exe") {
			return root
		}
	}
	return name
}

// Registry Autostart Operations
const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

func isAutostartEnabled() bool {
	var hKey uintptr
	keyNamePtr := syscall.StringToUTF16Ptr(runKeyPath)
	ret, _, _ := procRegOpenKeyEx.Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(keyNamePtr)), 0, KEY_READ, uintptr(unsafe.Pointer(&hKey)))
	if ret != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr := syscall.StringToUTF16Ptr("AutoMute")
	var valType uint32
	ret, _, _ = procRegQueryValueEx.Call(hKey, uintptr(unsafe.Pointer(valNamePtr)), 0, uintptr(unsafe.Pointer(&valType)), 0, 0)
	return ret == 0
}

func setAutostart(enable bool) {
	var hKey uintptr
	keyNamePtr := syscall.StringToUTF16Ptr(runKeyPath)
	ret, _, _ := procRegOpenKeyEx.Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(keyNamePtr)), 0, KEY_WRITE, uintptr(unsafe.Pointer(&hKey)))
	if ret != 0 {
		return
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr := syscall.StringToUTF16Ptr("AutoMute")
	if enable {
		exePath, err := os.Executable()
		if err != nil {
			return
		}
		valBytes := syscall.StringToUTF16(fmt.Sprintf("\"%s\" --minimized", exePath))
		procRegSetValueEx.Call(
			hKey,
			uintptr(unsafe.Pointer(valNamePtr)),
			0,
			REG_SZ,
			uintptr(unsafe.Pointer(&valBytes[0])),
			uintptr(len(valBytes)*2),
		)
	} else {
		procRegDeleteValue.Call(hKey, uintptr(unsafe.Pointer(valNamePtr)))
	}
}

func shouldStartMinimized(args []string) bool {
	for _, arg := range args {
		lower := strings.ToLower(strings.TrimSpace(arg))
		if lower == "--minimized" || lower == "-minimized" || lower == "--silent" || lower == "-silent" || lower == "--tray" || lower == "-tray" || lower == "/minimized" || lower == "/silent" {
			return true
		}
	}
	return false
}

func (a *App) loadConfig() {
	a.managed = make(map[string]bool)
	a.ignored = make(map[string]bool)
	if fi, err := os.Stat(a.configPath); err == nil {
		a.lastConfigModTime = fi.ModTime()
	}
	data, err := os.ReadFile(a.configPath)
	if err == nil {
		var cfg ConfigData
		if err := json.Unmarshal(data, &cfg); err == nil {
			a.config = cfg

			// 1. Populate & sanitize IgnoredProcesses
			needSave := false
			if len(cfg.IgnoredProcesses) == 0 {
				cfg.IgnoredProcesses = append([]string(nil), defaultIgnoredProcesses...)
				needSave = true
			}

			cleanIgnored := make([]string, 0, len(cfg.IgnoredProcesses))
			for _, ip := range cfg.IgnoredProcesses {
				cip := cleanProcessName(ip)
				if cip != "" {
					a.ignored[cip] = true
					a.ignored[strings.TrimSuffix(cip, ".exe")] = true
					cleanIgnored = append(cleanIgnored, cip)
				}
			}
			sort.Strings(cleanIgnored)
			a.config.IgnoredProcesses = cleanIgnored

			// 2. Populate & sanitize Processes
			cleanProcs := make([]string, 0, len(cfg.Processes))
			for _, p := range cfg.Processes {
				cp := cleanProcessName(p)
				if cp != "" && !isIgnoredExternalApp(cp) {
					a.managed[cp] = true
					cleanProcs = append(cleanProcs, cp)
				}
			}
			sort.Strings(cleanProcs)
			a.config.Processes = cleanProcs

			if needSave {
				a.saveConfig()
			}
			return
		}
	}

	a.config = ConfigData{
		Enabled:          true,
		Fade:             true,
		Processes:        []string{"msedge.exe"},
		IgnoredProcesses: append([]string(nil), defaultIgnoredProcesses...),
	}
	a.managed["msedge.exe"] = true
	for _, ip := range defaultIgnoredProcesses {
		a.ignored[ip] = true
		a.ignored[strings.TrimSuffix(ip, ".exe")] = true
	}
	if os.IsNotExist(err) {
		a.saveConfig()
	}
}

func (a *App) saveConfig() {
	procs := make([]string, 0, len(a.managed))
	for p := range a.managed {
		procs = append(procs, p)
	}
	sort.Strings(procs)
	a.config.Processes = procs

	if len(a.config.IgnoredProcesses) == 0 {
		a.config.IgnoredProcesses = append([]string(nil), defaultIgnoredProcesses...)
	}

	if data, err := json.MarshalIndent(a.config, "", "    "); err == nil {
		if dir := filepath.Dir(a.configPath); dir != "" {
			_ = os.MkdirAll(dir, 0755)
		}
		if err := os.WriteFile(a.configPath, data, 0644); err == nil {
			if fi, err := os.Stat(a.configPath); err == nil {
				a.lastConfigModTime = fi.ModTime()
			}
		}
	}
}

func (a *App) checkReloadConfig() {
	if a.configPath == "" {
		return
	}
	fi, err := os.Stat(a.configPath)
	if err != nil {
		return
	}
	if !fi.ModTime().Equal(a.lastConfigModTime) {
		oldManaged := a.managed
		a.loadConfig()
		for p := range oldManaged {
			if !a.managed[p] {
				a.cancelFade(p)
				a.setProcessVolume(p, 1.0)
				a.clearSessionStateForProc(p)
			}
		}
		a.applyMuteState(a.config.Fade)
		a.refreshListBox()
	}
}

func readUTF16Ptr(p *uint16) string {
	if p == nil {
		return ""
	}
	arr := (*[2048]uint16)(unsafe.Pointer(p))
	n := 0
	for n < len(arr) && arr[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(arr[:n])
}

func collectActiveRenderDevices(pEnum uintptr) []uintptr {
	const (
		eRender             = 0
		DEVICE_STATE_ACTIVE = 0x00000001
	)
	var devs []uintptr
	var pCollection uintptr
	hr, _, _ := callCOM(pEnum, 3, eRender, DEVICE_STATE_ACTIVE, uintptr(unsafe.Pointer(&pCollection)))
	if int32(hr) >= 0 && pCollection != 0 {
		var devCount uint32
		hrCnt, _, _ := callCOM(pCollection, 3, uintptr(unsafe.Pointer(&devCount)))
		if int32(hrCnt) >= 0 && devCount > 0 {
			for i := uint32(0); i < devCount; i++ {
				var pDev uintptr
				hrItem, _, _ := callCOM(pCollection, 4, uintptr(i), uintptr(unsafe.Pointer(&pDev)))
				if int32(hrItem) >= 0 && pDev != 0 {
					devs = append(devs, pDev)
				}
			}
		}
		callCOM(pCollection, 2)
	}
	if len(devs) > 0 {
		return devs
	}

	// Fallback to default endpoint if EnumAudioEndpoints returns nothing
	var pDev uintptr
	hr, _, _ = callCOM(pEnum, 4, 0, 1, uintptr(unsafe.Pointer(&pDev)))
	if int32(hr) < 0 || pDev == 0 {
		hr, _, _ = callCOM(pEnum, 4, 0, 0, uintptr(unsafe.Pointer(&pDev)))
	}
	if int32(hr) >= 0 && pDev != 0 {
		devs = append(devs, pDev)
	}
	return devs
}

// iterateAllAudioSessions enumerates all WASAPI sessions across active render endpoints.
func iterateAllAudioSessions(fn func(sessionKey string, pid uint32, snap *processSnapshot, pChanVol uintptr, pSimpleVol uintptr)) {
	var pEnum uintptr
	hr, _, _ := procCoCreateInst.Call(
		uintptr(unsafe.Pointer(&CLSID_MMDeviceEnumerator)),
		0,
		1,
		uintptr(unsafe.Pointer(&IID_IMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&pEnum)),
	)
	if int32(hr) < 0 || pEnum == 0 {
		return
	}
	defer callCOM(pEnum, 2)

	devs := collectActiveRenderDevices(pEnum)
	if len(devs) == 0 {
		return
	}
	defer func() {
		for _, pDev := range devs {
			callCOM(pDev, 2)
		}
	}()

	snap := buildProcessSnapshot()

	for _, pDev := range devs {
		var pMgr uintptr
		hr, _, _ = callCOM(pDev, 3, uintptr(unsafe.Pointer(&IID_IAudioSessionManager2)), 1, 0, uintptr(unsafe.Pointer(&pMgr)))
		if int32(hr) < 0 || pMgr == 0 {
			continue
		}

		var pSessEnum uintptr
		hr, _, _ = callCOM(pMgr, 5, uintptr(unsafe.Pointer(&pSessEnum)))
		if int32(hr) < 0 || pSessEnum == 0 {
			callCOM(pMgr, 2)
			continue
		}

		var count int32
		callCOM(pSessEnum, 3, uintptr(unsafe.Pointer(&count)))
		for i := int32(0); i < count; i++ {
			var pSessCtrl uintptr
			callCOM(pSessEnum, 4, uintptr(i), uintptr(unsafe.Pointer(&pSessCtrl)))
			if pSessCtrl == 0 {
				continue
			}

			var pCtrl2 uintptr
			hr, _, _ = callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_IAudioSessionControl2)), uintptr(unsafe.Pointer(&pCtrl2)))
			if int32(hr) < 0 || pCtrl2 == 0 {
				callCOM(pSessCtrl, 2)
				continue
			}
			var pid uint32
			callCOM(pCtrl2, 14, uintptr(unsafe.Pointer(&pid)))

			var pInstId *uint16
			var sessionKey string
			hrInst, _, _ := callCOM(pCtrl2, 13, uintptr(unsafe.Pointer(&pInstId)))
			if int32(hrInst) >= 0 && pInstId != nil {
				sessionKey = readUTF16Ptr(pInstId)
				procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pInstId)))
			}
			if sessionKey == "" {
				sessionKey = fmt.Sprintf("pid:%d", pid)
			}

			var pChanVol uintptr
			hrCV, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_IChannelAudioVolume)), uintptr(unsafe.Pointer(&pChanVol)))
			if int32(hrCV) < 0 {
				pChanVol = 0
			}
			var pSimpleVol uintptr
			hrSV, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_ISimpleAudioVolume)), uintptr(unsafe.Pointer(&pSimpleVol)))
			if int32(hrSV) < 0 {
				pSimpleVol = 0
			}

			if pChanVol != 0 || pSimpleVol != 0 {
				fn(sessionKey, pid, &snap, pChanVol, pSimpleVol)
			}
			if pChanVol != 0 {
				callCOM(pChanVol, 2)
			}
			if pSimpleVol != 0 {
				callCOM(pSimpleVol, 2)
			}

			callCOM(pCtrl2, 2)
			callCOM(pSessCtrl, 2)
		}

		callCOM(pSessEnum, 2)
		callCOM(pMgr, 2)
	}
}

// iterateProcessAudioSessions enumerates WASAPI sessions across active render endpoints
// and invokes fn with sessionKey, IChannelAudioVolume, and ISimpleAudioVolume for matching processes.
func iterateProcessAudioSessions(targetProc string, fn func(sessionKey string, pChanVol uintptr, pSimpleVol uintptr)) {
	iterateAllAudioSessions(func(sessionKey string, pid uint32, snap *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		if snap.isDescendantOf(pid, targetProc) {
			fn(sessionKey, pChanVol, pSimpleVol)
		}
	})
}

// iterateProcessAudioVolumes enumerates WASAPI sessions and invokes fn with ISimpleAudioVolume for matching processes.
func iterateProcessAudioVolumes(targetProc string, fn func(pVol uintptr)) {
	iterateProcessAudioSessions(targetProc, func(_ string, _ uintptr, pSimpleVol uintptr) {
		if pSimpleVol != 0 {
			fn(pSimpleVol)
		}
	})
}

func readChannelVolumes(pChanVol uintptr) ([]float32, bool) {
	if pChanVol == 0 {
		return nil, false
	}
	var chCount uint32
	hr, _, _ := callCOM(pChanVol, 3, uintptr(unsafe.Pointer(&chCount)))
	if int32(hr) < 0 || chCount == 0 || chCount > 64 {
		return nil, false
	}
	vols := make([]float32, chCount)
	hr, _, _ = callCOM(pChanVol, 7, uintptr(chCount), uintptr(unsafe.Pointer(&vols[0])))
	if int32(hr) < 0 {
		return nil, false
	}
	return vols, true
}

func writeChannelVolumes(pChanVol uintptr, vols []float32) bool {
	if pChanVol == 0 || len(vols) == 0 {
		return false
	}
	hr, _, _ := callCOM(pChanVol, 6, uintptr(len(vols)), uintptr(unsafe.Pointer(&vols[0])), 0)
	return int32(hr) >= 0
}

func readSimpleMute(pSimpleVol uintptr) (bool, bool) {
	if pSimpleVol == 0 {
		return false, false
	}
	var muted int32
	hr, _, _ := callCOM(pSimpleVol, 6, uintptr(unsafe.Pointer(&muted)))
	if int32(hr) < 0 {
		return false, false
	}
	return muted != 0, true
}

func writeSimpleMute(pSimpleVol uintptr, mute bool) bool {
	if pSimpleVol == 0 {
		return false
	}
	var val uintptr
	if mute {
		val = 1
	}
	hr, _, _ := callCOM(pSimpleVol, 5, val, 0)
	return int32(hr) >= 0
}

func clampFloat64(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func (a *App) ensureSessionBaseLocked(sessionKey, procName string, currentChannels []float32) []float32 {
	if a.sessionBases == nil {
		a.sessionBases = make(map[string][]float32)
	}
	if a.sessionProc == nil {
		a.sessionProc = make(map[string]string)
	}
	a.sessionProc[sessionKey] = strings.ToLower(strings.TrimSpace(procName))

	if existing, ok := a.sessionBases[sessionKey]; ok && len(existing) == len(currentChannels) {
		cp := make([]float32, len(existing))
		copy(cp, existing)
		return cp
	}

	hasNonZero := false
	for _, v := range currentChannels {
		if v > 0.001 {
			hasNonZero = true
			break
		}
	}

	base := make([]float32, len(currentChannels))
	for i, v := range currentChannels {
		if hasNonZero {
			base[i] = float32(clampFloat64(float64(v), 0.0, 1.0))
		} else {
			base[i] = 1.0
		}
	}
	a.sessionBases[sessionKey] = base

	cp := make([]float32, len(base))
	copy(cp, base)
	return cp
}

func (a *App) computeCurrentFactor(sessionKey, procName string, currentChannels []float32) float64 {
	if len(currentChannels) == 0 {
		return 0.0
	}
	a.volMu.Lock()
	base := a.ensureSessionBaseLocked(sessionKey, procName, currentChannels)
	a.volMu.Unlock()

	var ratioSum float64
	var activeCount int
	for i, b := range base {
		if b > 0.001 {
			ratioSum += clampFloat64(float64(currentChannels[i])/float64(b), 0.0, 1.0)
			activeCount++
		}
	}
	if activeCount == 0 {
		return 0.0
	}
	return clampFloat64(ratioSum/float64(activeCount), 0.0, 1.0)
}

func (a *App) computeScaledChannels(sessionKey, procName string, currentChannels []float32, factor float64) []float32 {
	factor = clampFloat64(factor, 0.0, 1.0)
	a.volMu.Lock()
	base := a.ensureSessionBaseLocked(sessionKey, procName, currentChannels)
	a.volMu.Unlock()

	scaled := make([]float32, len(base))
	for i, b := range base {
		scaled[i] = float32(clampFloat64(float64(b)*factor, 0.0, 1.0))
	}
	return scaled
}

func (a *App) deleteSessionBase(sessionKey string) {
	a.volMu.Lock()
	delete(a.sessionBases, sessionKey)
	a.volMu.Unlock()
}

func (a *App) setFallbackMuted(sessionKey, procName string, muted bool) {
	a.volMu.Lock()
	if a.fallbackMuted == nil {
		a.fallbackMuted = make(map[string]bool)
	}
	if a.sessionProc == nil {
		a.sessionProc = make(map[string]string)
	}
	a.sessionProc[sessionKey] = strings.ToLower(strings.TrimSpace(procName))
	if muted {
		a.fallbackMuted[sessionKey] = true
	} else {
		delete(a.fallbackMuted, sessionKey)
	}
	a.volMu.Unlock()
}

func (a *App) isFallbackMuted(sessionKey string) bool {
	a.volMu.Lock()
	defer a.volMu.Unlock()
	return a.fallbackMuted[sessionKey]
}

func (a *App) setSessionTouched(sessionKey, procName string, touched bool) {
	lower := strings.ToLower(strings.TrimSpace(procName))
	a.volMu.Lock()
	if a.touchedSessions == nil {
		a.touchedSessions = make(map[string]string)
	}
	if touched {
		a.touchedSessions[sessionKey] = lower
	} else {
		delete(a.touchedSessions, sessionKey)
	}
	a.volMu.Unlock()
}

func (a *App) isSessionTouchedForProc(sessionKey, procName string) bool {
	lower := strings.ToLower(strings.TrimSpace(procName))
	a.volMu.Lock()
	p, ok := a.touchedSessions[sessionKey]
	a.volMu.Unlock()
	return ok && p == lower
}

func (a *App) clearSessionStateForProc(procName string) {
	lower := strings.ToLower(strings.TrimSpace(procName))
	a.volMu.Lock()
	for k, p := range a.sessionProc {
		if p == lower {
			delete(a.sessionBases, k)
			delete(a.fallbackMuted, k)
			delete(a.sessionProc, k)
		}
	}
	for k, p := range a.touchedSessions {
		if p == lower {
			delete(a.touchedSessions, k)
		}
	}
	a.volMu.Unlock()
}

func (a *App) clearAllSessionStates() {
	a.volMu.Lock()
	a.sessionBases = make(map[string][]float32)
	a.sessionProc = make(map[string]string)
	a.touchedSessions = make(map[string]string)
	a.fallbackMuted = make(map[string]bool)
	a.volMu.Unlock()
}

func (a *App) getProcessVolume(targetProc string) float64 {
	var maxFactor float64
	found := false
	iterateProcessAudioSessions(targetProc, func(sessionKey string, pChanVol uintptr, pSimpleVol uintptr) {
		if curCh, ok := readChannelVolumes(pChanVol); ok {
			factor := a.computeCurrentFactor(sessionKey, targetProc, curCh)
			if !found || factor > maxFactor {
				maxFactor = factor
				found = true
			}
			return
		}
		// Fallback if IChannelAudioVolume is unavailable
		if pSimpleVol != 0 {
			factor := 1.0
			if a.isFallbackMuted(sessionKey) {
				factor = 0.0
			} else if muted, ok := readSimpleMute(pSimpleVol); ok && muted {
				factor = 0.0
			}
			if !found || factor > maxFactor {
				maxFactor = factor
				found = true
			}
		}
	})
	return maxFactor
}

func (a *App) setProcessVolumeUnsafe(targetProc string, targetVol float64) {
	targetVol = clampFloat64(targetVol, 0.0, 1.0)
	iterateAllAudioSessions(func(sessionKey string, pid uint32, snap *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		// Match both active process tree and any orphaned child sessions previously muted by AutoMute
		if !snap.isDescendantOf(pid, targetProc) && !a.isSessionTouchedForProc(sessionKey, targetProc) {
			return
		}

		if curCh, ok := readChannelVolumes(pChanVol); ok {
			scaled := a.computeScaledChannels(sessionKey, targetProc, curCh, targetVol)
			if writeChannelVolumes(pChanVol, scaled) {
				if targetVol > 0.001 && a.isFallbackMuted(sessionKey) {
					if writeSimpleMute(pSimpleVol, false) {
						a.setFallbackMuted(sessionKey, targetProc, false)
					}
				}
				if targetVol >= 0.999 {
					a.deleteSessionBase(sessionKey)
					a.setSessionTouched(sessionKey, targetProc, false)
				} else {
					a.setSessionTouched(sessionKey, targetProc, true)
				}
				return
			}
		}

		// Fallback to ISimpleAudioVolume::SetMute without touching user's MasterVolume slider
		if pSimpleVol != 0 {
			if targetVol <= 0.001 {
				if muted, ok := readSimpleMute(pSimpleVol); !ok || !muted {
					if writeSimpleMute(pSimpleVol, true) {
						a.setFallbackMuted(sessionKey, targetProc, true)
						a.setSessionTouched(sessionKey, targetProc, true)
					}
				}
			} else if a.isFallbackMuted(sessionKey) {
				if writeSimpleMute(pSimpleVol, false) {
					a.setFallbackMuted(sessionKey, targetProc, false)
					a.setSessionTouched(sessionKey, targetProc, false)
				}
			}
		}
	})
}

func (a *App) setProcessVolume(targetProc string, targetVol float64) {
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()
	a.setProcessVolumeUnsafe(targetProc, targetVol)
}

// setProcessVolumeIfSeq atomically verifies fadeSeq under audioOpMu so a cancelled fade goroutine
// can never overwrite a subsequent foreground restore or removal.
func (a *App) setProcessVolumeIfSeq(targetProc string, targetVol float64, expectedSeq uint64) bool {
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()

	a.fadeMu.Lock()
	valid := a.fadeSeq != nil && a.fadeSeq[targetProc] == expectedSeq
	a.fadeMu.Unlock()
	if !valid {
		return false
	}

	a.setProcessVolumeUnsafe(targetProc, targetVol)
	return true
}

// resetAllChannelVolumes resets the hidden IChannelAudioVolume layer to 1.0 on all active audio
// sessions without altering the user's ISimpleAudioVolume master sliders in Windows Mixer.
func (a *App) resetAllChannelVolumes() int {
	a.cancelAllFades()
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()

	resetCount := 0
	iterateAllAudioSessions(func(sessionKey string, _ uint32, _ *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		touched := false
		if pChanVol != 0 {
			var chCount uint32
			hr, _, _ := callCOM(pChanVol, 3, uintptr(unsafe.Pointer(&chCount)))
			if int32(hr) >= 0 && chCount > 0 && chCount <= 64 {
				ones := make([]float32, chCount)
				for i := range ones {
					ones[i] = 1.0
				}
				if writeChannelVolumes(pChanVol, ones) {
					touched = true
				}
			}
		}
		if pSimpleVol != 0 && a.isFallbackMuted(sessionKey) {
			if writeSimpleMute(pSimpleVol, false) {
				touched = true
			}
		}
		if touched {
			resetCount++
		}
	})

	a.clearAllSessionStates()
	return resetCount
}

// smoothStep computes the smoothstep S-curve transition between 0.0 and 1.0.
func smoothStep(t float64) float64 {
	if t <= 0.0 {
		return 0.0
	}
	if t >= 1.0 {
		return 1.0
	}
	return t * t * (3.0 - 2.0*t)
}

func (a *App) cancelFade(proc string) {
	a.fadeMu.Lock()
	if a.fadeSeq != nil {
		a.fadeSeq[proc]++
		lower := strings.ToLower(proc)
		if lower != proc {
			a.fadeSeq[lower] = a.fadeSeq[proc]
		}
	}
	a.fadeMu.Unlock()
}

func (a *App) cancelAllFades() {
	a.fadeMu.Lock()
	for k := range a.fadeSeq {
		a.fadeSeq[k]++
	}
	a.fadeMu.Unlock()
}

// Smooth Independent Fade In/Out via High-Precision Goroutine with sequence breaker.
func (a *App) fadeProcess(proc string, targetVol float64, duration time.Duration) {
	if duration <= 0 {
		a.cancelFade(proc)
		a.setProcessVolume(proc, targetVol)
		return
	}
	a.fadeMu.Lock()
	if a.fadeSeq == nil {
		a.fadeSeq = make(map[string]uint64)
	}
	a.fadeSeq[proc]++
	curSeq := a.fadeSeq[proc]
	lower := strings.ToLower(proc)
	if lower != proc {
		a.fadeSeq[lower] = curSeq
	}
	a.fadeMu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		// Initialize COM in MTA for worker audio thread
		procCoInitialize.Call(0, 0)
		defer procCoUninitialize.Call()

		startVol := a.getProcessVolume(proc)
		if math.Abs(startVol-targetVol) < 0.001 {
			a.setProcessVolumeIfSeq(proc, targetVol, curSeq)
			return
		}

		// 25 steps over duration (e.g. 1000ms -> 40ms per step, smooth 25 FPS)
		steps := 25
		stepDur := duration / time.Duration(steps)

		for i := 1; i <= steps; i++ {
			time.Sleep(stepDur)

			t := float64(i) / float64(steps)
			vol := startVol + (targetVol-startVol)*smoothStep(t)
			if vol < 0.0 {
				vol = 0.0
			} else if vol > 1.0 {
				vol = 1.0
			}
			if !a.setProcessVolumeIfSeq(proc, vol, curSeq) {
				return // Superseded by a newer focus switch or cancellation
			}
		}

		a.setProcessVolumeIfSeq(proc, targetVol, curSeq)
	}()
}

func (a *App) restoreAllManaged() {
	a.cancelAllFades()
	for p := range a.managed {
		a.setProcessVolume(p, 1.0)
		a.clearSessionStateForProc(p)
	}
}

func (a *App) applyMuteState(useFade bool) {
	if !a.config.Enabled {
		a.restoreAllManaged()
		a.updateAddFgButton()
		a.updateStatusText()
		return
	}

	fadeDuration := 1000 * time.Millisecond
	for p := range a.managed {
		isFg := strings.EqualFold(p, a.currentFg)
		targetVol := 0.0
		if isFg {
			targetVol = 1.0
		}

		if useFade && a.config.Fade {
			a.fadeProcess(p, targetVol, fadeDuration)
		} else {
			a.cancelFade(p)
			a.setProcessVolume(p, targetVol)
		}
	}
	a.updateAddFgButton()
	a.updateStatusText()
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

	// 1. Check user-configured ignore list from settings.json
	if len(app.ignored) > 0 {
		return app.ignored[lower] || app.ignored[strings.TrimSuffix(lower, ".exe")] || app.ignored[lower+".exe"]
	}

	// 2. Fallback to defaultIgnoredProcesses if app.ignored has not been initialized
	for _, def := range defaultIgnoredProcesses {
		if lower == def || lower == strings.TrimSuffix(def, ".exe") {
			return true
		}
	}
	return false
}

func (a *App) syncEditProcessWithExternalFg(fgProc string) {
	if a.edtProcess == 0 {
		return
	}
	var curBuf [256]uint16
	procGetWindowText.Call(a.edtProcess, uintptr(unsafe.Pointer(&curBuf[0])), 256)
	curText := strings.TrimSpace(syscall.UTF16ToString(curBuf[:]))

	isAutoText := curText == "" ||
		(a.lastSuggestedFg != "" && strings.EqualFold(curText, a.lastSuggestedFg)) ||
		(a.externalFg != "" && strings.EqualFold(curText, a.externalFg))
	if !isAutoText {
		return
	}

	if a.managed[fgProc] {
		if curText != "" {
			procSetWindowText.Call(a.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(""))))
		}
		a.lastSuggestedFg = ""
	} else {
		if !strings.EqualFold(curText, fgProc) {
			procSetWindowText.Call(a.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(fgProc))))
		}
		a.lastSuggestedFg = fgProc
	}
}

func (a *App) onForegroundChanged(fgProc string) {
	fgProc = strings.ToLower(strings.TrimSpace(fgProc))
	if fgProc == "" {
		return
	}

	if !isIgnoredExternalApp(fgProc) {
		a.syncEditProcessWithExternalFg(fgProc)
		a.externalFg = fgProc
		a.updateAddFgButton()
	}

	if fgProc == a.currentFg {
		a.updateStatusText()
		return
	}
	prev := a.currentFg
	a.currentFg = fgProc
	a.updateStatusText()

	if !a.config.Enabled {
		return
	}

	fadeDuration := 1000 * time.Millisecond

	// 1. Mute previous app if managed
	if prev != "" && a.managed[prev] {
		if a.config.Fade {
			a.fadeProcess(prev, 0.0, fadeDuration)
		} else {
			a.cancelFade(prev)
			a.setProcessVolume(prev, 0.0)
		}
	}

	// 2. Unmute current app if managed
	if a.managed[fgProc] {
		if a.config.Fade {
			a.fadeProcess(fgProc, 1.0, fadeDuration)
		} else {
			a.cancelFade(fgProc)
			a.setProcessVolume(fgProc, 1.0)
		}
	}
}

func (a *App) updateStatusText() {
	// Status bar removed for a cleaner UI; kept as no-op for existing call sites.
}

func (a *App) updateAddFgButton() {
	if a.btnAddFg == 0 {
		return
	}
	label := "点击目标窗口即可自动捕获"
	if a.externalFg != "" {
		if a.managed[a.externalFg] {
			label = fmt.Sprintf("已添加: %s（点击移除）", a.externalFg)
		} else {
			label = fmt.Sprintf("添加当前窗口: %s", a.externalFg)
		}
	}
	procSetWindowText.Call(a.btnAddFg, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(label))))
}

func boolToCheck(b bool) uintptr {
	if b {
		return BST_CHECKED
	}
	return BST_UNCHECKED
}

func (a *App) refreshListBox() {
	procSendMessage.Call(a.lstManaged, LB_RESETCONTENT, 0, 0)
	procs := make([]string, 0, len(a.managed))
	for p := range a.managed {
		procs = append(procs, p)
	}
	sort.Strings(procs)
	for _, p := range procs {
		procSendMessage.Call(a.lstManaged, LB_ADDSTRING, 0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(p))))
	}
	procSendMessage.Call(a.chkEnable, BM_SETCHECK, boolToCheck(a.config.Enabled), 0)
	procSendMessage.Call(a.chkFade, BM_SETCHECK, boolToCheck(a.config.Fade), 0)
	procSendMessage.Call(a.chkAuto, BM_SETCHECK, boolToCheck(isAutostartEnabled()), 0)
	if a.lblCount != 0 {
		txt := fmt.Sprintf("共 %d 项", len(procs))
		procSetWindowText.Call(a.lblCount, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(txt))))
	}
	a.updateStatusText()
	a.updateAddFgButton()
}

func winEventProc(hWinEventHook uintptr, event uint32, hwnd uintptr, idObject int32, idChild int32, idEventThread uint32, dwmsEventTime uint32) uintptr {
	if event == EVENT_SYSTEM_FOREGROUND {
		var pid uint32
		procGetWindowThreadProcId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		name := getProcessName(pid)
		app.onForegroundChanged(name)
	}
	return 0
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

func browseExe(hwnd uintptr) string {
	var fileBuf [1024]uint16
	filter := []uint16{
		'可', '执', '行', '程', '序', ' ', '(', '*', '.', 'e', 'x', 'e', ')', 0,
		'*', '.', 'e', 'x', 'e', 0,
		'所', '有', '文', '件', ' ', '(', '*', '.', '*', ')', 0,
		'*', '.', '*', 0,
		0,
	}

	ofn := OPENFILENAMEW{
		HwndOwner:   hwnd,
		LpstrFilter: &filter[0],
		LpstrFile:   &fileBuf[0],
		NMaxFile:    uint32(len(fileBuf)),
		LpstrTitle:  syscall.StringToUTF16Ptr("选择要静音的应用程序 (.exe)"),
		Flags:       OFN_EXPLORER | OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR,
	}
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))

	ret, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret != 0 {
		fullPath := syscall.UTF16ToString(fileBuf[:])
		return strings.ToLower(filepath.Base(fullPath))
	}
	return ""
}

func formatQuotedArg(path string) string {
	return fmt.Sprintf("\"%s\"", strings.TrimSpace(path))
}

func resolveNotepadCommand(localAppData string, lstatFn func(string) (os.FileInfo, error)) string {
	localAppData = strings.TrimSpace(localAppData)
	if localAppData != "" && lstatFn != nil {
		win11Notepad := filepath.Join(localAppData, "Microsoft", "WindowsApps", "notepad.exe")
		if _, err := lstatFn(win11Notepad); err == nil {
			return win11Notepad
		}
	}
	return "notepad.exe"
}

func resolveClassicNotepadCommand(winDir string, statFn func(string) (os.FileInfo, error)) string {
	winDir = strings.TrimSpace(winDir)
	if winDir != "" && statFn != nil {
		sysNotepad := filepath.Join(winDir, "System32", "notepad.exe")
		if _, err := statFn(sysNotepad); err == nil {
			return sysNotepad
		}
	}
	return "notepad.exe"
}

func (a *App) openConfigFile(hwnd uintptr) {
	cfgAbs, err := filepath.Abs(a.configPath)
	if err != nil || cfgAbs == "" {
		cfgAbs = a.configPath
	}
	if _, err := os.Stat(cfgAbs); os.IsNotExist(err) {
		a.saveConfig()
	}
	if _, err := os.Stat(cfgAbs); err != nil {
		msg := fmt.Sprintf("打不开配置文件：\n%s\n(%v)", cfgAbs, err)
		procMessageBox.Call(
			hwnd,
			uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(msg))),
			uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
			uintptr(MB_OK|MB_ICONWARNING),
		)
		return
	}

	// Use CreateProcess (via exec.Command) instead of ShellExecuteW because ShellExecuteW
	// returns SE_ERR_ACCESSDENIED (5) on WindowsApps App Execution Aliases.
	notepadCmd := resolveNotepadCommand(os.Getenv("LOCALAPPDATA"), os.Lstat)
	cmd := exec.Command(notepadCmd, cfgAbs)
	startErr := cmd.Start()
	if startErr != nil && notepadCmd != "notepad.exe" {
		fallbackCmd := resolveClassicNotepadCommand(os.Getenv("WINDIR"), os.Stat)
		cmd = exec.Command(fallbackCmd, cfgAbs)
		startErr = cmd.Start()
	}
	if startErr != nil {
		msg := fmt.Sprintf("打不开配置文件：\n%s\n(%v)", cfgAbs, startErr)
		procMessageBox.Call(
			hwnd,
			uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(msg))),
			uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
			uintptr(MB_OK|MB_ICONWARNING),
		)
		return
	}
	go func(c *exec.Cmd) {
		_ = c.Wait()
	}(cmd)
}

func (a *App) exit() {
	if a.exited {
		return
	}
	a.exited = true

	a.cancelAllFades()
	a.restoreAllManaged()
	h := a.hwnd
	a.hwnd = 0
	if h != 0 {
		procKillTimer.Call(h, IDT_FOCUS_TIMER)
		procDestroyWindow.Call(h)
	}
	if a.hHook != 0 {
		procUnhookWinEvent.Call(a.hHook)
		a.hHook = 0
	}
	if a.hMutex != 0 {
		procCloseHandle.Call(a.hMutex)
		a.hMutex = 0
	}
	procShellNotifyIcon.Call(NIM_DELETE, uintptr(unsafe.Pointer(&a.nid)))
	procPostQuitMessage.Call(0)
}

func wndProc(hwnd uintptr, msg uint32, wParam uintptr, lParam uintptr) uintptr {
	switch msg {
	case WM_QUERYENDSESSION:
		return 1

	case WM_ENDSESSION:
		if wParam != 0 {
			app.exit()
		}
		return 0

	case WM_ACTIVATE:
		if (wParam & 0xffff) != 0 {
			app.checkReloadConfig()
		}
		ret, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret

	case WM_CLOSE:
		procShowWindow.Call(hwnd, SW_HIDE)
		return 0

	case WM_TIMER:
		if wParam == IDT_FOCUS_TIMER {
			fg := getForegroundProcess()
			if fg != "" && fg != app.currentFg {
				app.onForegroundChanged(fg)
			}
		}
		return 0

	case WM_TRAYICON:
		if lParam == WM_LBUTTONDBL || lParam == WM_LBUTTONUP {
			app.checkReloadConfig()
			procShowWindow.Call(hwnd, 9) // SW_RESTORE
			procSetForegroundWindow.Call(hwnd)
			app.refreshListBox()
		} else if lParam == WM_RBUTTONUP {
			app.checkReloadConfig()
			showTrayMenu(hwnd)
		}
		return 0

	case WM_COMMAND:
		id := int(wParam & 0xffff)
		switch id {
		case IDC_BTN_ADD:
			var buf [256]uint16
			procGetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(&buf[0])), 256)
			name := cleanProcessName(syscall.UTF16ToString(buf[:]))
			if name == "" {
				procMessageBox.Call(
					hwnd,
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("请输入有效的进程名称（例如 game.exe）或点击“浏览 exe...”选取。"))),
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
					uintptr(MB_OK|MB_ICONINFORMATION),
				)
				return 0
			}
			if isIgnoredExternalApp(name) {
				procMessageBox.Call(
					hwnd,
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(fmt.Sprintf("“%s” 属于系统保留或已被忽略的进程，无需加入静音列表。", name)))),
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
					uintptr(MB_OK|MB_ICONINFORMATION),
				)
				return 0
			}
			if app.managed[name] {
				procMessageBox.Call(
					hwnd,
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(fmt.Sprintf("“%s” 已在自动静音列表中。", name)))),
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
					uintptr(MB_OK|MB_ICONINFORMATION),
				)
				return 0
			}
			app.managed[name] = true
			app.saveConfig()
			app.applyMuteState(app.config.Fade)
			app.refreshListBox()
			procSetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(""))))

		case IDC_LST_MANAGED:
			// Selection change notification

		case IDC_BTN_ADDFG:
			if app.externalFg != "" && !isIgnoredExternalApp(app.externalFg) {
				if app.managed[app.externalFg] {
					msg := fmt.Sprintf("确定要移除 \"%s\" 吗？\n移除后将恢复其声音。", app.externalFg)
					ret, _, _ := procMessageBox.Call(
						hwnd,
						uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(msg))),
						uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("确认"))),
						uintptr(MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2),
					)
					if ret != uintptr(IDYES) {
						return 0
					}
					app.cancelFade(app.externalFg)
					delete(app.managed, app.externalFg)
					app.saveConfig()
					app.setProcessVolume(app.externalFg, 1.0)
					app.clearSessionStateForProc(app.externalFg)
					app.refreshListBox()
				} else {
					app.managed[app.externalFg] = true
					app.saveConfig()
					app.applyMuteState(app.config.Fade)
					app.refreshListBox()
					if app.edtProcess != 0 {
						var buf [256]uint16
						procGetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(&buf[0])), 256)
						if strings.EqualFold(syscall.UTF16ToString(buf[:]), app.externalFg) {
							procSetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(""))))
						}
					}
				}
			}

		case IDC_BTN_BROWSE:
			exeName := browseExe(hwnd)
			if exeName != "" {
				procSetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(exeName))))
			}

		case IDC_BTN_REMOVE:
			idx, _, _ := procSendMessage.Call(app.lstManaged, LB_GETCURSEL, 0, 0)
			if int(idx) < 0 {
				procMessageBox.Call(
					hwnd,
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("请先在列表中选中要移除的进程。"))),
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
					uintptr(MB_OK|MB_ICONINFORMATION),
				)
				return 0
			}
			var buf [256]uint16
			procSendMessage.Call(app.lstManaged, LB_GETTEXT, idx, uintptr(unsafe.Pointer(&buf[0])))
			pName := syscall.UTF16ToString(buf[:])
			if pName == "" {
				return 0
			}
			msg := fmt.Sprintf("确定要移除 \"%s\" 吗？\n移除后将恢复其声音。", pName)
			ret, _, _ := procMessageBox.Call(
				hwnd,
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(msg))),
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("确认"))),
				uintptr(MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2),
			)
			if ret == uintptr(IDYES) {
				app.cancelFade(pName)
				delete(app.managed, pName)
				app.saveConfig()
				app.setProcessVolume(pName, 1.0)
				app.clearSessionStateForProc(pName)
				app.refreshListBox()
			}

		case IDC_BTN_CLEAR:
			count := len(app.managed)
			if count == 0 {
				procMessageBox.Call(
					hwnd,
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("当前静音列表为空，无需清空。"))),
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
					uintptr(MB_OK|MB_ICONINFORMATION),
				)
				return 0
			}
			msg := fmt.Sprintf("确定要清空全部 %d 项吗？\n清空后将恢复对应程序声音。", count)
			ret, _, _ := procMessageBox.Call(
				hwnd,
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(msg))),
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("确认"))),
				uintptr(MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2),
			)
			if ret == uintptr(IDYES) {
				app.restoreAllManaged()
				app.managed = make(map[string]bool)
				app.saveConfig()
				app.refreshListBox()
			}

		case IDC_BTN_OPEN_CONFIG:
			app.openConfigFile(hwnd)

		case IDC_BTN_RESET_AUDIO:
			confirmMsg := "若程序在移除或关闭后仍无法发声，可使用此功能恢复所有程序的音量状态。\n\n确定要继续吗？"
			ret, _, _ := procMessageBox.Call(
				hwnd,
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(confirmMsg))),
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("重置声音"))),
				uintptr(MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2),
			)
			if ret == uintptr(IDYES) {
				app.resetAllChannelVolumes()
				procMessageBox.Call(
					hwnd,
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("已重置全部程序声音。"))),
					uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("提示"))),
					uintptr(MB_OK|MB_ICONINFORMATION),
				)
			}

		case IDC_CHK_ENABLE:
			app.config.Enabled = !app.config.Enabled
			app.saveConfig()
			app.applyMuteState(app.config.Fade)
			app.refreshListBox()

		case IDC_CHK_FADE:
			app.config.Fade = !app.config.Fade
			if !app.config.Fade {
				app.cancelAllFades()
				app.applyMuteState(false)
			}
			app.saveConfig()
			app.refreshListBox()

		case IDC_CHK_AUTOSTART:
			cur := isAutostartEnabled()
			setAutostart(!cur)
			app.refreshListBox()

		case IDM_TRAY_SHOW:
			app.checkReloadConfig()
			procShowWindow.Call(hwnd, SW_SHOW)
			procSetForegroundWindow.Call(hwnd)
			app.refreshListBox()

		case IDM_TRAY_TOGGLE:
			app.config.Enabled = !app.config.Enabled
			app.saveConfig()
			app.applyMuteState(app.config.Fade)
			app.refreshListBox()

		case IDM_TRAY_FADE:
			app.config.Fade = !app.config.Fade
			if !app.config.Fade {
				app.cancelAllFades()
				app.applyMuteState(false)
			}
			app.saveConfig()
			app.refreshListBox()

		case IDM_TRAY_AUTOSTART:
			cur := isAutostartEnabled()
			setAutostart(!cur)
			app.refreshListBox()

		case IDM_TRAY_EXIT:
			app.exit()
			return 0
		}
		return 0

	case WM_DESTROY:
		app.exit()
		return 0
	}

	ret, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func showTrayMenu(hwnd uintptr) {
	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	procAppendMenu.Call(hMenu, MF_STRING, uintptr(IDM_TRAY_SHOW), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("打开主窗口"))))
	procAppendMenu.Call(hMenu, MF_SEPARATOR, 0, 0)

	toggleFlags := uintptr(MF_STRING)
	if app.config.Enabled {
		toggleFlags |= MF_CHECKED
	}
	procAppendMenu.Call(hMenu, toggleFlags, uintptr(IDM_TRAY_TOGGLE), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("启用自动静音"))))

	fadeFlags := uintptr(MF_STRING)
	if app.config.Fade {
		fadeFlags |= MF_CHECKED
	}
	procAppendMenu.Call(hMenu, fadeFlags, uintptr(IDM_TRAY_FADE), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("淡入淡出 (1.0s)"))))

	autoFlags := uintptr(MF_STRING)
	if isAutostartEnabled() {
		autoFlags |= MF_CHECKED
	}
	procAppendMenu.Call(hMenu, autoFlags, uintptr(IDM_TRAY_AUTOSTART), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("开机自启动"))))

	procAppendMenu.Call(hMenu, MF_SEPARATOR, 0, 0)
	procAppendMenu.Call(hMenu, MF_STRING, uintptr(IDM_TRAY_EXIT), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("退出"))))

	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, TPM_BOTTOMALIGN|TPM_RIGHTALIGN, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessage.Call(hwnd, 0, 0, 0)
}

func loadAppIcon(exeDir string) uintptr {
	icoCandidates := []string{
		filepath.Join(exeDir, "app.ico"),
		"app.ico",
	}
	for _, ico := range icoCandidates {
		if _, err := os.Stat(ico); err == nil {
			absIco, _ := filepath.Abs(ico)
			hIcon, _, _ := procLoadImage.Call(
				0,
				uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(absIco))),
				IMAGE_ICON,
				0, 0,
				LR_LOADFROMFILE|LR_DEFAULTSIZE,
			)
			if hIcon != 0 {
				return hIcon
			}
		}
	}

	if len(embeddedIconBytes) > 22 {
		numImages := int(binary.LittleEndian.Uint16(embeddedIconBytes[4:6]))
		bestIdx := 0
		maxBytes := uint32(0)
		for i := 0; i < numImages; i++ {
			entryOffset := 6 + i*16
			if entryOffset+16 <= len(embeddedIconBytes) {
				cb := binary.LittleEndian.Uint32(embeddedIconBytes[entryOffset+8 : entryOffset+12])
				if cb > maxBytes {
					maxBytes = cb
					bestIdx = i
				}
			}
		}
		if maxBytes > 0 {
			entryOffset := 6 + bestIdx*16
			if entryOffset+16 <= len(embeddedIconBytes) {
				imgSize := binary.LittleEndian.Uint32(embeddedIconBytes[entryOffset+8 : entryOffset+12])
				imgOffset := binary.LittleEndian.Uint32(embeddedIconBytes[entryOffset+12 : entryOffset+16])
				if int(imgOffset+imgSize) <= len(embeddedIconBytes) {
					hIcon, _, _ := procCreateIconFromResourceEx.Call(
						uintptr(unsafe.Pointer(&embeddedIconBytes[imgOffset])),
						uintptr(imgSize),
						1,
						0x00030000,
						0, 0,
						LR_DEFAULTSIZE,
					)
					if hIcon != 0 {
						return hIcon
					}
				}
			}
		}
	}

	hIcon, _, _ := procLoadIcon.Call(0, uintptr(IDI_APPLICATION))
	return hIcon
}

func createControl(className, text string, style uint32, x, y, w, h int, id int, parent, hInstance, hFont uintptr) uintptr {
	hCtrl, _, _ := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(className))),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(text))),
		uintptr(WS_CHILD|WS_VISIBLE|style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, uintptr(id), hInstance, 0,
	)
	if hFont != 0 {
		procSendMessage.Call(hCtrl, WM_SETFONT, hFont, 1)
	}
	return hCtrl
}

func main() {
	// 1. Lock Main Goroutine to OS Thread
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// 2. Initialize COM in STA (Single-Threaded Apartment)
	procCoInitialize.Call(0, 2)
	defer procCoUninitialize.Call()

	// 3. Single Instance Check (read err directly from Call; separate GetLastError() is unreliable in Go)
	className := syscall.StringToUTF16Ptr("AutoMuteMainWndClass")
	mutexName := syscall.StringToUTF16Ptr("Local\\AutoMute_SingleInstance_Mutex")
	hMutex, _, callErr := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
	alreadyRunning := errors.Is(callErr, syscall.Errno(ERROR_ALREADY_EXISTS)) ||
		errors.Is(callErr, syscall.Errno(ERROR_ACCESS_DENIED)) ||
		hMutex == 0
	if alreadyRunning {
		if hMutex != 0 {
			procCloseHandle.Call(hMutex)
		}
		if !shouldStartMinimized(os.Args[1:]) {
			existingWnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(className)), 0)
			if existingWnd != 0 {
				procShowWindow.Call(existingWnd, SW_SHOW)
				procShowWindow.Call(existingWnd, 9) // SW_RESTORE
				procSetForegroundWindow.Call(existingWnd)
			}
		}
		return
	}
	app.hMutex = hMutex

	// 4. Locate & Load Config
	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	app.selfName = strings.ToLower(filepath.Base(exePath))
	configPath := filepath.Join(exeDir, "settings.json")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		cwd, _ := os.Getwd()
		altConfig := filepath.Join(cwd, "settings.json")
		if _, err2 := os.Stat(altConfig); err2 == nil {
			configPath = altConfig
		}
	}
	if absConfig, err := filepath.Abs(configPath); err == nil {
		configPath = absConfig
	}
	app.configPath = configPath
	app.loadConfig()

	// Ensure autostart command in registry contains --minimized for silent boot
	if isAutostartEnabled() {
		setAutostart(true)
	}

	// 5. Register Window Class
	hInstance, _, _ := procGetModuleHandle.Call(0)
	hIcon := loadAppIcon(exeDir)
	hCursor, _, _ := procLoadCursor.Call(0, uintptr(IDC_ARROW))

	wc := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInstance,
		LpszClassName: className,
		HIcon:         hIcon,
		HIconSm:       hIcon,
		HCursor:       hCursor,
		HbrBackground: 15 + 1, // COLOR_BTNFACE + 1
	}
	procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	// 6. Create Main Window (Task Manager style: 560x440, non-resizable)
	winWidth := 560
	winHeight := 440
	xPos := (1920 - winWidth) / 2
	yPos := (1080 - winHeight) / 2
	if xPos < 50 {
		xPos = 100
	}
	if yPos < 50 {
		yPos = 100
	}

	hwnd, _, _ := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("AutoMute"))),
		WS_OVERLAPPEDWINDOW&^(WS_THICKFRAME|WS_MAXIMIZEBOX),
		uintptr(xPos), uintptr(yPos), uintptr(winWidth), uintptr(winHeight),
		0, 0, hInstance, 0,
	)
	app.hwnd = hwnd

	// Setup 100ms periodic focus verification fallback (R2)
	procSetTimer.Call(hwnd, IDT_FOCUS_TIMER, 100, 0)

	// Create Modern YaHei Font
	hFont, _, _ := procCreateFont.Call(
		15, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Microsoft YaHei UI"))),
	)
	if hFont == 0 {
		hFont, _, _ = procGetStockObject.Call(17)
	}

	// 7. Create UI Controls (Standard Concise Layout)
	createControl("STATIC", "静音列表", 0, 20, 14, 260, 18, 0, hwnd, hInstance, hFont)
	app.lblCount = createControl("STATIC", "共 0 项", SS_RIGHT, 290, 14, 100, 18, IDC_LBL_COUNT, hwnd, hInstance, hFont)

	// Process ListBox (y=36..188)
	app.lstManaged = createControl("LISTBOX", "", WS_BORDER|WS_VSCROLL|LBS_NOTIFY, 20, 36, 370, 152, IDC_LST_MANAGED, hwnd, hInstance, hFont)

	// List Action Buttons Column (aligned with ListBox top=36 & bottom=188)
	createControl("BUTTON", "移除选中", BS_PUSHBUTTON, 404, 36, 120, 32, IDC_BTN_REMOVE, hwnd, hInstance, hFont)
	createControl("BUTTON", "清空列表", BS_PUSHBUTTON, 404, 76, 120, 32, IDC_BTN_CLEAR, hwnd, hInstance, hFont)
	createControl("BUTTON", "打开配置文件", BS_PUSHBUTTON, 404, 116, 120, 32, IDC_BTN_OPEN_CONFIG, hwnd, hInstance, hFont)
	createControl("BUTTON", "重置声音", BS_PUSHBUTTON, 404, 156, 120, 32, IDC_BTN_RESET_AUDIO, hwnd, hInstance, hFont)

	// Middle Section: Add Application
	createControl("STATIC", "添加进程", 0, 20, 208, 65, 20, 0, hwnd, hInstance, hFont)
	app.edtProcess = createControl("EDIT", "", WS_BORDER|ES_AUTOHSCROLL, 88, 204, 216, 26, IDC_EDT_PROCESS, hwnd, hInstance, hFont)
	createControl("BUTTON", "浏览...", BS_PUSHBUTTON, 314, 203, 82, 28, IDC_BTN_BROWSE, hwnd, hInstance, hFont)
	createControl("BUTTON", "添加", BS_PUSHBUTTON, 404, 203, 120, 28, IDC_BTN_ADD, hwnd, hInstance, hFont)

	// Foreground Quick-Add Banner Button
	app.btnAddFg = createControl("BUTTON", "点击目标窗口即可自动捕获", BS_PUSHBUTTON, 20, 241, 504, 32, IDC_BTN_ADDFG, hwnd, hInstance, hFont)

	// Bottom Section: Global Options Checkboxes
	app.chkEnable = createControl("BUTTON", "启用自动静音", BS_AUTOCHECKBOX, 20, 289, 155, 24, IDC_CHK_ENABLE, hwnd, hInstance, hFont)
	app.chkFade = createControl("BUTTON", "淡入淡出 (1.0s)", BS_AUTOCHECKBOX, 185, 289, 175, 24, IDC_CHK_FADE, hwnd, hInstance, hFont)
	app.chkAuto = createControl("BUTTON", "开机自启动", BS_AUTOCHECKBOX, 370, 289, 154, 24, IDC_CHK_AUTOSTART, hwnd, hInstance, hFont)

	// Usage Tips
	createControl("STATIC", "操作：切到目标软件窗口后点击上方按钮添加，或直接输入进程名添加。", 0, 20, 325, 504, 18, 0, hwnd, hInstance, hFont)
	createControl("STATIC", "提示：关闭窗口将最小化至系统托盘后台运行，右键托盘图标可退出。", 0, 20, 349, 504, 18, 0, hwnd, hInstance, hFont)

	// 8. Setup System Tray Icon
	app.nid = NOTIFYICONDATAW{
		CbSize:           uint32(unsafe.Sizeof(app.nid)),
		HWnd:             hwnd,
		UID:              1,
		UFlags:           NIF_MESSAGE | NIF_ICON | NIF_TIP,
		UCallbackMessage: WM_TRAYICON,
		HIcon:            hIcon,
	}
	copy(app.nid.SzTip[:], syscall.StringToUTF16("AutoMute"))
	procShellNotifyIcon.Call(NIM_ADD, uintptr(unsafe.Pointer(&app.nid)))

	// 9. Hook Windows EVENT_SYSTEM_FOREGROUND
	hookCallback := syscall.NewCallback(winEventProc)
	hHook, _, _ := procSetWinEventHook.Call(
		EVENT_SYSTEM_FOREGROUND,
		EVENT_SYSTEM_FOREGROUND,
		0,
		hookCallback,
		0, 0,
		WINEVENT_OUTOFCONTEXT|WINEVENT_SKIPOWNPROCESS,
	)
	app.hHook = hHook

	// Initial Foreground Check
	initFg := getForegroundProcess()
	app.currentFg = initFg
	if !isIgnoredExternalApp(initFg) {
		app.syncEditProcessWithExternalFg(initFg)
		app.externalFg = initFg
	}
	app.applyMuteState(false)
	app.refreshListBox()

	// 10. Show Main Window immediately on startup (unless launched minimized/silent in tray)
	if !shouldStartMinimized(os.Args[1:]) {
		procShowWindow.Call(hwnd, SW_SHOW)
		procUpdateWindow.Call(hwnd)
		procSetForegroundWindow.Call(hwnd)
	}

	// 11. Win32 Single-Threaded Message Loop
	var msg MSG
	for {
		ret, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
