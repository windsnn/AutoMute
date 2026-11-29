package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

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
		if lower == "--minimized" || lower == "-minimized" {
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

			needSave := false
			if len(cfg.IgnoredProcesses) == 0 {
				cfg.IgnoredProcesses = append([]string(nil), defaultIgnoredProcesses...)
				needSave = true
			}

			cleanIgnored := make([]string, 0, len(cfg.IgnoredProcesses))
			for _, ip := range cfg.IgnoredProcesses {
				if cip := cleanProcessName(ip); cip != "" {
					a.ignored[cip] = true
					a.ignored[strings.TrimSuffix(cip, ".exe")] = true
					cleanIgnored = append(cleanIgnored, cip)
				}
			}
			sort.Strings(cleanIgnored)
			a.config.IgnoredProcesses = cleanIgnored

			cleanProcs := make([]string, 0, len(cfg.Processes))
			for _, p := range cfg.Processes {
				if cp := cleanProcessName(p); cp != "" && !isIgnoredExternalApp(cp) {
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
	if err != nil || fi.ModTime().Equal(a.lastConfigModTime) {
		return
	}
	oldManaged := a.managed
	a.loadConfig()
	a.syncPolicySnapshot()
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

func (a *App) openConfigFile(hwnd uintptr) {
	ret, _, _ := procShellExecute.Call(
		hwnd,
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("open"))),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(a.configPath))),
		0,
		0,
		SW_SHOW,
	)
	if ret <= 32 {
		msg := fmt.Sprintf(
			"无法打开配置文件。\n\n路径：%s\n错误代码：%d\n可能原因：系统未关联 .json 默认打开程序、文件不存在或无访问权限。",
			a.configPath,
			ret,
		)
		showMsgBox(hwnd, msg, "错误", MB_OK|MB_ICONERROR)
	}
}
