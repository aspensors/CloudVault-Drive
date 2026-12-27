//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	modK32          = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex = modK32.NewProc("CreateMutexW")
	procCloseHandle = modK32.NewProc("CloseHandle")
)

const errAlreadyExists = 183

func acquireSingleInstance(_ string) (func(), bool) {
	name, _ := syscall.UTF16PtrFromString(`Local\CloudVaultDriveSingleInstance`)
	h, _, err := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return func() {}, true
	}
	if err.(syscall.Errno) == errAlreadyExists {
		procCloseHandle.Call(h)
		return func() {}, false
	}
	return func() { procCloseHandle.Call(h) }, true
}
