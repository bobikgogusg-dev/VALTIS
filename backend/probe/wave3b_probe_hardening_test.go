package probe

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestWorkingHighLatencyIsYellowNotRed(t *testing.T) {
	h, reason := Score(true, 500, 100.0, 0)
	if h != HealthYellow {
		t.Fatalf("18m1: working 500ms location MUST be HealthYellow (never HealthRed/AutoDisabled), got %s (%s)", h, reason)
	}
	h2, _ := Score(true, 850, 85.0, 1)
	if h2 != HealthYellow {
		t.Fatalf("18m1: working 850ms location MUST be HealthYellow, got %s", h2)
	}
	h3, _ := Score(false, 20, 100.0, 0)
	if h3 != HealthRed {
		t.Fatalf("protocol failure MUST remain HealthRed, got %s", h3)
	}
}

func TestValidateProbeURLBlocksTrailingDotLocalhostAndProviderOverride(t *testing.T) {
	if _, err := ValidateProbeURL("https://localhost./generate_204", true, false); err == nil {
		t.Fatalf("18m2: ValidateProbeURL allowed trailing-dot localhost. SSRF")
	}
	if _, err := ValidateProbeURL("https://meta.internal./latest", true, false); err == nil {
		t.Fatalf("18m2: ValidateProbeURL allowed trailing-dot .internal. SSRF")
	}
	base := DefaultSettings()
	overridden := base.ApplyProviderOverride("http://169.254.169.254/latest/meta-data", true)
	if overridden.ProviderEndpoint != "" {
		t.Fatalf("18m2: ApplyProviderOverride accepted SSRF metadata IP %q", overridden.ProviderEndpoint)
	}
}

func TestQUICProbeDoesNotFalsePassOnBareTCPServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	if ms, err := probeQUICOrUDP(context.Background(), "127.0.0.1", port, 300*time.Millisecond); err == nil {
		t.Fatalf("18m3: probeQUICOrUDP false-passed on bare TCP port (no UDP/QUIC listener!), ms=%d", ms)
	}
}
