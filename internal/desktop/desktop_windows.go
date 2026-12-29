//go:build windows

package desktop

import (
	"context"
	_ "embed"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed assets/appicon.png
var winAppIconPNG []byte

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegClassEx, pCreateWinEx, pDestroyWin = user32.NewProc("RegisterClassExW"), user32.NewProc("CreateWindowExW"), user32.NewProc("DestroyWindow")
	pDefWndProc, pGetMsg, pTransMsg        = user32.NewProc("DefWindowProcW"), user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage")
	pDispMsg, pPostMsg, pPostQuit          = user32.NewProc("DispatchMessageW"), user32.NewProc("PostMessageW"), user32.NewProc("PostQuitMessage")
	pPopupMenu, pAppendMenu, pTrackMenu    = user32.NewProc("CreatePopupMenu"), user32.NewProc("AppendMenuW"), user32.NewProc("TrackPopupMenu")
	pDestroyMenu, pCursorPos, pSetFgWin    = user32.NewProc("DestroyMenu"), user32.NewProc("GetCursorPos"), user32.NewProc("SetForegroundWindow")
	pShowWin, pIsVisible, pGetWinText      = user32.NewProc("ShowWindow"), user32.NewProc("IsWindowVisible"), user32.NewProc("GetWindowTextW")
	pEnumWins, pLoadIcon, pCreateIconRes   = user32.NewProc("EnumWindows"), user32.NewProc("LoadIconW"), user32.NewProc("CreateIconFromResourceEx")
	pDestroyIcon, pOpenClip, pEmptyClip    = user32.NewProc("DestroyIcon"), user32.NewProc("OpenClipboard"), user32.NewProc("EmptyClipboard")
	pSetClip, pCloseClip                   = user32.NewProc("SetClipboardData"), user32.NewProc("CloseClipboard")
	pShellNotify                           = shell32.NewProc("Shell_NotifyIconW")
	pGetModHandle, pGetUILang              = kernel32.NewProc("GetModuleHandleW"), kernel32.NewProc("GetUserDefaultUILanguage")
	pGlobalAlloc, pGlobalLock, pGlobalUnl  = kernel32.NewProc("GlobalAlloc"), kernel32.NewProc("GlobalLock"), kernel32.NewProc("GlobalUnlock")
	pGlobalFree, pRtlMoveMem               = kernel32.NewProc("GlobalFree"), kernel32.NewProc("RtlMoveMemory")
)

const (
	wmDestroy, wmClose, wmCommand                    = 0x0002, 0x0010, 0x0111
	wmTrayIcon, wmUpdateTip                          = 0x0401, 0x0402
	wmLButtonUp, wmLButtonDbl                        = 0x0202, 0x0203
	wmRButtonUp, wmContextMenu                       = 0x0205, 0x007B
	nimAdd, nimModify, nimDelete                     = 0, 1, 2
	nifMessage, nifIcon, nifTip                      = 1, 2, 4
	mfString, mfGrayed, mfSep                        = 0, 1, 0x0800
	tpmFlags                                         = 0x0002 | 0x0020 | 0x0100
	swRestore, idiApp, cfUnicodeText, gmemMoveable   = 9, 32512, 13, 0x0002
	menuIDStatus, menuIDOpen, menuIDCopy, menuIDQuit = 1000, 1001, 1002, 1003
)

type winPoint struct{ x, y int32 }
type winMsg struct {
	hWnd    syscall.Handle
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}
type wndClassExW struct {
	cbSize, style                            uint32
	lpfnWndProc                              uintptr
	cbClsExtra, cbWndExtra                   int32
	hInstance, hIcon, hCursor, hbrBackground syscall.Handle
	lpszMenuName, lpszClassName              *uint16
	hIconSm                                  syscall.Handle
}
type notifyIconDataW struct {
	cbSize                        uint32
	hWnd                          syscall.Handle
	uID, uFlags, uCallbackMessage uint32
	hIcon                         syscall.Handle
	szTip                         [128]uint16
	dwState, dwStateMask          uint32
	szInfo                        [256]uint16
	uTimeoutOrVer                 uint32
	szInfoTitle                   [64]uint16
	dwInfoFlags                   uint32
	guidItem                      [16]byte
	hBalloonIcon                  syscall.Handle
}

var (
	winMu        sync.RWMutex
	winCfg       Config
	winHwnd      syscall.Handle
	winIcon      syscall.Handle
	winStatusTip string
	winLangMode  atomic.Int32 // -1=auto, 0=zh, 1=en
)

func init()                   { winLangMode.Store(-1) }
func supportedPlatform() bool { return true }
func setThemePlatform(bool)   {}

