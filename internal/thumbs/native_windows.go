//go:build windows

package thumbs

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	modOle32   = syscall.NewLazyDLL("ole32.dll")
	modShell32 = syscall.NewLazyDLL("shell32.dll")
	modGdi32   = syscall.NewLazyDLL("gdi32.dll")

	procCoInitializeEx           = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize           = modOle32.NewProc("CoUninitialize")
	procSHCreateItemFromParsing  = modShell32.NewProc("SHCreateItemFromParsingName")
	procDeleteObject             = modGdi32.NewProc("DeleteObject")
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// IID_IShellItemImageFactory: {bcc18b79-ba16-442f-80c4-8a59c30c463b}
var iidIShellItemImageFactory = guid{
	Data1: 0xbcc18b79,
	Data2: 0xba16,
	Data3: 0x442f,
	Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b},
}

type comInterface struct {
	vtbl *[4]uintptr // QueryInterface(0), AddRef(1), Release(2), GetImage(3)
}

// warmNativeThumbnail calls Windows Shell IShellItemImageFactory::GetImage directly
// via COM vtable (no PowerShell, no C# Add-Type compilation).
func warmNativeThumbnail(fullPath string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const coinitApartmentThreaded = 0x2
	hrInit, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hrInit == 0 || hrInit == 1 { // S_OK or S_FALSE
		defer procCoUninitialize.Call()
	}

	pathPtr, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return
	}
	var iface *comInterface
	hr, _, _ := procSHCreateItemFromParsing.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		uintptr(unsafe.Pointer(&iidIShellItemImageFactory)),
		uintptr(unsafe.Pointer(&iface)),
	)
	if hr != 0 || iface == nil {
		return
	}
	obj := uintptr(unsafe.Pointer(iface))
	defer syscall.SyscallN(iface.vtbl[2], obj) // Release()

	// Check cache first (SIIGBF_INCACHEONLY | SIIGBF_THUMBNAILONLY = 0x18), then generate.
	getImg := func(size int32, flags uintptr) bool {
		// On 64-bit Windows, SIZE{cx, cy} (8 bytes) is passed packed in one uintptr register.
		packedSize := uintptr(uint32(size)) | (uintptr(uint32(size)) << 32)
		var hbm uintptr
		r, _, _ := syscall.SyscallN(iface.vtbl[3], obj, packedSize, flags, uintptr(unsafe.Pointer(&hbm)))
		if r == 0 && hbm != 0 {
			procDeleteObject.Call(hbm)
			return true
		}
		return false
	}

	if getImg(256, 0x18) && getImg(96, 0x18) {
		return
	}
	getImg(256, 0)
	getImg(96, 0)
	getImg(32, 0)
}
