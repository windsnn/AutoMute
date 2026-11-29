package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

func showMsgBox(hwnd uintptr, text, title string, flags uint32) uintptr {
	ret, _, _ := procMessageBox.Call(
		hwnd,
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(text))),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(title))),
		uintptr(flags),
	)
	return ret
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

func (a *App) initUI(hwnd, hInstance uintptr) {
	hFont, _, _ := procCreateFont.Call(
		15, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Microsoft YaHei UI"))),
	)
	if hFont == 0 {
		hFont, _, _ = procGetStockObject.Call(17)
	}

	createControl("STATIC", "静音列表", 0, 20, 14, 260, 18, 0, hwnd, hInstance, hFont)
	a.lblCount = createControl("STATIC", "共 0 项", SS_RIGHT, 290, 14, 100, 18, IDC_LBL_COUNT, hwnd, hInstance, hFont)

	a.lstManaged = createControl("LISTBOX", "", WS_BORDER|WS_VSCROLL|LBS_NOTIFY, 20, 36, 370, 152, IDC_LST_MANAGED, hwnd, hInstance, hFont)

	createControl("BUTTON", "移除选中", BS_PUSHBUTTON, 404, 36, 120, 32, IDC_BTN_REMOVE, hwnd, hInstance, hFont)
	createControl("BUTTON", "清空列表", BS_PUSHBUTTON, 404, 76, 120, 32, IDC_BTN_CLEAR, hwnd, hInstance, hFont)
	createControl("BUTTON", "配置文件", BS_PUSHBUTTON, 404, 116, 120, 32, IDC_BTN_OPEN_CONFIG, hwnd, hInstance, hFont)
	createControl("BUTTON", "重置音频", BS_PUSHBUTTON, 404, 156, 120, 32, IDC_BTN_RESET_AUDIO, hwnd, hInstance, hFont)

	createControl("STATIC", "添加进程", 0, 20, 208, 65, 20, 0, hwnd, hInstance, hFont)
	a.edtProcess = createControl("EDIT", "", WS_BORDER|ES_AUTOHSCROLL, 88, 204, 216, 26, IDC_EDT_PROCESS, hwnd, hInstance, hFont)
	createControl("BUTTON", "浏览...", BS_PUSHBUTTON, 314, 203, 82, 28, IDC_BTN_BROWSE, hwnd, hInstance, hFont)
	createControl("BUTTON", "添加", BS_PUSHBUTTON, 404, 203, 120, 28, IDC_BTN_ADD, hwnd, hInstance, hFont)

	a.btnAddFg = createControl("BUTTON", "等待捕获前台应用", BS_PUSHBUTTON, 20, 241, 504, 32, IDC_BTN_ADDFG, hwnd, hInstance, hFont)

	a.chkEnable = createControl("BUTTON", "启用自动静音", BS_AUTOCHECKBOX, 20, 289, 155, 24, IDC_CHK_ENABLE, hwnd, hInstance, hFont)
	a.chkFade = createControl("BUTTON", "淡入淡出 (1.0s)", BS_AUTOCHECKBOX, 185, 289, 175, 24, IDC_CHK_FADE, hwnd, hInstance, hFont)
	a.chkAuto = createControl("BUTTON", "开机自启动", BS_AUTOCHECKBOX, 370, 289, 154, 24, IDC_CHK_AUTOSTART, hwnd, hInstance, hFont)

	createControl("STATIC", "提示：切换至目标窗口后可一键添加；关闭窗口将最小化至系统托盘。", 0, 20, 328, 504, 18, 0, hwnd, hInstance, hFont)
}

func (a *App) updateAddFgButton() {
	if a.btnAddFg == 0 {
		return
	}
	label := "等待捕获前台应用"
	if a.externalFg != "" {
		if a.managed[a.externalFg] {
			label = fmt.Sprintf("移除前台应用: %s", a.externalFg)
		} else {
			label = fmt.Sprintf("添加前台应用: %s", a.externalFg)
		}
	}
	procSetWindowText.Call(a.btnAddFg, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(label))))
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

	boolToCheck := func(b bool) uintptr {
		if b {
			return BST_CHECKED
		}
		return BST_UNCHECKED
	}
	procSendMessage.Call(a.chkEnable, BM_SETCHECK, boolToCheck(a.config.Enabled), 0)
	procSendMessage.Call(a.chkFade, BM_SETCHECK, boolToCheck(a.config.Fade), 0)
	procSendMessage.Call(a.chkAuto, BM_SETCHECK, boolToCheck(isAutostartEnabled()), 0)

	if a.lblCount != 0 {
		txt := fmt.Sprintf("共 %d 项", len(procs))
		procSetWindowText.Call(a.lblCount, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(txt))))
	}
	a.updateAddFgButton()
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
		return
	}
	if !strings.EqualFold(curText, fgProc) {
		procSetWindowText.Call(a.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(fgProc))))
	}
	a.lastSuggestedFg = fgProc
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
		LpstrTitle:  syscall.StringToUTF16Ptr("选择应用程序 (.exe)"),
		Flags:       OFN_EXPLORER | OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR,
	}
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))

	if ret, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn))); ret != 0 {
		return strings.ToLower(filepath.Base(syscall.UTF16ToString(fileBuf[:])))
	}
	return ""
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

	checkFlag := func(b bool) uintptr {
		if b {
			return MF_STRING | MF_CHECKED
		}
		return MF_STRING
	}
	procAppendMenu.Call(hMenu, checkFlag(app.config.Enabled), uintptr(IDM_TRAY_TOGGLE), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("启用自动静音"))))
	procAppendMenu.Call(hMenu, checkFlag(app.config.Fade), uintptr(IDM_TRAY_FADE), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("淡入淡出 (1.0s)"))))
	procAppendMenu.Call(hMenu, checkFlag(isAutostartEnabled()), uintptr(IDM_TRAY_AUTOSTART), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("开机自启动"))))

	procAppendMenu.Call(hMenu, MF_SEPARATOR, 0, 0)
	procAppendMenu.Call(hMenu, MF_STRING, uintptr(IDM_TRAY_EXIT), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("退出"))))

	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, TPM_BOTTOMALIGN|TPM_RIGHTALIGN, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessage.Call(hwnd, 0, 0, 0)
}

