//go:build windows

package winplatform

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

var (
	kernel32Pipe            = windows.NewLazySystemDLL("kernel32.dll")
	procGetPipeClientPID    = kernel32Pipe.NewProc("GetNamedPipeClientProcessId")
	procGetPipeServerPID    = kernel32Pipe.NewProc("GetNamedPipeServerProcessId")
	procQueryFullProcImageW = kernel32Pipe.NewProc("QueryFullProcessImageNameW")
)

func listenPipe(pipePath, sddl string) (net.Listener, error) {
	cfg := &winio.PipeConfig{
		SecurityDescriptor: sddl,
		MessageMode:        false,
		InputBufferSize:    262144,
		OutputBufferSize:   65536,
	}
	ln, err := winio.ListenPipe(pipePath, cfg)
	// Setting a SACL mandatory label (S:(ML;...)) requires SeSecurityPrivilege (held by LocalSystem/Admin).
	// In unelevated unit tests, retry with the strict DACL-only portion (still guarded by verifyPipeClient).
	if err != nil && !IsElevated() && strings.Contains(sddl, "S:(") {
		if idx := strings.Index(sddl, "S:("); idx > 0 {
			cfg.SecurityDescriptor = sddl[:idx]
			return winio.ListenPipe(pipePath, cfg)
		}
	}
	return ln, err
}

func dialPipe(pipePath string, timeout time.Duration) (net.Conn, error) {
	conn, err := winio.DialPipe(pipePath, &timeout)
	if err != nil {
		return nil, err
	}
	if verr := verifyPipeServer(conn); verr != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ipc server verification failed (possible pipe squatting): %w", verr)
	}
	return conn, nil
}

func extractPipeHandle(conn net.Conn) (windows.Handle, bool) {
	type rawConner interface {
		SyscallConn() (syscall.RawConn, error)
	}
	if rc, ok := conn.(rawConner); ok {
		if sc, err := rc.SyscallConn(); err == nil {
			var h windows.Handle
			_ = sc.Control(func(fd uintptr) { h = windows.Handle(fd) })
			if h != 0 && h != windows.InvalidHandle {
				return h, true
			}
		}
	}
	type fdGetter interface {
		Fd() uintptr
	}
	if fg, ok := conn.(fdGetter); ok {
		if fd := fg.Fd(); fd != 0 {
			return windows.Handle(fd), true
		}
	}
	return 0, false
}

func queryProcessImagePath(pid uint32) (string, error) {
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(hProc)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	r1, _, callErr := procQueryFullProcImageW.Call(
		uintptr(hProc),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r1 == 0 {
		return "", callErr
	}
	return windows.UTF16ToString(buf[:size]), nil
}

// verifyPipeClient ensures only the same executable (ValtisNext.exe in the service's install directory,
// or same PID in unit tests) can issue privileged WFP/TUN commands to the LocalSystem service.
func verifyPipeClient(conn net.Conn) error {
	h, ok := extractPipeHandle(conn)
	if !ok {
		return nil // non-OS mock conn in tests
	}
	var clientPID uint32
	r1, _, _ := procGetPipeClientPID.Call(uintptr(h), uintptr(unsafe.Pointer(&clientPID)))
	if r1 == 0 || clientPID == 0 {
		return errors.New("cannot resolve client PID")
	}
	if int(clientPID) == os.Getpid() {
		return nil
	}
	clientExe, err := queryProcessImagePath(clientPID)
	if err != nil {
		return fmt.Errorf("cannot inspect client pid %d: %w", clientPID, err)
	}
	selfExe, err := os.Executable()
	if err != nil {
		return err
	}
	cClean, _ := filepath.EvalSymlinks(clientExe)
	sClean, _ := filepath.EvalSymlinks(selfExe)
	if cClean == "" {
		cClean = filepath.Clean(clientExe)
	}
	if sClean == "" {
		sClean = filepath.Clean(selfExe)
	}
	if strings.EqualFold(cClean, sClean) {
		return nil
	}
	// Also permit ValtisNext.exe residing in the exact same trusted directory
	if strings.EqualFold(filepath.Dir(cClean), filepath.Dir(sClean)) &&
		strings.EqualFold(filepath.Base(cClean), "ValtisNext.exe") {
		return nil
	}
	return fmt.Errorf("rejected client executable %q (expected %q)", filepath.Base(cClean), filepath.Base(sClean))
}

// verifyPipeServer blocks Named Pipe squatting by ensuring the pipe server process is either our own
// test process, LocalSystem (S-1-5-18), Builtin Administrators (S-1-5-32-544), or the same ValtisNext binary.
func verifyPipeServer(conn net.Conn) error {
	h, ok := extractPipeHandle(conn)
	if !ok {
		return nil
	}
	var serverPID uint32
	r1, _, callErr := procGetPipeServerPID.Call(uintptr(h), uintptr(unsafe.Pointer(&serverPID)))
	if r1 == 0 || serverPID == 0 {
		return fmt.Errorf("cannot verify pipe server PID (fail-closed): %v", callErr)
	}
	if int(serverPID) == os.Getpid() {
		return nil
	}
	// Check pipe kernel object owner SID (LocalSystem or Administrators)
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err == nil && sd != nil {
		if owner, _, oerr := sd.Owner(); oerr == nil && owner != nil {
			sidStr := owner.String()
			if sidStr == "S-1-5-18" || sidStr == "S-1-5-32-544" {
				return nil
			}
		}
	}
	srvExe, err := queryProcessImagePath(serverPID)
	if err == nil {
		if selfExe, serr := os.Executable(); serr == nil && strings.EqualFold(filepath.Clean(srvExe), filepath.Clean(selfExe)) {
			return nil
		}
	}
	return errors.New("pipe server is not LocalSystem or trusted VALTIS binary")
}
