//go:build windows

package winplatform

import (
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmPowerBroadcast      = 0x0218
	wmClose               = 0x0010
	wmDestroy             = 0x0002
	wmQuit                = 0x0012
	pbtApmSuspend            = 0x0004
	pbtApmResumeSuspend      = 0x0007
	pbtApmResumeAutomatic    = 0x0012
	hwndMessage              = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
	deviceNotifyWindowHandle = 0x00000000
)

var (
	user32                            = windows.NewLazySystemDLL("user32.dll")
	kernel32                          = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procRegisterSuspendResumeNotify   = user32.NewProc("RegisterSuspendResumeNotification")
	procUnregisterSuspendResumeNotify = user32.NewProc("UnregisterSuspendResumeNotification")
	procGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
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

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

// PowerEvent represents a Windows OS sleep or wake notification.
type PowerEvent string

const (
	PowerSuspend PowerEvent = "SUSPEND"
	PowerResume  PowerEvent = "RESUME"
)

// PowerWatcher listens for WM_POWERBROADCAST via a native message-only window bound to one OS thread.
type PowerWatcher struct {
	mu      sync.Mutex
	hwnd    uintptr
	running bool
	done    chan struct{}
	onEvent func(PowerEvent)
}

var (
	activeWatcherMu sync.RWMutex
	activeWatcher   *PowerWatcher
)

// NewPowerWatcher constructs a Windows power event watcher.
func NewPowerWatcher(onEvent func(PowerEvent)) *PowerWatcher {
	return &PowerWatcher{onEvent: onEvent}
}

// DispatchPowerEvent routes a raw WM_POWERBROADCAST wParam cleanly to registered callbacks.
func (p *PowerWatcher) DispatchPowerEvent(wParam uintptr) {
	p.mu.Lock()
	cb := p.onEvent
	p.mu.Unlock()
	if cb == nil {
		return
	}
	switch wParam {
	case pbtApmSuspend:
		cb(PowerSuspend)
	case pbtApmResumeAutomatic, pbtApmResumeSuspend:
		cb(PowerResume)
	}
}

func powerWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmPowerBroadcast:
		activeWatcherMu.RLock()
		w := activeWatcher
		activeWatcherMu.RUnlock()
		if w != nil {
			// Dispatch off the Win32 message thread so WM_POWERBROADCAST returns immediately.
			go w.DispatchPowerEvent(wParam)
		}
		return 1
	case wmClose:
		// Destroy the window strictly on its owning Win32 OS thread.
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// Start launches the event-driven Win32 message loop pinned to a dedicated OS thread via runtime.LockOSThread.
func (p *PowerWatcher) Start() error {
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return nil
	}
	p.running = true
	done := make(chan struct{})
	p.done = done
	p.mu.Unlock()

	activeWatcherMu.Lock()
	activeWatcher = p
	activeWatcherMu.Unlock()

	ready := make(chan error, 1)
	go func() {
		// Win32 HWND message queues are strictly thread-affine.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		className, _ := windows.UTF16PtrFromString("ValtisNextPowerWatcher")
		hInst, _, _ := procGetModuleHandleW.Call(0)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   windows.NewCallback(powerWndProc),
			hInstance:     hInst,
			lpszClassName: className,
		}
		_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		hwnd, _, err := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(className)),
			0, 0, 0, 0, 0,
			hwndMessage,
			0,
			hInst,
			0,
		)
		runtime.KeepAlive(className)
		runtime.KeepAlive(&wc)
		if hwnd == 0 {
			p.mu.Lock()
			p.running = false
			p.mu.Unlock()
			ready <- err
			return
		}
		p.mu.Lock()
		p.hwnd = hwnd
		p.mu.Unlock()
		// HWND_MESSAGE windows do not receive broadcast WM_POWERBROADCAST on Windows 10/11
		// unless explicitly registered via RegisterSuspendResumeNotification!
		var notifyHandle uintptr
		if procRegisterSuspendResumeNotify.Find() == nil {
			notifyHandle, _, _ = procRegisterSuspendResumeNotify.Call(hwnd, deviceNotifyWindowHandle)
		}
		ready <- nil

		var m winMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 || m.message == wmQuit {
				break
			}
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		if notifyHandle != 0 && procUnregisterSuspendResumeNotify.Find() == nil {
			_, _, _ = procUnregisterSuspendResumeNotify.Call(notifyHandle)
		}
		p.mu.Lock()
		if p.hwnd == hwnd {
			p.hwnd = 0
		}
		p.running = false
		p.mu.Unlock()
	}()
	return <-ready
}

// Stop posts WM_CLOSE to the owning OS thread so DestroyWindow runs safely on the window's thread.
func (p *PowerWatcher) Stop() {
	p.mu.Lock()
	hwnd := p.hwnd
	done := p.done
	p.hwnd = 0
	p.running = false
	p.mu.Unlock()

	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}
