//go:build windows

package core

import (
	"fmt"
	"image"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	qrUser32                 = windows.NewLazySystemDLL("user32.dll")
	qrGdi32                  = windows.NewLazySystemDLL("gdi32.dll")
	procGetSystemMetrics     = qrUser32.NewProc("GetSystemMetrics")
	procGetDC                = qrUser32.NewProc("GetDC")
	procReleaseDC            = qrUser32.NewProc("ReleaseDC")
	procCreateCompatibleDC   = qrGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBmp  = qrGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject         = qrGdi32.NewProc("SelectObject")
	procBitBlt               = qrGdi32.NewProc("BitBlt")
	procGetDIBits            = qrGdi32.NewProc("GetDIBits")
	procDeleteObject         = qrGdi32.NewProc("DeleteObject")
	procDeleteDC             = qrGdi32.NewProc("DeleteDC")
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// captureDesktopScreen captures the virtual desktop via native Win32 GDI BitBlt (zero CGO, zero LOLBins).
func captureDesktopScreen() (image.Image, error) {
	const (
		smXVirtualScreen  = 76
		smYVirtualScreen  = 77
		smCXVirtualScreen = 78
		smCYVirtualScreen = 79
		srccopy           = 0x00CC0020
		biRGB             = 0
		dibRGBColors      = 0
	)

	vxRaw, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vyRaw, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	// Sign-extend int32 virtual screen origin so monitors placed left/above primary (negative coords) capture accurately (12m7).
	vx := uintptr(int(int32(vxRaw)))
	vy := uintptr(int(int32(vyRaw)))
	w, h := int(int32(vw)), int(int32(vh))
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid virtual screen dimensions %dx%d", w, h)
	}

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, fmt.Errorf("GetDC failed")
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(hdcMem)

	hBmp, _, _ := procCreateCompatibleBmp.Call(hdcScreen, uintptr(w), uintptr(h))
	if hBmp == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBmp)
	defer procSelectObject.Call(hdcMem, oldObj)

	ok, _, err := procBitBlt.Call(hdcMem, 0, 0, uintptr(w), uintptr(h), hdcScreen, vx, vy, srccopy)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt failed: %v", err)
	}

	var bih bitmapInfoHeader
	bih.BiSize = uint32(unsafe.Sizeof(bih))
	bih.BiWidth = int32(w)
	bih.BiHeight = -int32(h) // top-down DIB
	bih.BiPlanes = 1
	bih.BiBitCount = 32
	bih.BiCompression = biRGB

	buf := make([]byte, w*h*4)
	lines, _, gerr := procGetDIBits.Call(
		hdcMem,
		hBmp,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bih)),
		dibRGBColors,
	)
	runtime.KeepAlive(buf)
	runtime.KeepAlive(&bih)
	if lines == 0 {
		return nil, fmt.Errorf("GetDIBits failed: %v", gerr)
	}

	// Convert BGRA -> RGBA for image.RGBA
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(buf); i += 4 {
		img.Pix[i] = buf[i+2]   // R
		img.Pix[i+1] = buf[i+1] // G
		img.Pix[i+2] = buf[i]   // B
		img.Pix[i+3] = 255      // A
	}
	return img, nil
}
