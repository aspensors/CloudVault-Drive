//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modK32                       = syscall.NewLazyDLL("kernel32.dll")
	modSingleUser32              = syscall.NewLazyDLL("user32.dll")
	procCreateMutex              = modK32.NewProc("CreateMutexW")
	procCloseHandle              = modK32.NewProc("CloseHandle")
	procFindWindowW              = modSingleUser32.NewProc("FindWindowW")
	procGetWindowThreadProcessId = modSingleUser32.NewProc("GetWindowThreadProcessId")
	procAllowSetForegroundWindow = modSingleUser32.NewProc("AllowSetForegroundWindow")
	procSinglePostMessageW       = modSingleUser32.NewProc("PostMessageW")
)

const (
	errAlreadyExists = 183
	wmShowUI         = 0x8002 // WM_APP + 2
)

func instanceKey(dataDir string) string {
	norm := strings.TrimSpace(dataDir)
	if norm != "" {
		if abs, err := filepath.Abs(norm); err == nil {
			norm = abs
		}
		norm = strings.ToLower(filepath.Clean(norm))
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

func trayWindowClass(dataDir string) string {
	return "CloudVaultDriveTray-" + instanceKey(dataDir)
}

func focusExistingInstance(dataDir string) {
	className, err := syscall.UTF16PtrFromString(trayWindowClass(dataDir))
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 {
		procAllowSetForegroundWindow.Call(uintptr(pid))
	}
	procSinglePostMessageW.Call(hwnd, wmShowUI, 0, 0)
}

func acquireSingleInstance(dataDir string) (func(), bool) {
	name, _ := syscall.UTF16PtrFromString(`Local\CloudVaultDriveSingleInstance-` + instanceKey(dataDir))
	h, _, err := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return func() {}, true
	}
	if errno, ok := err.(syscall.Errno); ok && errno == errAlreadyExists {
		procCloseHandle.Call(h)
		focusExistingInstance(dataDir)
		return func() {}, false
	}
	return func() { procCloseHandle.Call(h) }, true
}
