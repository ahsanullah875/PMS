//go:build windows

package ui

import (
	"syscall"
	"unsafe"
)

var procSystemParametersInfoW = syscall.NewLazyDLL("user32.dll").NewProc("SystemParametersInfoW")

// screenWorkArea returns the primary monitor's usable desktop area in physical
// pixels (excluding the taskbar). Fyne sizes windows in device-independent
// units, so callers must divide by the app's scale factor.
func screenWorkArea() (int, int) {
	var r struct {
		Left, Top, Right, Bottom int32
	}
	const spiGetWorkArea = 0x0030
	ret, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	if ret == 0 {
		return 0, 0
	}
	return int(r.Right - r.Left), int(r.Bottom - r.Top)
}
