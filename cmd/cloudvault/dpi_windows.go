//go:build windows

package main

import "syscall"

const (
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)
	processPerMonitorDPIAware            = 2
)

var (
	modDPIUser32                     = syscall.NewLazyDLL("user32.dll")
	modDPIShcore                     = syscall.NewLazyDLL("shcore.dll")
	procSetProcessDpiAwarenessCtx    = modDPIUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDpiAwareness       = modDPIShcore.NewProc("SetProcessDpiAwareness")
	procSetProcessDPIAware           = modDPIUser32.NewProc("SetProcessDPIAware")
	procGetDpiForWindow              = modDPIUser32.NewProc("GetDpiForWindow")
	procGetSystemMetricsForDpi       = modDPIUser32.NewProc("GetSystemMetricsForDpi")
)

func initDPIAwareness() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		if r, _, _ := procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2); r != 0 {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		if hr, _, _ := procSetProcessDpiAwareness.Call(processPerMonitorDPIAware); hr == 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
}

func getWindowDPI(hwnd uintptr) uint32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi > 0 {
			return uint32(dpi)
		}
	}
	return 96
}

func scaleForDPI(px int32, dpi uint32) int32 {
	if dpi == 0 {
		dpi = 96
	}
	return int32((int64(px)*int64(dpi) + 48) / 96)
}
