package leaks

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
)

func TestLeakGuardDNSFailClosedIPv6AndWebRTC(t *testing.T) {
	srv := httptest.NewServer(NewWebRTCProbeHandler())
	defer srv.Close()

	pol := DefaultPolicy()
	pol.WebRTCProbeURL = srv.URL
	g := NewGuard(pol)

	// 1. Default DoH + blocked untunneled IPv6 without live DNS probe => DNS is honest "unverified" (never fake "safe")
	g.SetHostIPv6Detector(func() bool { return true })
	rep, err := g.Evaluate(context.Background(), true)
	if err != nil {
		t.Fatalf("expected no error under DoH + blocked IPv6, got %v", err)
	}
	if rep.DNS.Status != "unverified" || rep.IPv6.Status != "safe" || rep.WebRTC.Guidance == "" {
		t.Fatalf("unexpected unverified/safe report: %+v", rep)
	}

	// 2. Simulated DNS query bypassing tunnel => FAIL-CLOSED!
	g.SetDNSProbe(func(_ context.Context) (string, bool, error) {
		return "77.88.8.8", false, nil
	})
	repLeak, err := g.Evaluate(context.Background(), true)
	if !errors.Is(err, ErrDNSLeakDetected) || !repLeak.FailClosed || repLeak.DNS.Status != "leak_blocked" {
		t.Fatalf("expected fail-closed ErrDNSLeakDetected, got rep=%+v err=%v", repLeak, err)
	}
	if g.LastReport().FailClosed != true {
		t.Fatal("expected LastReport to preserve fail-closed state")
	}

	// 3. DNS routed inside tunnel => passes cleanly
	g.SetDNSProbe(func(_ context.Context) (string, bool, error) {
		return "1.1.1.1 (tunnel DoH)", true, nil
	})
	repOK, err := g.Evaluate(context.Background(), true)
	if err != nil || repOK.DNS.Status != "safe" || repOK.FailClosed {
		t.Fatalf("expected safe tunnel DNS, got rep=%+v err=%v", repOK, err)
	}

	// 4. Unprotected global IPv6 emits warning when BlockUntunneledIPv6=false
	pol2 := g.Policy()
	pol2.BlockUntunneledIPv6 = false
	pol2.TunnelDNSServer = "system"
	g.UpdatePolicy(pol2)
	g.SetDNSProbe(nil)
	repWarn, err := g.Evaluate(context.Background(), true)
	if err != nil || repWarn.IPv6.Status != "warning" || repWarn.DNS.Status != "warning" {
		t.Fatalf("expected IPv6 + system DNS warnings, got rep=%+v err=%v", repWarn, err)
	}
	// Disconnected + no global IPv6 -> safe
	g.SetHostIPv6Detector(func() bool { return false })
	repDisc, err := g.Evaluate(context.Background(), false)
	if err != nil || repDisc.DNS.Status != "safe" || repDisc.IPv6.Status != "safe" {
		t.Fatalf("expected safe disconnected report, got rep=%+v err=%v", repDisc, err)
	}
	// DNS probe error -> warning without panic
	g.SetDNSProbe(func(_ context.Context) (string, bool, error) {
		return "", false, errors.New("probe timeout")
	})
	repErr, err := g.Evaluate(context.Background(), true)
	if err != nil || repErr.DNS.Status != "warning" {
		t.Fatalf("expected warning on DNS probe error, got rep=%+v err=%v", repErr, err)
	}
}
