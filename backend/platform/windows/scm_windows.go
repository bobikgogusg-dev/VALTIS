//go:build windows

package winplatform

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// WindowsServiceName is the canonical SCM service name verified via `sc query ValtisNext`.
const WindowsServiceName = "ValtisNext"

// ServiceConfig describes the Windows SCM service registration running under LocalSystem (SYSTEM).
type ServiceConfig struct {
	Name        string
	DisplayName string
	Description string
	ExePath     string
}

// DefaultServiceConfig returns the canonical SCM service metadata for VALTIS_NEXT.
func DefaultServiceConfig() ServiceConfig {
	exe, _ := os.Executable()
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	return ServiceConfig{
		Name:        WindowsServiceName,
		DisplayName: "VALTIS VPN TUN & Kill Switch Service",
		Description: "Manages the valtis-tun0 Wintun VPN adapter and WFP kill-switch under LocalSystem so VALTIS GUI operates without Administrator UAC prompts.",
		ExePath:     exe,
	}
}

// InstallWindowsService registers (or updates binary path of) VALTIS_NEXT with Windows SCM as LocalSystem.
func InstallWindowsService(cfg ServiceConfig) error {
	if !IsElevated() {
		return ErrElevationRequired
	}
	if cfg.Name == "" {
		cfg.Name = WindowsServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("scm connect: %w", err)
	}
	defer m.Disconnect()

	if existing, err := m.OpenService(cfg.Name); err == nil {
		defer existing.Close()
		curCfg, cerr := existing.Config()
		if cerr != nil {
			return fmt.Errorf("scm query existing service config: %w", cerr)
		}
		curCfg.BinaryPathName = fmt.Sprintf(`"%s" --service`, cfg.ExePath)
		curCfg.DisplayName = cfg.DisplayName
		curCfg.Description = cfg.Description
		curCfg.StartType = mgr.StartAutomatic
		curCfg.ServiceStartName = "LocalSystem"
		if uerr := existing.UpdateConfig(curCfg); uerr != nil {
			return fmt.Errorf("scm update existing service config: %w", uerr)
		}
		return nil
	}
	s, err := m.CreateService(cfg.Name, cfg.ExePath, mgr.Config{
		DisplayName:      cfg.DisplayName,
		Description:      cfg.Description,
		StartType:        mgr.StartAutomatic,
		ServiceStartName: "LocalSystem",
	}, "--service")
	if err != nil {
		return fmt.Errorf("scm create service: %w", err)
	}
	defer s.Close()
	return nil
}

