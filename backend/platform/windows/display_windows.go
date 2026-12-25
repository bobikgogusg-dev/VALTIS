//go:build windows

package winplatform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32Display         = windows.NewLazySystemDLL("user32.dll")
	shcoreDisplay         = windows.NewLazySystemDLL("shcore.dll")
	procMonitorFromPoint  = user32Display.NewProc("MonitorFromPoint")
	procGetMonitorInfoW   = user32Display.NewProc("GetMonitorInfoW")
	procSystemParamsInfoW = user32Display.NewProc("SystemParametersInfoW")
	procGetDpiForMonitor  = shcoreDisplay.NewProc("GetDpiForMonitor")
	procGetDpiForSystem   = user32Display.NewProc("GetDpiForSystem")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winMonitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

// GetPrimaryWorkAreaDIP returns the usable desktop work area (excluding taskbar) in CSS/DIP pixels
// on the primary monitor, accounting for Windows DPI scaling (100%, 125%, 150%, 200%, etc.).
func GetPrimaryWorkAreaDIP() (int, int) {
	const (
		monitorDefaultToPrimary = 1
		spiGetWorkArea          = 0x0030
		mdtEffectiveDPI         = 0
	)

	var work winRect
	var hMon uintptr
	if procMonitorFromPoint.Find() == nil {
		// MonitorFromPoint(POINT pt, DWORD dwFlags): on 32-bit Windows (386), POINT is passed as two 32-bit stack args (x, y);
		// on 64-bit Windows (amd64/arm64), POINT is packed into a single 64-bit register.
		if unsafe.Sizeof(uintptr(0)) == 4 {
			hMon, _, _ = procMonitorFromPoint.Call(0, 0, monitorDefaultToPrimary)
		} else {
			hMon, _, _ = procMonitorFromPoint.Call(0, monitorDefaultToPrimary)
		}
	}
	gotWork := false
	if hMon != 0 && procGetMonitorInfoW.Find() == nil {
		mi := winMonitorInfo{CbSize: uint32(unsafe.Sizeof(winMonitorInfo{}))}
		r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if r != 0 && mi.RcWork.Right > mi.RcWork.Left && mi.RcWork.Bottom > mi.RcWork.Top {
			work = mi.RcWork
			gotWork = true
		}
	}
	if !gotWork && procSystemParamsInfoW.Find() == nil {
		r, _, _ := procSystemParamsInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0)
		if r != 0 && work.Right > work.Left && work.Bottom > work.Top {
			gotWork = true
		}
	}
	if !gotWork {
		return 1280, 720
	}

	dpi := uint32(96)
	if hMon != 0 && procGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		hr, _, _ := procGetDpiForMonitor.Call(hMon, mdtEffectiveDPI, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy)))
		if hr == 0 && dx >= 96 && dx <= 480 {
			dpi = dx
		}
	} else if procGetDpiForSystem.Find() == nil {
		if sysDpi, _, _ := procGetDpiForSystem.Call(); sysDpi >= 96 && sysDpi <= 480 {
			dpi = uint32(sysDpi)
		}
	}

	physW := int(work.Right - work.Left)
	physH := int(work.Bottom - work.Top)
	dipW := (physW * 96) / int(dpi)
	dipH := (physH * 96) / int(dpi)
	if dipW < 640 {
		dipW = 640
	}
	if dipH < 480 {
		dipH = 480
	}
	return dipW, dipH
}

// ComputeClampedWindowSize clamps target desktop dimensions to <= 92% of the active monitor's
// DIP work area so the window and bottom StatusBar NEVER overflow on 720p, 1366x768@125%, or 4K@200%.
func ComputeClampedWindowSize(targetW, targetH, minW, minH int) (w, h, effMinW, effMinH int) {
	workW, workH := GetPrimaryWorkAreaDIP()
	return clampWindowToWorkArea(workW, workH, targetW, targetH, minW, minH)
}

func clampWindowToWorkArea(workW, workH, targetW, targetH, minW, minH int) (w, h, effMinW, effMinH int) {
	maxW := (workW * 92) / 100
	maxH := (workH * 92) / 100
	if maxW < 640 {
		maxW = 640
	}
	if maxH < 460 {
		maxH = 460
	}
	w = targetW
	if w > maxW {
		w = maxW
	}
	h = targetH
	if h > maxH {
		h = maxH
	}
	effMinW = minW
	if effMinW > w {
		effMinW = w
	}
	effMinH = minH
	if effMinH > h {
		effMinH = h
	}
	return w, h, effMinW, effMinH
}
