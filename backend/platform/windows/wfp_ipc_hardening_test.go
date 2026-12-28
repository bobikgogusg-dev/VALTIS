package winplatform

import (
	"testing"

	"valtis-next/backend/core"
	"valtis-next/backend/state"
)

type hardeningSpyFW struct {
	installCalls int
	removeCalls  int
	failInstall  error
}

func (s *hardeningSpyFW) InstallKillSwitch(serverIP, tunIface string) error {
	s.installCalls++
	return s.failInstall
}

func (s *hardeningSpyFW) RemoveKillSwitch() error {
	s.removeCalls++
	return nil
}

func TestPlatformManagerResumePreservesProfileIDNotRawURI(t *testing.T) {
	eng := core.NewSingBoxEngine(state.NewStateService())
	svc := core.NewCoreService(eng)
	fw := &hardeningSpyFW{}
	pm := NewPlatformManager(svc, fw)

	cfg := core.RuntimeConfig{
		Profile: core.Profile{
			ID:     "sub-prof-123",
			SubID:  "sub-locked",
			RawURI: "vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443#Locked",
		},
		KillSwitch: false,
	}
	if err := pm.onCoreStateChange(state.StateConnected, cfg); err != nil {
		t.Fatal(err)
	}
	pm.mu.Lock()
	savedTarget := pm.lastURI
	pm.mu.Unlock()
	if savedTarget != "sub-prof-123" {
		t.Fatalf("expected PlatformManager to remember Profile.ID (preserving SubID & owner locks), got %q", savedTarget)
	}
}

func TestKillSwitchDisableWhenInactiveAndWakeRetry(t *testing.T) {
	fw := &hardeningSpyFW{}
	ks := NewKillSwitchManager(fw)

	// Crash recovery: Disable() must still call backend.RemoveKillSwitch() even if local active==false
	if err := ks.Disable(); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	if fw.removeCalls != 1 {
		t.Fatalf("expected Disable() to invoke backend.RemoveKillSwitch() for crash recovery, got %d calls", fw.removeCalls)
	}

	// Double wake event: if first ResumeFromWake fails, suspended must remain true so second wake retries
	if err := ks.Enable("203.0.113.10", "valtis-tun0"); err != nil {
		t.Fatal(err)
	}
	ks.SuspendForSleep()
	fw.failInstall = ErrElevationRequired
	if err := ks.ResumeFromWake(); err == nil {
		t.Fatalf("expected ResumeFromWake failure")
	}
	if !ks.IsSuspended() {
		t.Fatalf("expected suspended=true preserved after failed first wake event so second wake retries")
	}
	fw.failInstall = nil
	if err := ks.ResumeFromWake(); err != nil {
		t.Fatalf("expected second ResumeFromWake to succeed, got %v", err)
	}
	if fw.installCalls != 3 {
		t.Fatalf("expected 3 install calls (initial + failed wake + retry wake), got %d", fw.installCalls)
	}
}

func TestTUNHostSandboxRejectsLANNoAuthAndFilePaths(t *testing.T) {
	host := NewSingBoxTUNHost()
	cases := []struct {
		name string
		cfg  string
	}{
		{
			name: "non-loopback LAN IP without auth",
			cfg:  `{"inbounds":[{"type":"http","tag":"http-in","listen":"192.168.1.10","listen_port":20809}],"outbounds":[{"type":"direct","tag":"direct"}]}`,
		},
		{
			name: "outbound tls certificate_path file read",
			cfg:  `{"inbounds":[{"type":"http","tag":"http-in","listen":"127.0.0.1","listen_port":20809}],"outbounds":[{"type":"vless","tag":"proxy","server":"1.2.3.4","server_port":443,"uuid":"11111111-1111-1111-1111-111111111111","tls":{"enabled":true,"certificate_path":"C:\\Windows\\System32\\drivers\\etc\\hosts"}}]}`,
		},
		{
			name: "route rule_set outside trusted dir",
			cfg:  `{"inbounds":[{"type":"http","tag":"http-in","listen":"127.0.0.1","listen_port":20809}],"outbounds":[{"type":"direct","tag":"direct"}],"route":{"rule_set":[{"type":"local","tag":"evil","format":"source","path":"C:\\Windows\\win.ini"}]}}`,
		},
	}
	for _, tc := range cases {
		if _, err := host.StartTUN([]byte(tc.cfg)); err == nil {
			_ = host.StopTUN()
			t.Fatalf("case %q: expected StartTUN sandbox rejection, got nil", tc.name)
		}
	}
}
