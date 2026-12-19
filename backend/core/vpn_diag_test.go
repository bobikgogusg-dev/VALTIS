package core

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"valtis-next/backend/packet"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestVPN9StepDiagnosticsAndExternalVPNWarning(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	AttachProcessLister(svc, func() []RunningProcess {
		return []RunningProcess{
			{Name: "Happ.exe", PID: 1111},
			{Name: "xray.exe", PID: 2222},
		}
	})

	warn := svc.GetExternalVPNWarning()
	if !warn.Detected || len(warn.Processes) != 2 || warn.Message == "" {
		t.Fatalf("expected Happ/xray warning detected, got %+v", warn)
	}

	rep := svc.RunVPN9StepDiagnostics()
	if len(rep.Steps) != 9 {
		t.Fatalf("expected 9 diagnostic steps, got %d", len(rep.Steps))
	}
	if !rep.HappActive || rep.Steps[0].Status != "warn" {
		t.Fatalf("expected step 1 warn when Happ/xray running, got %+v", rep.Steps[0])
	}
	if rep.Steps[3].Status != "fail" {
		t.Fatalf("expected step 4 fail when core is IDLE, got %+v", rep.Steps[3])
	}

	// Idle happd.exe / Happ.exe with no active TUN and no competing xray.exe must NOT trigger false alarm
	idleWarn := evaluateExternalVPNWarning([]RunningProcess{
		{Name: "Happ.exe", PID: 1111},
		{Name: "happd.exe", PID: 1112},
		{Name: "xray.exe", PID: 9999}, // VALTIS's own sidecar PID
	}, nil, 9999)
	if idleWarn.Detected {
		t.Fatalf("expected idle Happ/happd + own xray sidecar NOT to trigger warning, got %+v", idleWarn)
	}
}

func TestLiveVPN9StepEndToEndIfPresent(t *testing.T) {
	if os.Getenv("VALTIS_RUN_LIVE_SUB_CHECK") != "1" {
		t.Skip("set VALTIS_RUN_LIVE_SUB_CHECK=1 to run live 9-step VPN end-to-end check")
	}
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "VALTIS_NEXT", "valtis_next_data.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skip("no local data file")
	}
	var d persistedData
	if err := json.Unmarshal(b, &d); err != nil || len(d.Profiles) == 0 {
		t.Skip("no local profiles")
	}

	ln1, _ := net.Listen("tcp", "127.0.0.1:0")
	socksPort := ln1.Addr().(*net.TCPAddr).Port
	_ = ln1.Close()
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	httpPort := ln2.Addr().(*net.TCPAddr).Port
	_ = ln2.Close()

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	_ = svc.AttachStorage(filepath.Join(t.TempDir(), "diag9.json"))
	svc.mu.Lock()
	svc.profiles = []Profile{d.Profiles[0]}
	svc.mu.Unlock()

	tCfg := tunnel.DefaultConfig()
	tCfg.Mode = tunnel.ModeMixed
	tCfg.SOCKS5Port = socksPort
	tCfg.HTTPPort = httpPort
	tCfg.Mixed = tunnel.MixedOptions{EnableSOCKS5: true, EnableHTTP: true, EnableTUN: false, EnableSystemProxy: false}
	if _, err := svc.UpdateTunnelConfig(tCfg); err != nil {
		t.Fatalf("UpdateTunnelConfig: %v", err)
	}
	if _, err := svc.StartProfile(d.Profiles[0].ID); err != nil {
		t.Fatalf("StartProfile: %v", err)
	}
	defer svc.Stop()

	rep := svc.RunVPN9StepDiagnostics()
	for _, stp := range rep.Steps {
		t.Logf("[%d/9] %-6s %-42s | %s", stp.Step, stp.Status, stp.Title, stp.Detail)
	}
	if rep.SocksIP == "" || rep.HTTPProxyIP == "" {
		t.Fatalf("expected live SOCKS5 & HTTP proxy exit IPs, got socks=%q http=%q", rep.SocksIP, rep.HTTPProxyIP)
	}
	if len(rep.SingBoxLogTail) == 0 {
		t.Fatal("expected captured sing-box logs via PlatformLogWriter")
	}
}

func TestAntiTSPU16KBAndHandshakeShieldBuildsValidSingBox(t *testing.T) {
	pt := packet.DefaultTuningConfig()
	if !pt.HandshakeShield || !pt.Anti16KBGuard {
		t.Fatalf("expected HandshakeShield and Anti16KBGuard enabled by default, got %+v", pt)
	}

	// Verify VLESS+TLS and VLESS+Reality with fragment + record_fragment + uTLS parse strictly inside sing-box
	cases := []struct {
		name string
		prof Profile
	}{
		{
			name: "vless-tls",
			prof: Profile{
				ID: "p1", Name: "DE-TLS", Protocol: "vless", Address: "198.51.100.10", Port: 443,
				Outbound: map[string]any{
					"type": "vless", "server": "198.51.100.10", "server_port": 443,
					"uuid": "11111111-1111-1111-1111-111111111111",
					"tls":  map[string]any{"enabled": true, "server_name": "www.microsoft.com"},
				},
			},
		},
		{
			name: "vless-reality",
			prof: Profile{
				ID: "p2", Name: "FI-Reality", Protocol: "vless", Address: "198.51.100.20", Port: 443,
				Outbound: map[string]any{
					"type": "vless", "server": "198.51.100.20", "server_port": 443,
					"uuid": "11111111-1111-1111-1111-111111111111",
					"tls": map[string]any{
						"enabled": true, "server_name": "www.microsoft.com",
						"reality": map[string]any{
							"enabled":    true,
							"public_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
							"short_id":   "1234abcd",
						},
					},
				},
			},
		},
	}

	for _, tc := range cases {
		raw, err := BuildSingBoxJSON(RuntimeConfig{
			Profile:      tc.prof,
			Mode:         "proxy",
			MixedPort:    29801,
			PacketTuning: &pt,
		})
		if err != nil {
			t.Fatalf("%s BuildSingBoxJSON failed: %v", tc.name, err)
		}
		if _, err := ParseSingBoxOptions(context.Background(), raw); err != nil {
			t.Fatalf("%s ParseSingBoxOptions rejected anti-TSPU TLS fragment/record_fragment config: %v\nJSON:\n%s", tc.name, err, string(raw))
		}
	}

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	sum := svc.SetAntiTSPUShield(true, true, "aggressive")
	if !sum.TransitionGuard || !sum.HandshakeShield || !sum.Anti16KBGuard || sum.FragmentMode != "aggressive" {
		t.Fatalf("unexpected ShieldSummary: %+v", sum)
	}
}
