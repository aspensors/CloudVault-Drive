//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"

	"cloudvault/internal/appearance"
)

const (
	// WS_OVERLAPPEDWINDOW without WS_SYSMENU prevents DWM from drawing duplicate native
	// caption buttons behind our frameless transparent WebView2 titlebar while keeping
	// WS_CAPTION/WS_THICKFRAME rounded Win11 corners, shadow, resize borders & animations.
	wsOverlappedWindowNoSysMenu = 0x00C70000
	wsClipChildren              = 0x02000000
	swMinimize         = 6
	swMaximize         = 3
	swpNoSize          = 0x0001
	swpNoMove          = 0x0002
	swpNoZOrder        = 0x0004
	swpNoActivate      = 0x0010
	swpFrameChanged    = 0x0020

	wmNCCalcSize    = 0x0083
	wmSize          = 0x0005
	wmMove          = 0x0003
	wmMoving        = 0x0216
	wmActivate      = 0x0006
	wmEraseBkgnd    = 0x0014
	wmGetMinMaxInfo = 0x0024
	wmDPIChanged    = 0x02E0
	wmNCLButtonDown = 0x00A1
	wmDispatch      = 0x8005 // WM_APP + 5
	wmQuitHost      = 0x8006 // WM_APP + 6

	htCaption  = 2
	htTop      = 12
	htTopLeft  = 13
	htTopRight = 14

	idcArrow = 32512

	monitorDefaultToNearest = 2

	dwmWindowCornerPreference = 33
	dwmWcpRound               = 2

	logicalInitWidth  int32 = 1120
	logicalInitHeight int32 = 760
	logicalMinWidth   int32 = 880
	logicalMinHeight  int32 = 580
)

var (
	procLoadCursorW          = modUser32.NewProc("LoadCursorW")
	procDestroyWindow        = modUser32.NewProc("DestroyWindow")
	procGetClientRect        = modUser32.NewProc("GetClientRect")
	procUpdateWindow         = modUser32.NewProc("UpdateWindow")
	procSetFocus             = modUser32.NewProc("SetFocus")
	procIsZoomed             = modUser32.NewProc("IsZoomed")
	procSetWindowPos         = modUser32.NewProc("SetWindowPos")
	procReleaseCapture       = modUser32.NewProc("ReleaseCapture")
	procMonitorFromWindow    = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW      = modUser32.NewProc("GetMonitorInfoW")
	procDwmExtendFrameClient = modDwmapi.NewProc("DwmExtendFrameIntoClientArea")
	procGetSystemMetrics     = modUser32.NewProc("GetSystemMetrics")
	procFillRect             = modUser32.NewProc("FillRect")
	modGdi32                 = syscall.NewLazyDLL("gdi32.dll")
	procGetStockObject       = modGdi32.NewProc("GetStockObject")
)

const blackBrush = 4

type winRect struct {
	left, top, right, bottom int32
}

type ncCalcSizeParams struct {
	rgrc  [3]winRect
	lppos uintptr
}

