//go:build windows

package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"

	"cloudvault/internal/appearance"
	"cloudvault/internal/engine"
	"cloudvault/internal/webui"
)

//go:embed app.ico
var appIconBytes []byte

const (
	wmClose       = 0x0010
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmSetIcon     = 0x0080
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmTray        = 0x8001 // WM_APP + 1
	wmUpdateTip   = 0x8003 // WM_APP + 3
	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nifMessage    = 0x00000001
	nifIcon       = 0x00000002
	nifTip        = 0x00000004
	tpmRightBtn   = 0x0002
	tpmReturnCmd  = 0x0100
	idiApp        = 32512
	imageIcon     = 1
	lrLoadFromFil = 0x00000010
	swHide        = 0
	swShow        = 5
	swRestore     = 9
	gwlWndProc    = -4
	iconSmall     = 0
	iconBig       = 1

	dwmUseImmersiveDarkMode   = 20
	dwmUseImmersiveDarkMode19 = 19
	dwmSystemBackdropType     = 38
	dwmBackdropNone           = 1 // Solid
	dwmBackdropMica           = 2 // Mica
	dwmBackdropAcrylic        = 3 // Acrylic (also honest fallback for glass)
	dwmBackdropMicaAlt        = 4 // Mica Alt

	cmdOpenUI    = 1001
	cmdOpenDrive = 1002
	cmdMount     = 1003
	cmdUnmount   = 1004
	cmdQuit      = 1005
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procGetModuleHandleW   = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW   = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW    = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW     = modUser32.NewProc("DefWindowProcW")
	procGetMessageW        = modUser32.NewProc("GetMessageW")
	procTranslateMessage   = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW   = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage    = modUser32.NewProc("PostQuitMessage")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procSendMessageW       = modUser32.NewProc("SendMessageW")
	procLoadIconW          = modUser32.NewProc("LoadIconW")
	procLoadImageW         = modUser32.NewProc("LoadImageW")
	procCreatePopupMenu    = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW        = modUser32.NewProc("AppendMenuW")
	procDestroyMenu        = modUser32.NewProc("DestroyMenu")
	procTrackPopupMenu     = modUser32.NewProc("TrackPopupMenu")
	procGetCursorPos       = modUser32.NewProc("GetCursorPos")
	procSetForegroundWnd   = modUser32.NewProc("SetForegroundWindow")
	procShowWindow         = modUser32.NewProc("ShowWindow")
	procIsIconic           = modUser32.NewProc("IsIconic")
	procSetWindowLongPtrW  = modUser32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW    = modUser32.NewProc("CallWindowProcW")
	procShellNotifyIconW   = modShell32.NewProc("Shell_NotifyIconW")
	procDwmSetWindowAttrib = modDwmapi.NewProc("DwmSetWindowAttribute")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
}

var (
	trayEngine  *engine.Engine
	trayUI      *webui.Server
	trayHwnd    atomic.Uintptr
	mainHwnd    uintptr
	origWndProc uintptr
	appQuitting atomic.Bool
	activeWV    atomic.Pointer[webview2.WebView]
	trayNID     notifyIconDataW
	lastTrayTip string
)

func formatTrayTooltip(st engine.State) string {
	en := st.Language == "en"
	tip := "CloudVault Drive"
	if st.Mounted != nil {
		if en {
			tip += " — " + st.Mounted.Target + ": mounted"
		} else {
			tip += " — " + st.Mounted.Target + ": подключён"
		}
	} else if st.Status == "connected" {
		if en {
			tip += " — ready"
		} else {
			tip += " — готов"
		}
	} else if st.Status == "reconnecting" {
		if en {
			tip += " — connecting..."
		} else {
			tip += " — подключение..."
		}
	}
	ups, downs := 0, 0
	for _, tr := range st.Transfers {
		if tr.Type == "upload" {
			ups++
		} else if tr.Type == "download" {
			downs++
		}
	}
	if ups > 0 || downs > 0 {
		if en {
			if ups > 0 && downs > 0 {
				tip += " · ↑" + strconv.Itoa(ups) + " ↓" + strconv.Itoa(downs)
			} else if ups > 0 {
				tip += " · uploading (" + strconv.Itoa(ups) + ")"
			} else {
				tip += " · downloading (" + strconv.Itoa(downs) + ")"
			}
		} else {
			if ups > 0 && downs > 0 {
				tip += " · ↑" + strconv.Itoa(ups) + " ↓" + strconv.Itoa(downs)
			} else if ups > 0 {
				tip += " · загрузка (" + strconv.Itoa(ups) + ")"
			} else {
				tip += " · скачивание (" + strconv.Itoa(downs) + ")"
			}
		}
	}
	runes := []rune(tip)
	if len(runes) > 120 {
		tip = string(runes[:120])
	}
	return tip
}

