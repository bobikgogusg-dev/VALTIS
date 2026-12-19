//go:build windows && integration

package winplatform

import (
	"net"
	"testing"
	"time"
)

// TestWFPIntegration exercises real FwpmEngineOpen0 + FwpmSubLayerAdd0 + FwpmFilterAdd0 + FwpmFilterDeleteById0
// and verifies real TCP blocking of external IPs (1.1.1.1:443), loopback preservation (127.0.0.1),
// and full connectivity restoration after filter removal.
//
// Run from an elevated Administrator PowerShell:
//   go test -tags "windows integration" ./backend/platform/windows/ -run TestWFPIntegration -v
func TestWFPIntegration(t *testing.T) {
	if !IsElevated() {
		t.Skip("requires Administrator / SYSTEM privileges for live WFP session")
	}

	// Start a local loopback TCP listener so we prove 127.0.0.1 is never blocked by the kill switch.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to open loopback listener: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	// Pre-check: ensure external connectivity to 1.1.1.1:443 is available before activating kill switch.
	preConn, err := net.DialTimeout("tcp", "1.1.1.1:443", 3*time.Second)
	if err != nil {
		t.Skipf("pre-check to 1.1.1.1:443 failed (offline environment): %v", err)
	}
	_ = preConn.Close()

	// Install real WFP kill switch permitting ONLY TEST-NET-2 (198.51.100.1), NOT 1.1.1.1.
	wfp := NewWFPFirewallBackend()
	if err := wfp.InstallKillSwitch("198.51.100.1", "valtis-tun0"); err != nil {
		t.Fatalf("live WFP InstallKillSwitch failed: %v", err)
	}
	removed := false
	defer func() {
		if !removed {
			if err := wfp.RemoveKillSwitch(); err != nil {
				t.Errorf("live WFP RemoveKillSwitch cleanup failed: %v", err)
			}
		}
	}()

	if n := wfp.ActiveFilterCount(); n < 12 {
		t.Fatalf("expected >= 12 live WFP filters installed (loopback, local DNS, server, block v4/v6), got %d", n)
	}

	// 1. Loopback 127.0.0.1 MUST remain reachable while kill switch is active.
	loConn, err := net.DialTimeout("tcp", ln.Addr().String(), 1*time.Second)
	if err != nil {
		t.Fatalf("loopback 127.0.0.1 was unexpectedly blocked by WFP kill switch: %v", err)
	}
	_ = loConn.Close()

	// 2. External TCP to 1.1.1.1:443 MUST fail/timeout while kill switch is active.
	blockedConn, err := net.DialTimeout("tcp", "1.1.1.1:443", 2*time.Second)
	if err == nil {
		_ = blockedConn.Close()
		t.Fatal("FAIL: outbound TCP to 1.1.1.1:443 succeeded while WFP kill switch was active")
	}
	t.Logf("PASS: outbound TCP to 1.1.1.1:443 blocked as expected: %v", err)

	// 3. Remove kill switch and confirm external connectivity restores cleanly.
	if err := wfp.RemoveKillSwitch(); err != nil {
		t.Fatalf("live WFP RemoveKillSwitch failed: %v", err)
	}
	removed = true

	postConn, err := net.DialTimeout("tcp", "1.1.1.1:443", 4*time.Second)
	if err != nil {
		t.Fatalf("FAIL: outbound TCP to 1.1.1.1:443 did not recover after RemoveKillSwitch: %v", err)
	}
	_ = postConn.Close()
	t.Log("PASS: outbound TCP to 1.1.1.1:443 restored after RemoveKillSwitch")
}