type minMaxInfo struct {
	ptReserved     point
	ptMaxSize      point
	ptMaxPosition  point
	ptMinTrackSize point
	ptMaxTrackSize point
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

type dwmMargins struct {
	cxLeftWidth    int32
	cxRightWidth   int32
	cyTopHeight    int32
	cyBottomHeight int32
}

type desktopHost struct {
	hwnd     uintptr
	chromium *edge.Chromium
	dpi      uint32
	active   bool

	qMu       sync.Mutex
	dispatchq []func()
	navDone   bool
}

var (
	hostMu     sync.RWMutex
	activeHost *desktopHost
)

func getActiveHost() *desktopHost {
	hostMu.RLock()
	h := activeHost
	hostMu.RUnlock()
	return h
}

func setActiveHost(h *desktopHost) {
	hostMu.Lock()
	activeHost = h
	hostMu.Unlock()
}

func newDesktopHost(dataDir string, smallIcon, bigIcon uintptr, initialAppearance appearance.Resolved, hidden bool, logFn func(string)) *desktopHost {
	if logFn == nil {
		logFn = func(string) {}
	}
	className, _ := syscall.UTF16PtrFromString("CloudVaultDriveHost-" + instanceKey(dataDir))
	title, _ := syscall.UTF16PtrFromString("CloudVault Drive")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(hostWndProc),
		hInstance:     hInst,
		hIcon:         bigIcon,
		hCursor:       hCursor,
		hbrBackground: 0, // Transparent: avoid opaque GDI flash behind Mica/Acrylic.
		lpszClassName: className,
		hIconSm:       smallIcon,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// Compute centered DPI-aware initial window size.
	sw, _, _ := procGetSystemMetrics.Call(0) // SM_CXSCREEN
	sh, _, _ := procGetSystemMetrics.Call(1) // SM_CYSCREEN
	initDPI := uint32(96)
	initW := scaleForDPI(logicalInitWidth, initDPI)
	initH := scaleForDPI(logicalInitHeight, initDPI)
	x := int32(0)
	y := int32(0)
	if sw > 0 && sh > 0 {
		if initW > int32(sw)-40 {
			initW = int32(sw) - 40
		}
		if initH > int32(sh)-80 {
			initH = int32(sh) - 80
		}
		x = (int32(sw) - initW) / 2
		y = (int32(sh) - initH) / 2
	}

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindowNoSysMenu|wsClipChildren,
		uintptr(x), uintptr(y), uintptr(initW), uintptr(initH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return nil
	}

	// Re-scale cleanly to the monitor's real DPI on 2.5K/4K displays.
	realDPI := getWindowDPI(hwnd)
	if realDPI != initDPI {
		w2 := scaleForDPI(logicalInitWidth, realDPI)
		h2 := scaleForDPI(logicalInitHeight, realDPI)
		if sw > 0 && w2 > int32(sw)-40 {
			w2 = int32(sw) - 40
		}
		if sh > 0 && h2 > int32(sh)-80 {
			h2 = int32(sh) - 80
		}
		x2 := x
		y2 := y
		if sw > 0 && sh > 0 {
			x2 = (int32(sw) - w2) / 2
			y2 = (int32(sh) - h2) / 2
		}
		procSetWindowPos.Call(hwnd, 0, uintptr(x2), uintptr(y2), uintptr(w2), uintptr(h2), swpNoZOrder|swpNoActivate|swpFrameChanged)
	} else {
		procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}

	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)

	h := &desktopHost{
		hwnd:   hwnd,
		dpi:    realDPI,
		active: true,
	}
	setActiveHost(h)
	applyWindowAppearance(hwnd, initialAppearance)

	if !hidden {
		procShowWindow.Call(hwnd, swShow)
		procUpdateWindow.Call(hwnd)
		procSetFocus.Call(hwnd)
	}

	setBG := initialAppearance.EffectiveBackdrop != "solid"
	if setBG {
		_ = os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "0x00000000")
	} else {
		_ = os.Unsetenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR")
	}

	ch := edge.NewChromium()
	ch.DataPath = filepath.Join(dataDir, "webview2")
	ch.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, edge.CoreWebView2PermissionStateAllow)
	ch.MessageCallback = func(msg string) {
		h.handleIPC(msg)
	}
	ch.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		h.navDone = true
		h.SetBackgroundColor(engAppearanceOr(initialAppearance))
		h.pushWindowState()
	}

	embedded := ch.Embed(hwnd)
	if setBG {
		// Prevent WEBVIEW2_DEFAULT_BACKGROUND_COLOR from leaking into child rclone.exe processes.
		_ = os.Unsetenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR")
	}
	if !embedded {
		logFn("WebView2 Embed returned false")
		setActiveHost(nil)
		procDestroyWindow.Call(hwnd)
		return nil
	}
	h.chromium = ch

	if settings, err := ch.GetSettings(); err == nil && settings != nil {
		_ = settings.PutAreDevToolsEnabled(false)
		_ = settings.PutIsStatusBarEnabled(false)
	}

	// Mark frameless desktop host BEFORE any page script runs.
	ch.Init("window.__cvDesktop = true;")
	h.SetBackgroundColor(initialAppearance)
	showErr := ch.Show()
	ch.Resize()
	if !hidden {
		procUpdateWindow.Call(hwnd)
	}
	var cr winRect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
	logFn(fmt.Sprintf("WebView2 host ready: dpi=%d client=%dx%d backdrop=%s showErr=%v",
		realDPI, cr.right-cr.left, cr.bottom-cr.top, initialAppearance.EffectiveBackdrop, showErr))
	return h
}

