package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modOle32    = syscall.NewLazyDLL("ole32.dll")
	modComdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")

	// User32
	procDefWindowProc         = modUser32.NewProc("DefWindowProcW")
	procRegisterClassEx       = modUser32.NewProc("RegisterClassExW")
	procCreateWindowEx        = modUser32.NewProc("CreateWindowExW")
	procShowWindow            = modUser32.NewProc("ShowWindow")
	procUpdateWindow          = modUser32.NewProc("UpdateWindow")
	procSetForegroundWindow   = modUser32.NewProc("SetForegroundWindow")
	procGetForegroundWindow   = modUser32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcId = modUser32.NewProc("GetWindowThreadProcessId")
	procEnumChildWindows      = modUser32.NewProc("EnumChildWindows")
	procPostQuitMessage       = modUser32.NewProc("PostQuitMessage")
	procGetMessage            = modUser32.NewProc("GetMessageW")
	procTranslateMessage      = modUser32.NewProc("TranslateMessage")
	procDispatchMessage       = modUser32.NewProc("DispatchMessageW")
	procPostMessage           = modUser32.NewProc("PostMessageW")
	procSendMessage           = modUser32.NewProc("SendMessageW")
	procSetWinEventHook       = modUser32.NewProc("SetWinEventHook")
	procUnhookWinEvent        = modUser32.NewProc("UnhookWinEvent")
	procGetCursorPos          = modUser32.NewProc("GetCursorPos")
	procCreatePopupMenu       = modUser32.NewProc("CreatePopupMenu")
	procAppendMenu            = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu        = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu           = modUser32.NewProc("DestroyMenu")
	procLoadIcon              = modUser32.NewProc("LoadIconW")
	procMessageBox            = modUser32.NewProc("MessageBoxW")
	procSetWindowText         = modUser32.NewProc("SetWindowTextW")
	procGetWindowText         = modUser32.NewProc("GetWindowTextW")
	procSetTimer              = modUser32.NewProc("SetTimer")
	procKillTimer             = modUser32.NewProc("KillTimer")
	procDestroyWindow         = modUser32.NewProc("DestroyWindow")
	procLoadCursor            = modUser32.NewProc("LoadCursorW")
	procFindWindow            = modUser32.NewProc("FindWindowW")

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

	// Advapi32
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

	MB_OK              = 0x00000000
	MB_YESNO           = 0x00000004
	MB_ICONERROR       = 0x00000010
	MB_ICONQUESTION    = 0x00000020
	MB_ICONWARNING     = 0x00000030
	MB_ICONINFORMATION = 0x00000040
	MB_DEFBUTTON2      = 0x00000100

	IDYES = 6

	SS_RIGHT = 0x00000002
)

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
	IDC_LBL_COUNT
)

const (
	IDM_TRAY_SHOW = 201 + iota
	IDM_TRAY_TOGGLE
	IDM_TRAY_FADE
	IDM_TRAY_AUTOSTART
	IDM_TRAY_EXIT
)

type GUID [16]byte