func updateTrayTooltip() {
	if trayHwnd.Load() == 0 || trayEngine == nil {
		return
	}
	next := formatTrayTooltip(trayEngine.State())
	if next == lastTrayTip {
		return
	}
	lastTrayTip = next
	var zero [128]uint16
	trayNID.szTip = zero
	if utf16Tip, err := syscall.UTF16FromString(next); err == nil {
		copy(trayNID.szTip[:], utf16Tip)
	}
	trayNID.uFlags = nifTip
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&trayNID)))
}

func loadAppIcons(dataDir string) (small, big uintptr) {
	if len(appIconBytes) > 0 && dataDir != "" {
		icoPath := filepath.Join(dataDir, "app.ico")
		_ = os.WriteFile(icoPath, appIconBytes, 0o600)
		if p, err := syscall.UTF16PtrFromString(icoPath); err == nil {
			small, _, _ = procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, 16, 16, lrLoadFromFil)
			big, _, _ = procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, 256, 256, lrLoadFromFil)
		}
	}
	if small == 0 || big == 0 {
		def, _, _ := procLoadIconW.Call(0, idiApp)
		if small == 0 {
			small = def
		}
		if big == 0 {
			big = def
		}
	}
	return small, big
}

func applyWindowAppearance(hwnd uintptr, res appearance.Resolved) {
	if hwnd == 0 {
		return
	}
	var dark int32 = 1
	if res.Theme == "light" {
		dark = 0
	}
	hr, _, _ := procDwmSetWindowAttrib.Call(hwnd, dwmUseImmersiveDarkMode, uintptr(unsafe.Pointer(&dark)), 4)
	if hr != 0 {
		procDwmSetWindowAttrib.Call(hwnd, dwmUseImmersiveDarkMode19, uintptr(unsafe.Pointer(&dark)), 4)
	}
	var backdrop int32 = dwmBackdropNone
	switch res.EffectiveBackdrop {
	case "mica":
		backdrop = dwmBackdropMica
	case "mica_alt":
		backdrop = dwmBackdropMicaAlt
	case "acrylic":
		backdrop = dwmBackdropAcrylic
	default:
		backdrop = dwmBackdropNone
	}
	// On Windows 10 attribute 38 returns E_INVALIDARG — falls back cleanly to solid.
	hr, _, _ = procDwmSetWindowAttrib.Call(hwnd, dwmSystemBackdropType, uintptr(unsafe.Pointer(&backdrop)), 4)
	if hr != 0 && backdrop != dwmBackdropNone {
		solid := int32(dwmBackdropNone)
		procDwmSetWindowAttrib.Call(hwnd, dwmSystemBackdropType, uintptr(unsafe.Pointer(&solid)), 4)
	}
}

func showMainWindow() {
	if wvp := activeWV.Load(); wvp != nil {
		(*wvp).Dispatch(func() {
			if mainHwnd == 0 {
				return
			}
			if r, _, _ := procIsIconic.Call(mainHwnd); r != 0 {
				procShowWindow.Call(mainHwnd, swRestore)
			} else {
				procShowWindow.Call(mainHwnd, swShow)
			}
			procSetForegroundWnd.Call(mainHwnd)
		})
		return
	}
	go webui.OpenAppWindow(trayUI.LaunchURL())
}

func requestQuit() {
	appQuitting.Store(true)
	if hwnd := trayHwnd.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	if wvp := activeWV.Load(); wvp != nil {
		wv := *wvp
		wv.Dispatch(func() {
			wv.Terminate()
		})
	}
}

func subclassWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if message == wmClose && !appQuitting.Load() {
		// Hide to system tray instead of killing the mounted drive.
		procShowWindow.Call(hwnd, swHide)
		return 0
	}
	ret, _, _ := procCallWindowProcW.Call(origWndProc, hwnd, uintptr(message), wParam, lParam)
	return ret
}