func (a *App) removeManagedProcess(pName string) {
	a.cancelFade(pName)
	delete(a.managed, pName)
	a.syncPolicySnapshot()
	a.saveConfig()
	a.setProcessVolume(pName, 1.0)
	a.clearSessionStateForProc(pName)
	a.refreshListBox()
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
			fgHwnd, _, _ := procGetForegroundWindow.Call()
			if !app.shouldPollForegroundHwnd(fgHwnd) {
				return 0
			}
			if fg, pid := resolveProcessInfoFromWindow(fgHwnd); fg != "" {
				app.onForegroundChangedWithPid(fg, pid)
			}
		}
		return 0

	case WM_TRAYICON:
		if lParam == WM_LBUTTONDBL || lParam == WM_LBUTTONUP {
			app.checkReloadConfig()
			procShowWindow.Call(hwnd, SW_RESTORE)
			procSetForegroundWindow.Call(hwnd)
			app.refreshListBox()
		} else if lParam == WM_RBUTTONUP {
			app.checkReloadConfig()
			showTrayMenu(hwnd)
		}
		return 0

	case WM_COMMAND:
		switch int(wParam & 0xffff) {
		case IDC_BTN_ADD:
			var buf [256]uint16
			procGetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(&buf[0])), 256)
			name := cleanProcessName(syscall.UTF16ToString(buf[:]))
			if name == "" {
				showMsgBox(hwnd, "请输入进程名称（如 game.exe）或点击“浏览...”选择可执行文件。", "提示", MB_OK|MB_ICONINFORMATION)
				return 0
			}
			if isIgnoredExternalApp(name) {
				showMsgBox(hwnd, fmt.Sprintf("“%s”属于系统保留或忽略进程，无法添加。", name), "提示", MB_OK|MB_ICONINFORMATION)
				return 0
			}
			if app.managed[name] {
				showMsgBox(hwnd, fmt.Sprintf("“%s”已在托管列表中。", name), "提示", MB_OK|MB_ICONINFORMATION)
				return 0
			}
			app.managed[name] = true
			app.saveConfig()
			app.applyMuteState(app.config.Fade)
			app.refreshListBox()
			procSetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(""))))

		case IDC_BTN_ADDFG:
			if app.externalFg != "" && !isIgnoredExternalApp(app.externalFg) {
				if app.managed[app.externalFg] {
					msg := fmt.Sprintf("确认移除“%s”并恢复其音频？", app.externalFg)
					if showMsgBox(hwnd, msg, "确认移除", MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2) == IDYES {
						app.removeManagedProcess(app.externalFg)
					}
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
			if exeName := browseExe(hwnd); exeName != "" {
				procSetWindowText.Call(app.edtProcess, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(exeName))))
			}

		case IDC_BTN_REMOVE:
			idx, _, _ := procSendMessage.Call(app.lstManaged, LB_GETCURSEL, 0, 0)
			if int(idx) < 0 {
				return 0
			}
			var buf [256]uint16
			procSendMessage.Call(app.lstManaged, LB_GETTEXT, idx, uintptr(unsafe.Pointer(&buf[0])))
			pName := syscall.UTF16ToString(buf[:])
			if pName == "" {
				return 0
			}
			msg := fmt.Sprintf("确认移除“%s”并恢复其音频？", pName)
			if showMsgBox(hwnd, msg, "确认移除", MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2) == IDYES {
				app.removeManagedProcess(pName)
			}

		case IDC_BTN_CLEAR:
			count := len(app.managed)
			if count == 0 {
				return 0
			}
			msg := fmt.Sprintf("确认清空全部 %d 项并恢复其音频？", count)
			if showMsgBox(hwnd, msg, "确认清空", MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2) == IDYES {
				app.restoreAllManaged()
				app.managed = make(map[string]bool)
				app.syncPolicySnapshot()
				app.saveConfig()
				app.refreshListBox()
			}

		case IDC_BTN_OPEN_CONFIG:
			app.openConfigFile(hwnd)

		case IDC_BTN_RESET_AUDIO:
			if showMsgBox(hwnd, "将重置所有活动音频会话的声道音量与静音状态，是否继续？", "重置音频", MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2) == IDYES {
				app.resetAllChannelVolumes()
			}

		case IDC_CHK_ENABLE, IDM_TRAY_TOGGLE:
			app.toggleEnabled()

		case IDC_CHK_FADE, IDM_TRAY_FADE:
			app.toggleFade()

		case IDC_CHK_AUTOSTART, IDM_TRAY_AUTOSTART:
			app.toggleAutostart()

		case IDM_TRAY_SHOW:
			app.checkReloadConfig()
			procShowWindow.Call(hwnd, SW_SHOW)
			procSetForegroundWindow.Call(hwnd)
			app.refreshListBox()

		case IDM_TRAY_EXIT:
			app.exit()
		}
		return 0

	case WM_DESTROY:
		app.exit()
		return 0
	}

	ret, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
