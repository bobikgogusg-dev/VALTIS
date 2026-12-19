//go:build windows

package winplatform

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"

	"valtis-next/backend/core"
	"valtis-next/backend/state"
)

func TestNamedPipeIPCEndToEndAndStopCleanup(t *testing.T) {
	pipeName := fmt.Sprintf(`\\.\pipe\valtis-next-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	spy := &spyFirewallBackend{}
	srv := NewWFPServiceServer(pipeName, "", spy)
	if err := srv.Start(); err != nil {
		t.Fatalf("WFPServiceServer.Start failed: %v", err)
	}

	client := NewServiceFirewallBackend(pipeName)

	// 1. Query status while idle
	st := client.QueryStatus()
	if !st.Running || st.Active || st.ServiceName != WindowsServiceName {
		t.Fatalf("unexpected initial service status: %+v", st)
	}

	// 2. Enable kill switch via Named Pipe (elevation-free GUI -> service)
	if err := client.InstallKillSwitch("198.51.100.77", "valtis-tun0"); err != nil {
		t.Fatalf("IPC InstallKillSwitch failed: %v", err)
	}
	st = client.QueryStatus()
	if !st.Running || !st.Active {
		t.Fatalf("expected active kill switch after IPC enable: %+v", st)
	}

	// 3. Disable kill switch via Named Pipe
	if err := client.RemoveKillSwitch(); err != nil {
		t.Fatalf("IPC RemoveKillSwitch failed: %v", err)
	}
	st = client.QueryStatus()
	if !st.Running || st.Active {
		t.Fatalf("expected inactive kill switch after IPC disable: %+v", st)
	}

	// 4. Re-enable, then stop service (simulating `sc stop ValtisNext`) and verify filters are removed!
	if err := client.InstallKillSwitch("198.51.100.78", "valtis-tun0"); err != nil {
		t.Fatalf("second IPC InstallKillSwitch failed: %v", err)
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("WFPServiceServer.Close failed: %v", err)
	}
	// Close again is idempotent
	if err := srv.Close(); err != nil {
		t.Fatalf("idempotent Close failed: %v", err)
	}

	// Expect two adds and two deletes (second delete triggered automatically on service stop!)
	if len(spy.ops) != 4 || spy.ops[3] != "delete" {
		t.Fatalf("expected automatic filter delete on service stop, ops=%v", spy.ops)
	}

	// 5. Stopped service returns explicit ErrServiceUnavailable (no elevation demand)
	if err := client.InstallKillSwitch("198.51.100.79", "valtis-tun0"); !errors.Is(err, ErrServiceUnavailable) {
		t.Fatalf("expected ErrServiceUnavailable when service is stopped, got %v", err)
	}
	if err := client.RemoveKillSwitch(); err != nil {
		t.Fatalf("RemoveKillSwitch on stopped service should return nil (dynamic filters already gone), got %v", err)
	}
	st = client.QueryStatus()
	if st.Running {
		t.Fatalf("expected Running=false when service is stopped, got %+v", st)
	}
}

func TestIPCServerErrorPathsAndSCMHandler(t *testing.T) {
	pipeName := fmt.Sprintf(`\\.\pipe\valtis-next-scm-%d-%d`, os.Getpid(), time.Now().UnixNano())
	spy := &spyFirewallBackend{installErr: errors.New("mock wfp error")}
	srv := NewWFPServiceServer(pipeName, "", spy)

	// Drive valtisSCMHandler through StartPending -> Running -> Interrogate -> Stop -> StopPending
	handler := &valtisSCMHandler{server: srv}
	reqs := make(chan svc.ChangeRequest, 4)
	changes := make(chan svc.Status, 8)
	done := make(chan uint32, 1)

	go func() {
		_, code := handler.Execute(nil, reqs, changes)
		done <- code
	}()

	// Wait for StartPending then Running
	s1 := <-changes
	if s1.State != svc.StartPending {
		t.Fatalf("expected StartPending, got %v", s1.State)
	}
	s2 := <-changes
	if s2.State != svc.Running {
		t.Fatalf("expected Running, got %v", s2.State)
	}

	client := NewServiceFirewallBackend(pipeName)
	// Backend error propagates cleanly
	if err := client.InstallKillSwitch("198.51.100.5", "valtis-tun0"); err == nil {
		t.Fatal("expected error when backend fails install")
	}
	// Empty server_ip rejected
	resp, err := client.roundTrip(IPCRequest{Cmd: "enable"})
	if err != nil || resp.OK {
		t.Fatalf("expected enable without server_ip to fail, resp=%+v err=%v", resp, err)
	}
	// Unknown command rejected
	resp, err = client.roundTrip(IPCRequest{Cmd: "bogus"})
	if err != nil || resp.OK {
		t.Fatalf("expected bogus cmd to fail, resp=%+v err=%v", resp, err)
	}

	// Interrogate + Stop (simulating `sc stop ValtisNext`)
	reqs <- svc.ChangeRequest{Cmd: svc.Interrogate, CurrentStatus: s2}
	s3 := <-changes
	if s3.State != svc.Running {
		t.Fatalf("expected Running on Interrogate, got %v", s3.State)
	}

	reqs <- svc.ChangeRequest{Cmd: svc.Stop}
	s4 := <-changes
	if s4.State != svc.StopPending {
		t.Fatalf("expected StopPending on Stop, got %v", s4.State)
	}
	if code := <-done; code != 0 {
		t.Fatalf("expected clean exit code 0 from SCM handler, got %d", code)
	}
}

func TestGUIServiceStatusProviderFailClosedWithoutAdmin(t *testing.T) {
	coreSvc := core.NewCoreService(core.NewSingBoxEngine(state.NewStateService()))
	cfg := coreSvc.GetSettings()
	cfg.Mode = "proxy"
	cfg.MixedPort = 29309
	cfg.KillSwitch = true
	coreSvc.UpdateSettings(cfg)

	deadPipe := fmt.Sprintf(`\\.\pipe\valtis-next-missing-%d`, os.Getpid())
	svcFW := NewServiceFirewallBackend(deadPipe)
	_ = NewPlatformManager(coreSvc, svcFW)

	// Advanced page status check works cleanly without elevation and reports service stopped
	ksStatus := coreSvc.GetKillSwitchServiceStatus()
	if ksStatus.Running || ksStatus.ServiceName != WindowsServiceName || ksStatus.Message == "" {
		t.Fatalf("unexpected missing-service status: %+v", ksStatus)
	}

	// Connect attempt stays fail-closed (IDLE) and surfaces actionable Russian message
	if _, err := coreSvc.StartProfile(testGhostURI(t)); err == nil {
		t.Fatal("expected fail-closed error when ValtisNext service is not running")
	}
	st, err := coreSvc.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if st.State != state.StateIdle || st.LastError == "" {
		t.Fatalf("expected IDLE + explicit service error, got %+v", st)
	}
}
