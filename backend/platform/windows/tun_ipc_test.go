package winplatform

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"valtis-next/backend/core"
	"valtis-next/backend/routing"
)

type fakeTUNHost struct {
	mu       sync.Mutex
	active   bool
	iface    string
	lastJSON string
	starts   int
	stops    int
}

func (f *fakeTUNHost) StartTUN(rawJSON []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = true
	f.iface = "valtis-tun0"
	f.lastJSON = string(rawJSON)
	f.starts++
	return f.iface, nil
}

func (f *fakeTUNHost) StopTUN() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = false
	f.iface = ""
	f.stops++
	return nil
}

func (f *fakeTUNHost) TUNStatus() (bool, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active, f.iface
}

func (f *fakeTUNHost) TUNMetrics() core.TrafficSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return core.TrafficSnapshot{
		TotalUpBytes:   4096,
		TotalDownBytes: 8192,
		ActiveCount:    1,
		Connections: []core.ActiveConnection{
			{ID: "conn-1", Network: "TCP", Host: "example.com", DestPort: 443, Outbound: "proxy", UploadBytes: 4096, DownloadBytes: 8192},
		},
	}
}

func (f *fakeTUNHost) CloseTUNConnection(_ string) bool {
	return true
}

func TestServiceTUNIPCStartStopAndCloseCleanup(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe TUN IPC runs only on Windows")
	}
	pipePath := fmt.Sprintf(`\\.\pipe\valtis-next-tun-test-%d`, time.Now().UnixNano())
	host := &fakeTUNHost{}
	srv := NewWFPServiceServer(pipePath, DefaultPipeSDDL, NewFirewallBackend(true))
	srv.SetTUNHost(host)
	if err := srv.Start(); err != nil {
		t.Fatalf("service start: %v", err)
	}
	defer srv.Close()

	runner := NewServiceTUNRunner(pipePath)
	if !runner.IsAvailable() {
		t.Fatalf("expected ServiceTUNRunner.IsAvailable() == true")
	}

	// Build a real validated sing-box 1.14 TUN JSON config with sniff + hijack-dns rules
	raw, err := core.BuildSingBoxJSON(core.RuntimeConfig{
		Profile: core.Profile{
			ID:       "tun-ipc-1",
			Name:     "TUN IPC Test",
			Protocol: "vless",
			Address:  "1.2.3.4",
			Port:     443,
			Outbound: map[string]any{
				"type":        "vless",
				"tag":         "proxy",
				"server":      "1.2.3.4",
				"server_port": 443,
				"uuid":        "11111111-1111-1111-1111-111111111111",
			},
		},
		Mode:    "tun",
		RuleSet: routing.DefaultRuleSet(),
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON(tun) failed: %v", err)
	}
	if _, err := core.ParseSingBoxOptions(t.Context(), raw); err != nil {
		t.Fatalf("sing-box 1.14 rejected TUN JSON: %v", err)
	}

	iface, err := runner.StartTUN(raw)
	if err != nil {
		t.Fatalf("StartTUN over IPC failed: %v", err)
	}
	if iface != "valtis-tun0" {
		t.Fatalf("expected valtis-tun0, got %q", iface)
	}

	act, ifc, err := runner.TUNStatus()
	if err != nil || !act || ifc != "valtis-tun0" {
		t.Fatalf("unexpected TUNStatus after start: active=%v iface=%q err=%v", act, ifc, err)
	}

	if err := runner.StopTUN(); err != nil {
		t.Fatalf("StopTUN over IPC failed: %v", err)
	}
	act, ifc, err = runner.TUNStatus()
	if err != nil || act || ifc != "" {
		t.Fatalf("expected TUN stopped, got active=%v iface=%q err=%v", act, ifc, err)
	}

	// Verify server Close() stops any lingering TUN automatically on `sc stop ValtisNext`
	if _, err := runner.StartTUN(raw); err != nil {
		t.Fatalf("second StartTUN failed: %v", err)
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close failed: %v", err)
	}
	if host.active || host.stops < 2 {
		t.Fatalf("expected Close() to tear down active TUN (active=%v stops=%d)", host.active, host.stops)
	}
}
