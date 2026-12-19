//go:build windows

package winplatform

import (
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32NotifyDLL     = windows.NewLazySystemDLL("shell32.dll")
	procShellNotifyIconW = shell32NotifyDLL.NewProc("Shell_NotifyIconW")
	user32NotifyDLL      = windows.NewLazySystemDLL("user32.dll")
	procGetDesktopWindow = user32NotifyDLL.NewProc("GetDesktopWindow")
)

const (
	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifInfo    = 0x00000010
	nifTip     = 0x00000004
	niifInfo   = 0x00000001
	niifNoSnd  = 0x00000010
)

type guidWin struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// notifyIconDataW matches Win32 NOTIFYICONDATAW (Vista+ V4 layout).
type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         guidWin
	HBalloonIcon     uintptr
}

var (
	notifyMu  sync.Mutex
	notifySeq uint32 = 4100
)

func copyUTF16Fixed(dst []uint16, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

// ShowNativeNotification delivers a native Windows Action Center / tray balloon notification
// via standard Shell_NotifyIconW (NIF_INFO) with zero registry writes and zero external processes.
func ShowNativeNotification(title, body string) error {
	if title == "" {
		title = "VALTIS"
	}
	notifyMu.Lock()
	notifySeq++
	uid := notifySeq
	notifyMu.Unlock()

	hwnd, _, _ := procGetDesktopWindow.Call()

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = uid
	nid.UFlags = nifInfo | nifTip
	nid.DwInfoFlags = niifInfo | niifNoSnd
	copyUTF16Fixed(nid.SzTip[:], "VALTIS")
	copyUTF16Fixed(nid.SzInfoTitle[:], title)
	copyUTF16Fixed(nid.SzInfo[:], body)

	r1, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if r1 == 0 {
		// Fallback to modify if UID already registered
		r2, _, err2 := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		if r2 == 0 && err2 != nil {
			return err2
		}
		if r2 == 0 && err != nil {
			return err
		}
	}

	// Clean up ephemeral notification icon handle after Windows captures the toast into Action Center.
	go func(id uint32, w uintptr) {
		time.Sleep(5 * time.Second)
		var del notifyIconDataW
		del.CbSize = uint32(unsafe.Sizeof(del))
		del.HWnd = w
		del.UID = id
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&del)))
	}(uid, hwnd)

	return nil
}