func parseHexRGB(s string) (r, g, b uint8, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 && len(s) != 8 {
		return 0, 0, 0, false
	}
	rv, err := strconv.ParseUint(s[0:2], 16, 8)
	if err != nil {
		return 0, 0, 0, false
	}
	gv, err := strconv.ParseUint(s[2:4], 16, 8)
	if err != nil {
		return 0, 0, 0, false
	}
	bv, err := strconv.ParseUint(s[4:6], 16, 8)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(rv), uint8(gv), uint8(bv), true
}

func (h *desktopHost) SetBackgroundColor(res appearance.Resolved) {
	if h == nil || h.chromium == nil {
		return
	}
	ctrl := h.chromium.GetController()
	if ctrl == nil {
		return
	}
	ctrl2 := ctrl.GetICoreWebView2Controller2()
	if ctrl2 == nil {
		return
	}
	if res.EffectiveBackdrop == "solid" {
		r, g, b, ok := parseHexRGB(res.Colors.Window)
		if !ok {
			if res.Theme == "light" {
				r, g, b = 0xF3, 0xF3, 0xF3
			} else {
				r, g, b = 0x20, 0x20, 0x20
			}
		}
		_ = ctrl2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 255, R: r, G: g, B: b})
		return
	}
	// Transparent WebView2 surface so Windows DWM Mica / Mica Alt / Acrylic shows through.
	if err := ctrl2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0}); err != nil && trayEngine != nil {
		trayEngine.Log(fmt.Sprintf("PutDefaultBackgroundColor warning: %v", err))
	}
}

func (h *desktopHost) Navigate(url string) {
	if h != nil && h.chromium != nil {
		h.chromium.Navigate(url)
	}
}

func (h *desktopHost) Dispatch(fn func()) {
	if h == nil || fn == nil {
		return
	}
	h.qMu.Lock()
	h.dispatchq = append(h.dispatchq, fn)
	h.qMu.Unlock()
	if h.hwnd != 0 {
		procPostMessageW.Call(h.hwnd, wmDispatch, 0, 0)
	}
}

func (h *desktopHost) drainDispatch() {
	h.qMu.Lock()
	q := append([]func(){}, h.dispatchq...)
	h.dispatchq = nil
	h.qMu.Unlock()
	for _, fn := range q {
		fn()
	}
}

func (h *desktopHost) Terminate() {
	if h != nil && h.hwnd != 0 {
		procPostMessageW.Call(h.hwnd, wmQuitHost, 0, 0)
	}
}

func (h *desktopHost) Destroy() {
	if h == nil {
		return
	}
	hwnd := h.hwnd
	setActiveHost(nil)
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
	}
}