func winIsEnglish() bool {
	if m := winLangMode.Load(); m >= 0 {
		return m == 1
	}
	langID, _, _ := pGetUILang.Call()
	return (langID & 0x03FF) != 0x04
}

func defaultStatusTip() string {
	if winIsEnglish() {
		return "Tunno — Running"
	}
	return "Tunno — 运行中"
}

func loadTrayIcon() syscall.Handle {
	if len(winAppIconPNG) > 0 {
		if h, _, _ := pCreateIconRes.Call(uintptr(unsafe.Pointer(&winAppIconPNG[0])), uintptr(len(winAppIconPNG)), 1, 0x00030000, 32, 32, 0); h != 0 {
			return syscall.Handle(h)
		}
	}
	h, _, _ := pLoadIcon.Call(0, idiApp)
	return syscall.Handle(h)
}

func setUTF16Fixed(dst []uint16, s string) {
	clear(dst)
	if u16, err := syscall.UTF16FromString(s); err == nil {
		copy(dst[:len(dst)-1], u16)
	}
}

func updateTrayTooltip(hwnd syscall.Handle) {
	if hwnd == 0 {
		return
	}
	winMu.RLock()
	tip, icon := winStatusTip, winIcon
	winMu.RUnlock()
	if tip == "" {
		tip = defaultStatusTip()
	}
	nid := notifyIconDataW{hWnd: hwnd, uID: 1, uFlags: nifTip | nifIcon, hIcon: icon}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	setUTF16Fixed(nid.szTip[:], tip)
	_, _, _ = pShellNotify.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func copyToWindowsClipboard(text string) {
	u16, err := syscall.UTF16FromString(text)
	if text == "" || err != nil || len(u16) == 0 {
		return
	}
	sz := uintptr(len(u16) * 2)
	hMem, _, _ := pGlobalAlloc.Call(gmemMoveable, sz)
	if hMem == 0 {
		return
	}
	ptr, _, _ := pGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = pGlobalFree.Call(hMem)
		return
	}
	_, _, _ = pRtlMoveMem.Call(ptr, uintptr(unsafe.Pointer(&u16[0])), sz)
	_, _, _ = pGlobalUnl.Call(hMem)
	if ok, _, _ := pOpenClip.Call(0); ok == 0 {
		_, _, _ = pGlobalFree.Call(hMem)
		return
	}
	_, _, _ = pEmptyClip.Call()
	r, _, _ := pSetClip.Call(cfUnicodeText, hMem)
	_, _, _ = pCloseClip.Call()
	if r == 0 {
		_, _, _ = pGlobalFree.Call(hMem)
	}
}

func focusExistingTunnoWindow() bool {
	var found syscall.Handle
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if vis, _, _ := pIsVisible.Call(hwnd); vis == 0 {
			return 1
		}
		var buf [256]uint16
		if n, _, _ := pGetWinText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n > 0 && strings.Contains(syscall.UTF16ToString(buf[:n]), "Tunno") {
			found = syscall.Handle(hwnd)
			return 0
		}
		return 1
	})
	_, _, _ = pEnumWins.Call(cb, 0)
	if found != 0 {
		_, _, _ = pShowWin.Call(uintptr(found), swRestore)
		_, _, _ = pSetFgWin.Call(uintptr(found))
		return true
	}
	return false
}