func runWithTray(eng *engine.Engine, ui *webui.Server, dataDir string, hidden bool, sigCh <-chan os.Signal, shutdown func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	trayEngine = eng
	trayUI = ui
	smallIcon, bigIcon := loadAppIcons(dataDir)

	// Start native system tray on its own message-loop thread.
	go runTrayLoop(smallIcon, dataDir)

	go func() {
		<-sigCh
		requestQuit()
	}()

	// Create standalone native Windows desktop window powered by WebView2 (zero browser chrome).
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir, "webview2"),
		WindowOptions: webview2.WindowOptions{
			Title:  "CloudVault Drive",
			Width:  1080,
			Height: 740,
			Center: true,
		},
	})
	// Check fallback when WebView2 is unavailable.
	if w == nil {
		eng.Log("WebView2 unavailable — falling back to browser window.")
		if !hidden {
			go webui.OpenAppWindow(ui.LaunchURL())
		}
		for !appQuitting.Load() {
			time.Sleep(100 * time.Millisecond)
		}
		shutdown()
		return
	}

	activeWV.Store(&w)
	mainHwnd = uintptr(w.Window())
	w.SetSize(880, 580, webview2.HintMin)
	applyWindowAppearance(mainHwnd, eng.Appearance())
	eng.SetOnAppearanceChange(func(res appearance.Resolved) {
		if wvp := activeWV.Load(); wvp != nil {
			(*wvp).Dispatch(func() {
				applyWindowAppearance(mainHwnd, res)
			})
		}
	})
	procSendMessageW.Call(mainHwnd, wmSetIcon, iconSmall, smallIcon)
	procSendMessageW.Call(mainHwnd, wmSetIcon, iconBig, bigIcon)

	// Intercept X button -> hide to tray instead of quitting.
	idx := int32(gwlWndProc)
	origWndProc, _, _ = procSetWindowLongPtrW.Call(mainHwnd, uintptr(idx), syscall.NewCallback(subclassWndProc))

	if hidden {
		procShowWindow.Call(mainHwnd, swHide)
	}
	if !appQuitting.Load() {
		w.Navigate(ui.LaunchURL())
		w.Run()
	}

	appQuitting.Store(true)
	if hwnd := trayHwnd.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	activeWV.Store(nil)
	w.Destroy()
	shutdown()
}

func runTrayLoop(hIcon uintptr, dataDir string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className, _ := syscall.UTF16PtrFromString(trayWindowClass(dataDir))
	hInst, _, _ := procGetModuleHandleW.Call(0)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		hIcon:         hIcon,
		lpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	trayHwnd.Store(hwnd)

	trayNID = notifyIconDataW{}
	trayNID.cbSize = uint32(unsafe.Sizeof(trayNID))
	trayNID.hWnd = hwnd
	trayNID.uID = 1
	trayNID.uFlags = nifMessage | nifIcon | nifTip
	trayNID.uCallbackMessage = wmTray
	trayNID.hIcon = hIcon
	lastTrayTip = formatTrayTooltip(trayEngine.State())
	tip, _ := syscall.UTF16FromString(lastTrayTip)
	copy(trayNID.szTip[:], tip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&trayNID)))
	defer procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&trayNID)))

	ch, unsub := trayEngine.Subscribe()
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	defer unsub()
	go func() {
		for {
			select {
			case <-ch:
				if !appQuitting.Load() {
					procPostMessageW.Call(hwnd, wmUpdateTip, 0, 0)
				}
			case <-stopWatch:
				return
			}
		}
	}()

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func trayWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmTray:
		switch lParam {
		case wmLButtonUp:
			showMainWindow()
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case wmShowUI:
		showMainWindow()
		return 0
	case wmShutdown:
		requestQuit()
		return 0
	case wmUpdateTip:
		updateTrayTooltip()
		return 0
	case wmCommand:
		handleTrayCommand(wParam & 0xFFFF)
		return 0
	case wmClose, wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	appendItem := func(id uintptr, label string) {
		p, _ := syscall.UTF16PtrFromString(label)
		procAppendMenuW.Call(menu, 0, id, uintptr(unsafe.Pointer(p)))
	}
	appendSep := func() {
		procAppendMenuW.Call(menu, 0x0800, 0, 0) // MF_SEPARATOR
	}

	st := trayEngine.State()
	if st.Language == "en" {
		appendItem(cmdOpenUI, "Open CloudVault Drive")
		if st.Mounted != nil {
			appendItem(cmdOpenDrive, "Open drive "+st.Mounted.Target+":")
			appendItem(cmdUnmount, "Unmount drive")
		} else if st.Status == "connected" {
			appendItem(cmdMount, "Mount drive")
		}
		appendSep()
		appendItem(cmdQuit, "Quit")
	} else {
		appendItem(cmdOpenUI, "Открыть CloudVault Drive")
		if st.Mounted != nil {
			appendItem(cmdOpenDrive, "Открыть диск "+st.Mounted.Target+":")
			appendItem(cmdUnmount, "Отключить диск")
		} else if st.Status == "connected" {
			appendItem(cmdMount, "Подключить диск")
		}
		appendSep()
		appendItem(cmdQuit, "Выход")
	}

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWnd.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightBtn|tpmReturnCmd, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	if cmd != 0 {
		handleTrayCommand(cmd)
	}
}

func handleTrayCommand(cmd uintptr) {
	switch cmd {
	case cmdOpenUI:
		showMainWindow()
	case cmdOpenDrive:
		go func() { _ = trayEngine.OpenDrive() }()
	case cmdMount:
		go func() { _ = trayEngine.Mount("") }()
	case cmdUnmount:
		go func() { _ = trayEngine.Unmount() }()
	case cmdQuit:
		requestQuit()
	}
}