func (h *desktopHost) Run() {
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

func (h *desktopHost) handleIPC(msg string) {
	if h == nil || h.hwnd == 0 {
		return
	}
	switch msg {
	case "win:minimize":
		procShowWindow.Call(h.hwnd, swMinimize)
	case "win:maximize":
		if r, _, _ := procIsZoomed.Call(h.hwnd); int32(r) != 0 {
			procShowWindow.Call(h.hwnd, swRestore)
		} else {
			procShowWindow.Call(h.hwnd, swMaximize)
		}
	case "win:close":
		procPostMessageW.Call(h.hwnd, wmClose, 0, 0)
	case "win:drag":
		h.startNonClientAction(htCaption)
	case "win:resize-n":
		h.startNonClientAction(htTop)
	case "win:resize-nw":
		h.startNonClientAction(htTopLeft)
	case "win:resize-ne":
		h.startNonClientAction(htTopRight)
	}
}

func (h *desktopHost) startNonClientAction(hitTest uintptr) {
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	lParam := uintptr(uint16(pt.x)) | (uintptr(uint16(pt.y)) << 16)
	procReleaseCapture.Call()
	procPostMessageW.Call(h.hwnd, wmNCLButtonDown, hitTest, lParam)
}

func (h *desktopHost) pushWindowState() {
	if h == nil || h.chromium == nil || !h.navDone || h.hwnd == 0 {
		return
	}
	zoomed, _, _ := procIsZoomed.Call(h.hwnd)
	maxBool := "false"
	if int32(zoomed) != 0 {
		maxBool = "true"
	}
	actBool := "false"
	if h.active {
		actBool = "true"
	}
	dpi := h.dpi
	if dpi == 0 {
		dpi = getWindowDPI(h.hwnd)
	}
	// Strictly formatted booleans and integer DPI — never untrusted strings.
	js := fmt.Sprintf("window.__cvSetWindowState && window.__cvSetWindowState({maximized:%s,active:%s,dpi:%d});", maxBool, actBool, dpi)
	h.chromium.Eval(js)
}

func lParamPtr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func engAppearanceOr(fallback appearance.Resolved) appearance.Resolved {
	if trayEngine != nil {
		return trayEngine.Appearance()
	}
	return fallback
}

func hostWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	h := getActiveHost()
	switch message {
	case wmEraseBkgnd:
		// Painting black (alpha 0) on extended DWM glass reveals real Mica/Acrylic instead of white.
		var rc winRect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		brush, _, _ := procGetStockObject.Call(blackBrush)
		if brush != 0 {
			procFillRect.Call(wParam, uintptr(unsafe.Pointer(&rc)), brush)
		}
		return 1

	case wmNCCalcSize:
		if wParam != 0 {
			params := (*ncCalcSizeParams)(lParamPtr(lParam))
			if r, _, _ := procIsZoomed.Call(hwnd); int32(r) != 0 {
				// Use exact monitor work area when maximized so nothing spills past the taskbar.
				if mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest); mon != 0 {
					var mi monitorInfo
					mi.cbSize = uint32(unsafe.Sizeof(mi))
					if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); int32(ok) != 0 {
						params.rgrc[0] = mi.rcWork
						return 0
					}
				}
			}
			// Keep native Win11 left/right/bottom resize borders & shadow, remove only top caption.
			origTop := params.rgrc[0].top
			procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
			params.rgrc[0].top = origTop
			return 0
		}

	case wmGetMinMaxInfo:
		dpi := getWindowDPI(hwnd)
		mmi := (*minMaxInfo)(lParamPtr(lParam))
		mmi.ptMinTrackSize.x = scaleForDPI(logicalMinWidth, dpi)
		mmi.ptMinTrackSize.y = scaleForDPI(logicalMinHeight, dpi)
		return 0

	case wmDPIChanged:
		if h != nil {
			h.dpi = uint32(wParam & 0xFFFF)
		}
		suggested := (*winRect)(lParamPtr(lParam))
		if suggested != nil {
			w := suggested.right - suggested.left
			ht := suggested.bottom - suggested.top
			procSetWindowPos.Call(hwnd, 0, uintptr(suggested.left), uintptr(suggested.top), uintptr(w), uintptr(ht), swpNoZOrder|swpNoActivate)
		}
		if h != nil && h.chromium != nil {
			h.chromium.Resize()
			h.pushWindowState()
		}
		return 0

	case wmSize:
		if h != nil && h.chromium != nil {
			h.chromium.Resize()
			h.pushWindowState()
		}
		return 0

	case wmMove, wmMoving:
		if h != nil && h.chromium != nil {
			_ = h.chromium.NotifyParentWindowPositionChanged()
		}
		return 0

	case wmActivate:
		if h != nil {
			h.active = (wParam & 0xFFFF) != 0
			h.pushWindowState()
		}
		return 0

	case wmDispatch:
		if h != nil {
			h.drainDispatch()
		}
		return 0

	case wmQuitHost:
		procPostQuitMessage.Call(0)
		return 0

	case wmClose:
		if !appQuitting.Load() {
			procShowWindow.Call(hwnd, swHide)
			return 0
		}
		procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}