func showTrayContextMenu(hwnd syscall.Handle) {
	menu, _, _ := pPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer pDestroyMenu.Call(menu)

	winMu.RLock()
	statusText := winStatusTip
	winMu.RUnlock()
	if statusText == "" {
		statusText = defaultStatusTip()
	}
	openL, copyL, quitL := "打开 Tunno", "复制 AI 接入提示词", "退出 Tunno"
	if winIsEnglish() {
		openL, copyL, quitL = "Open Tunno", "Copy AI Setup Prompt", "Quit Tunno"
	}
	add := func(flags, id uintptr, label string) {
		var lp uintptr
		if label != "" {
			p, _ := syscall.UTF16PtrFromString(label)
			lp = uintptr(unsafe.Pointer(p))
		}
		_, _, _ = pAppendMenu.Call(menu, flags, id, lp)
	}
	add(mfString|mfGrayed, menuIDStatus, statusText)
	add(mfSep, 0, "")
	add(mfString, menuIDOpen, openL)
	add(mfString, menuIDCopy, copyL)
	add(mfSep, 0, "")
	add(mfString, menuIDQuit, quitL)

	var pt winPoint
	_, _, _ = pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = pSetFgWin.Call(uintptr(hwnd))
	if cmdID, _, _ := pTrackMenu.Call(menu, tpmFlags, uintptr(pt.x), uintptr(pt.y), 0, uintptr(hwnd), 0); cmdID != 0 {
		_, _, _ = pPostMsg.Call(uintptr(hwnd), wmCommand, cmdID, 0)
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmTrayIcon:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDbl:
			go showWindowPlatform()
		case wmRButtonUp, wmContextMenu:
			showTrayContextMenu(syscall.Handle(hwnd))
		}
		return 0
	case wmUpdateTip:
		updateTrayTooltip(syscall.Handle(hwnd))
		return 0
	case wmCommand:
		switch wParam & 0xFFFF {
		case menuIDOpen:
			go showWindowPlatform()
		case menuIDCopy:
			winMu.RLock()
			prompt := winCfg.PromptText
			winMu.RUnlock()
			copyToWindowsClipboard(prompt)
		case menuIDQuit:
			winMu.RLock()
			onQuit := winCfg.OnQuit
			winMu.RUnlock()
			if onQuit != nil {
				go onQuit()
			}
			_, _, _ = pDestroyWin.Call(hwnd)
		}
		return 0
	case wmClose:
		_, _, _ = pDestroyWin.Call(hwnd)
		return 0
	case wmDestroy:
		nid := notifyIconDataW{hWnd: syscall.Handle(hwnd), uID: 1}
		nid.cbSize = uint32(unsafe.Sizeof(nid))
		_, _, _ = pShellNotify.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		_, _, _ = pPostQuit.Call(0)
		return 0
	}
	ret, _, _ := pDefWndProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func runPlatform(ctx context.Context, cfg Config) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	winMu.Lock()
	winCfg = cfg
	winMu.Unlock()

	hInst, _, _ := pGetModHandle.Call(0)
	className, _ := syscall.UTF16PtrFromString("TunnoTrayWindowClass")
	winTitle, _ := syscall.UTF16PtrFromString("Tunno Tray")
	wc := wndClassExW{cbSize: uint32(unsafe.Sizeof(wndClassExW{})), lpfnWndProc: syscall.NewCallback(trayWndProc), hInstance: syscall.Handle(hInst), lpszClassName: className}
	_, _, _ = pRegClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	hwndRaw, _, _ := pCreateWinEx.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(winTitle)), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwndRaw == 0 {
		<-ctx.Done()
		return
	}
	hwnd, icon := syscall.Handle(hwndRaw), loadTrayIcon()
	winMu.Lock()
	winHwnd, winIcon = hwnd, icon
	winMu.Unlock()
	defer func() {
		winMu.Lock()
		winHwnd, winIcon = 0, 0
		winMu.Unlock()
		if icon != 0 {
			_, _, _ = pDestroyIcon.Call(uintptr(icon))
		}
	}()

	nid := notifyIconDataW{hWnd: hwnd, uID: 1, uFlags: nifMessage | nifIcon | nifTip, uCallbackMessage: wmTrayIcon, hIcon: icon}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	setUTF16Fixed(nid.szTip[:], defaultStatusTip())
	_, _, _ = pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

	stopBg := make(chan struct{})
	defer close(stopBg)
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopBg:
				return
			case <-ctx.Done():
				quitPlatform()
				return
			case <-ticker.C:
				if cfg.StatusText != nil {
					if s := cfg.StatusText(); s != "" {
						winMu.Lock()
						changed, h := s != winStatusTip, winHwnd
						winStatusTip = s
						winMu.Unlock()
						if changed && h != 0 {
							_, _, _ = pPostMsg.Call(uintptr(h), wmUpdateTip, 0, 0)
						}
					}
				}
			}
		}
	}()

	var m winMsg
	for {
		if r, _, _ := pGetMsg.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			break
		}
		_, _, _ = pTransMsg.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = pDispMsg.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func showWindowPlatform() {
	if focusExistingTunnoWindow() {
		return
	}
	winMu.RLock()
	onOpen := winCfg.OnOpenBrowser
	winMu.RUnlock()
	if onOpen != nil {
		go onOpen()
	}
}

func postWinMsg(msg uint32) {
	winMu.RLock()
	h := winHwnd
	winMu.RUnlock()
	if h != 0 {
		_, _, _ = pPostMsg.Call(uintptr(h), uintptr(msg), 0, 0)
	}
}

func setLanguagePlatform(lang string) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "en", "en-us", "en_us":
		winLangMode.Store(1)
	case "zh", "zh-cn", "zh_cn":
		winLangMode.Store(0)
	default:
		winLangMode.Store(-1)
	}
	postWinMsg(wmUpdateTip)
}

func quitPlatform() { postWinMsg(wmClose) }