// InstallAndStartWindowsService registers/updates ValtisNext as a LocalSystem auto-start service
// and starts it immediately, waiting until the Named Pipe IPC responds.
func InstallAndStartWindowsService(cfg ServiceConfig) error {
	if err := InstallWindowsService(cfg); err != nil {
		return err
	}
	if cfg.Name == "" {
		cfg.Name = WindowsServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("scm connect: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(cfg.Name)
	if err != nil {
		return fmt.Errorf("scm open service: %w", err)
	}
	defer s.Close()

	st, err := s.Query()
	if err == nil && st.State != svc.Stopped {
		if st.State == svc.Running {
			_, _ = s.Control(svc.Stop)
		}
		stopped := false
		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) {
			cur, qerr := s.Query()
			if qerr != nil || cur.State == svc.Stopped {
				stopped = true
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		if !stopped {
			return fmt.Errorf("scm stop service timed out waiting for %s to reach Stopped state", cfg.Name)
		}
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("scm start service: %w", err)
	}

	runner := NewServiceTUNRunner(DefaultPipePath)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if runner.IsAvailable() {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("служба %s запущена, но IPC-канал %s не ответил за 10с", cfg.Name, DefaultPipePath)
}

// StopAndUninstallWindowsService stops any active TUN/WFP session, stops the SCM service, and deletes it.
func StopAndUninstallWindowsService(name string) error {
	if !IsElevated() {
		return ErrElevationRequired
	}
	if name == "" {
		name = WindowsServiceName
	}
	// Politely stop any active TUN/WFP before SCM stop.
	_ = NewServiceTUNRunner(DefaultPipePath).StopTUN()
	_ = NewServiceFirewallBackend(DefaultPipePath).RemoveKillSwitch()

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("scm connect: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(name)
	if err != nil {
		return nil // already uninstalled
	}
	defer s.Close()

	if st, qerr := s.Query(); qerr == nil && st.State != svc.Stopped {
		_, _ = s.Control(svc.Stop)
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			cur, err2 := s.Query()
			if err2 != nil || cur.State == svc.Stopped {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	return s.Delete()
}

var (
	scmShell32           = windows.NewLazySystemDLL("shell32.dll")
	procSCMShellExecuteW = scmShell32.NewProc("ShellExecuteW")
)

// TriggerElevatedServiceInstall launches the current ValtisNext.exe with `--install-service`
// using native Win32 ShellExecuteW ("runas") for a single one-time UAC elevation prompt (zero LOLBins).
func TriggerElevatedServiceInstall() error {
	if IsElevated() {
		return InstallAndStartWindowsService(DefaultServiceConfig())
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString("--install-service")
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	const swHide = 0
	ret, _, callErr := procSCMShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(target)),
		uintptr(unsafe.Pointer(params)),
		uintptr(unsafe.Pointer(dir)),
		uintptr(swHide),
	)
	runtime.KeepAlive(verb)
	runtime.KeepAlive(target)
	runtime.KeepAlive(params)
	runtime.KeepAlive(dir)
	if ret <= 32 {
		return fmt.Errorf("запрос прав администратора отменен или не выполнен (code %d: %v)", ret, callErr)
	}
	// Wait up to 8 seconds for the elevated installer child to register & start the service.
	runner := NewServiceTUNRunner(DefaultPipePath)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if runner.IsAvailable() {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("служба ValtisNext еще не ответила после установки; проверьте UAC и повторите")
}

// UninstallWindowsService removes the VALTIS_NEXT Windows Service from SCM.
func UninstallWindowsService(name string) error {
	if !IsElevated() {
		return ErrElevationRequired
	}
	if name == "" {
		name = WindowsServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("scm connect: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Delete()
}

// IsRunningAsWindowsService reports whether the current process was started by Windows SCM.
func IsRunningAsWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

type valtisSCMHandler struct {
	server *WFPServiceServer
}

func (h *valtisSCMHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	if err := h.server.Start(); err != nil {
		log.Printf("ValtisNext service pipe start failed: %v", err)
		return false, 1
	}

	changes <- svc.Status{State: svc.Running, Accepts: accepted}
	log.Printf("ValtisNext SCM service RUNNING on %s", DefaultPipePath)

	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			if err := h.server.Close(); err != nil {
				log.Printf("ValtisNext service WFP cleanup warning: %v", err)
			}
			log.Printf("ValtisNext SCM service STOPPED (WFP filters removed)")
			return false, 0
		}
	}
	_ = h.server.Close()
	return false, 0
}

// RunWindowsService executes the LocalSystem SCM service loop hosting both the Wintun TUN engine
// and the WFP Named Pipe IPC server. On `sc stop ValtisNext` or OS shutdown, the valtis-tun0 adapter
// and all WFP filters are cleanly removed so host traffic restores immediately.
func RunWindowsService() error {
	srv := NewWFPServiceServer(DefaultPipePath, DefaultPipeSDDL, NewWFPFirewallBackend())
	srv.SetTUNHost(NewSingBoxTUNHost())
	if IsRunningAsWindowsService() {
		return svc.Run(WindowsServiceName, &valtisSCMHandler{server: srv})
	}
	// Interactive console fallback for manual debugging (cleans up TUN & WFP on Ctrl+C / SIGTERM).
	if err := srv.Start(); err != nil {
		return err
	}
	defer srv.Close()
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	return nil
}