var (
	CLSID_MMDeviceEnumerator      = GUID{149, 3, 222, 188, 47, 229, 124, 70, 142, 61, 196, 87, 146, 145, 105, 46}
	IID_IMMDeviceEnumerator       = GUID{210, 100, 86, 169, 20, 150, 53, 79, 167, 70, 222, 141, 182, 54, 23, 230}
	IID_IAudioSessionManager2     = GUID{160, 153, 170, 119, 214, 27, 79, 72, 139, 199, 44, 101, 76, 154, 155, 111}
	IID_ISimpleAudioVolume        = GUID{152, 84, 206, 135, 214, 104, 229, 68, 146, 21, 109, 164, 126, 248, 131, 216}
	IID_IChannelAudioVolume       = GUID{0x61, 0x88, 0x15, 0x1C, 0x33, 0xB5, 0x30, 0x4B, 0xB1, 0xCF, 0xE8, 0x53, 0xE5, 0x1C, 0x59, 0xB8}
	IID_IAudioSessionControl2     = GUID{136, 255, 183, 191, 57, 114, 201, 79, 143, 162, 7, 201, 80, 190, 156, 109}
	IID_IUnknown                  = GUID{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}
	IID_IAudioSessionNotification = GUID{0x0B, 0xD2, 0x1D, 0x64, 0x41, 0x4D, 0xCC, 0x49, 0xAB, 0xA3, 0x17, 0x4B, 0x94, 0x77, 0xBB, 0x08}
	IID_IMMNotificationClient     = GUID{0xC9, 0xEE, 0x91, 0x79, 0x89, 0x7E, 0x85, 0x4D, 0x83, 0x90, 0x6C, 0x70, 0x3C, 0xEC, 0x60, 0xC0}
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

type App struct {
	config            ConfigData
	configPath        string
	lastConfigModTime time.Time
	managed           map[string]bool
	ignored           map[string]bool
	currentFg         string
	currentFgPid      uint32
	externalFg        string
	lastSuggestedFg   string
	selfName          string
	lastFgHwnd        uintptr
	uwpRetryCount     int

	hwnd   uintptr
	nid    NOTIFYICONDATAW
	hHook  uintptr
	hMutex uintptr
	exited bool

	lstManaged uintptr
	edtProcess uintptr
	btnAddFg   uintptr
	chkEnable  uintptr
	chkFade    uintptr
	chkAuto    uintptr
	lblCount   uintptr

	fadeMu  sync.Mutex
	fadeSeq map[string]uint64

	audioOpMu       sync.Mutex
	volMu           sync.Mutex
	sessionBases    map[string][]float32
	sessionProc     map[string]string
	touchedSessions map[string]string
	fallbackMuted   map[string]bool

	policyMu     sync.RWMutex
	policy       audioPolicySnapshot
	audioWatcher *audioSessionWatcher
}

var app = App{
	fadeSeq:         make(map[string]uint64),
	ignored:         make(map[string]bool),
	sessionBases:    make(map[string][]float32),
	sessionProc:     make(map[string]string),
	touchedSessions: make(map[string]string),
	fallbackMuted:   make(map[string]bool),
}

func (a *App) toggleEnabled() {
	a.config.Enabled = !a.config.Enabled
	a.saveConfig()
	a.applyMuteState(a.config.Fade)
	a.refreshListBox()
}

func (a *App) toggleFade() {
	a.config.Fade = !a.config.Fade
	if !a.config.Fade {
		a.cancelAllFades()
		a.applyMuteState(false)
	}
	a.saveConfig()
	a.refreshListBox()
}

func (a *App) toggleAutostart() {
	setAutostart(!isAutostartEnabled())
	a.refreshListBox()
}

func (a *App) applyTargetVolume(proc string, targetVol float64, useFade bool) {
	if useFade {
		a.fadeProcess(proc, targetVol, 1000*time.Millisecond)
		return
	}
	a.cancelFade(proc)
	a.setProcessVolume(proc, targetVol)
}

func (a *App) restoreAllManaged() {
	a.cancelAllFades()
	for p := range a.managed {
		a.setProcessVolume(p, 1.0)
		a.clearSessionStateForProc(p)
	}
}

func (a *App) isManagedMatch(procName string) bool {
	lower := strings.ToLower(strings.TrimSpace(procName))
	if lower == "" {
		return false
	}
	if a.managed[lower] {
		return true
	}
	for p := range a.managed {
		if strings.EqualFold(p, lower) {
			return true
		}
	}
	return false
}

func (a *App) resolveWithSnapshot(rawName string, pid uint32, snap *processSnapshot) string {
	lower := strings.ToLower(strings.TrimSpace(rawName))
	if lower == "" || pid == 0 || len(a.managed) == 0 || isIgnoredExternalApp(lower) || a.isManagedMatch(lower) {
		return lower
	}
	if snap == nil {
		s := buildProcessSnapshot()
		snap = &s
	}
	if ancestor := snap.findManagedAncestor(pid, a.managed); ancestor != "" {
		return ancestor
	}
	return lower
}

func (a *App) applyMuteState(useFade bool) {
	a.syncPolicySnapshot()
	if !a.config.Enabled {
		a.restoreAllManaged()
		a.updateAddFgButton()
		return
	}

	var snap *processSnapshot
	if a.currentFgPid != 0 && len(a.managed) > 0 {
		s := buildProcessSnapshot()
		snap = &s
		if !isIgnoredExternalApp(a.currentFg) && !a.isManagedMatch(a.currentFg) {
			if anc := snap.findManagedAncestor(a.currentFgPid, a.managed); anc != "" {
				a.currentFg = anc
				a.externalFg = anc
				a.syncPolicySnapshot()
			}
		}
	}

	for p := range a.managed {
		isFg := strings.EqualFold(p, a.currentFg) || (snap != nil && snap.isDescendantOf(a.currentFgPid, p))
		targetVol := 0.0
		if isFg {
			targetVol = 1.0
		}
		a.applyTargetVolume(p, targetVol, useFade && a.config.Fade)
	}
	a.updateAddFgButton()
}

func (a *App) onForegroundChangedWithPid(fgProc string, pid uint32) {
	fgProc = strings.ToLower(strings.TrimSpace(fgProc))
	if fgProc == "" {
		return
	}

	var snap *processSnapshot
	if len(a.managed) > 0 && (pid != 0 || a.currentFgPid != 0) {
		s := buildProcessSnapshot()
		snap = &s
		fgProc = a.resolveWithSnapshot(fgProc, pid, snap)
	}

	if !isIgnoredExternalApp(fgProc) {
		a.syncEditProcessWithExternalFg(fgProc)
		a.externalFg = fgProc
		a.updateAddFgButton()
	}

	if fgProc == a.currentFg {
		if a.currentFgPid != pid {
			a.currentFgPid = pid
			a.syncPolicySnapshot()
		}
		return
	}

	prev := a.currentFg
	prevPid := a.currentFgPid
	a.currentFg = fgProc
	a.currentFgPid = pid
	a.syncPolicySnapshot()

	if !a.config.Enabled {
		return
	}

	if snap != nil && prev != "" && !a.isManagedMatch(prev) && prevPid != 0 && !isIgnoredExternalApp(prev) {
		if anc := snap.findManagedAncestor(prevPid, a.managed); anc != "" {
			prev = anc
		}
	}

	if prev != "" && a.isManagedMatch(prev) {
		if snap == nil || !snap.isDescendantOf(pid, prev) {
			a.applyTargetVolume(prev, 0.0, a.config.Fade)
		}
	}

	if a.isManagedMatch(fgProc) {
		a.applyTargetVolume(fgProc, 1.0, a.config.Fade)
		if snap != nil {
			for p := range a.managed {
				if !strings.EqualFold(p, fgProc) && snap.isDescendantOf(pid, p) {
					a.applyTargetVolume(p, 1.0, a.config.Fade)
				}
			}
		}
	}
}

const maxUwpResolveRetries = 5

func (a *App) shouldPollForegroundHwnd(hwnd uintptr) bool {
	if hwnd != a.lastFgHwnd {
		a.lastFgHwnd = hwnd
		a.uwpRetryCount = 0
		return true
	}
	if strings.EqualFold(a.currentFg, "applicationframehost.exe") && a.uwpRetryCount < maxUwpResolveRetries {
		a.uwpRetryCount++
		return true
	}
	return false
}

func winEventProc(_ uintptr, event uint32, hwnd uintptr, _ int32, _ int32, _ uint32, _ uint32) uintptr {
	if event == EVENT_SYSTEM_FOREGROUND {
		app.lastFgHwnd = hwnd
		app.uwpRetryCount = 0
		name, pid := resolveProcessInfoFromWindow(hwnd)
		app.onForegroundChangedWithPid(name, pid)
	}
	return 0
}

func (a *App) exit() {
	if a.exited {
		return
	}
	a.exited = true

	a.cancelAllFades()
	a.restoreAllManaged()
	a.stopAudioWatcher()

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

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	procCoInitialize.Call(0, 2) // COINIT_APARTMENTTHREADED
	defer procCoUninitialize.Call()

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
			if existingWnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(className)), 0); existingWnd != 0 {
				procShowWindow.Call(existingWnd, SW_SHOW)
				procShowWindow.Call(existingWnd, SW_RESTORE)
				procSetForegroundWindow.Call(existingWnd)
			}
		}
		return
	}
	app.hMutex = hMutex

	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	app.selfName = strings.ToLower(filepath.Base(exePath))
	configPath := filepath.Join(exeDir, "settings.json")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if cwd, err := os.Getwd(); err == nil {
			altConfig := filepath.Join(cwd, "settings.json")
			if _, err2 := os.Stat(altConfig); err2 == nil {
				configPath = altConfig
			}
		}
	}
	if absConfig, err := filepath.Abs(configPath); err == nil {
		configPath = absConfig
	}
	app.configPath = configPath
	app.loadConfig()

	if isAutostartEnabled() {
		setAutostart(true)
	}

	hInstance, _, _ := procGetModuleHandle.Call(0)
	hIcon, _, _ := procLoadIcon.Call(hInstance, 1)
	if hIcon == 0 {
		hIcon, _, _ = procLoadIcon.Call(0, uintptr(IDI_APPLICATION))
	}
	hCursor, _, _ := procLoadCursor.Call(0, uintptr(IDC_ARROW))

	wc := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInstance,
		LpszClassName: className,
		HIcon:         hIcon,
		HIconSm:       hIcon,
		HCursor:       hCursor,
		HbrBackground: 16, // COLOR_BTNFACE + 1
	}
	procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	const (
		winWidth  = 560
		winHeight = 410
		xPos      = (1920 - winWidth) / 2
		yPos      = (1080 - winHeight) / 2
	)
	hwnd, _, _ := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("AutoMute"))),
		WS_OVERLAPPEDWINDOW&^(WS_THICKFRAME|WS_MAXIMIZEBOX),
		uintptr(xPos), uintptr(yPos), uintptr(winWidth), uintptr(winHeight),
		0, 0, hInstance, 0,
	)
	app.hwnd = hwnd

	procSetTimer.Call(hwnd, IDT_FOCUS_TIMER, 100, 0)
	app.initUI(hwnd, hInstance)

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

	hookCallback := syscall.NewCallback(winEventProc)
	app.hHook, _, _ = procSetWinEventHook.Call(
		EVENT_SYSTEM_FOREGROUND,
		EVENT_SYSTEM_FOREGROUND,
		0,
		hookCallback,
		0, 0,
		WINEVENT_OUTOFCONTEXT|WINEVENT_SKIPOWNPROCESS,
	)

	initHwnd, _, _ := procGetForegroundWindow.Call()
	app.lastFgHwnd = initHwnd
	initFg, initPid := resolveProcessInfoFromWindow(initHwnd)
	initFg = app.resolveWithSnapshot(initFg, initPid, nil)
	app.currentFg = initFg
	app.currentFgPid = initPid
	if !isIgnoredExternalApp(initFg) {
		app.syncEditProcessWithExternalFg(initFg)
		app.externalFg = initFg
	}
	app.applyMuteState(false)
	app.refreshListBox()
	app.startAudioWatcher()

	if !shouldStartMinimized(os.Args[1:]) {
		procShowWindow.Call(hwnd, SW_SHOW)
		procUpdateWindow.Call(hwnd)
		procSetForegroundWindow.Call(hwnd)
	}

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
