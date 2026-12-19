//go:build windows

package core

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32DLL        = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")
)

// openExternalOS opens a validated https://, http://, or tg:// URL via native Win32 ShellExecuteW
// without spawning shell helper child processes.
func openExternalOS(cleanURL string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(cleanURL)
	if err != nil {
		return err
	}
	const swShowNormal = 1
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(target)),
		0,
		0,
		uintptr(swShowNormal),
	)
	// Per MSDN, ShellExecuteW returns a value > 32 on success.
	if ret <= 32 {
		return fmt.Errorf("core: ShellExecuteW failed (code %d): %v", ret, callErr)
	}
	return nil
}
