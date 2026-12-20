package probe

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestTimeoutNeverEqualsZero(t *testing.T) {
	// Mock server that accepts TCP? No, dial hook simulates blackhole sleep 2s > 150ms timeout.
	qp := NewQuickPinger(5, 150*time.Millisecond, 15*time.Second)
	qp.SetDialFunc(func(ctx context.Context, _ string) (int, error) {
		tm := time.NewTimer(2 * time.Second)
		defer tm.Stop()
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case <-tm.C:
			return 2000, nil
		}
	})

	var res QuickResult
	for r := range qp.PingAll(context.Background(), []TargetSpec{
		{LocationID: "dead-1", Name: "Blackhole", Address: "192.0.2.1", Port: 443},
	}, true) {
		res = r
	}
	if res.Status != QuickStatusTimeout {
		t.Fatalf("expected timeout status, got %s (%+v)", res.Status, res)
	}
	if res.LatencyMs != -1 {
		t.Fatalf("timeout MUST produce latency=-1, NEVER 0; got %d", res.LatencyMs)
	}
	if len(res.RawProbes) != 0 {
		t.Fatalf("failed probes must not enter median slice, got %v", res.RawProbes)
	}

	orch := NewOrchestrator(DefaultSettings())
	rec := orch.RecordQuickResult(res)
	if rec.LatencyMs != -1 || rec.QuickStatus != QuickStatusTimeout {
		t.Fatalf("orchestrator converted timeout to %d/%s", rec.LatencyMs, rec.QuickStatus)
	}
}

func TestCacheInvalidateOnNetworkChangeManualForceAndBenchIsolation(t *testing.T) {
	qp := NewQuickPinger(5, time.Second, 15*time.Second)
	calls := 0
	qp.SetDialFunc(func(context.Context, string) (int, error) {
		calls++
		return 47, nil
	})
	targets := []TargetSpec{{LocationID: "eu-1", Name: "Warsaw-1", Address: "198.51.100.10", Port: 443}}

	// 1. Live warm-up (3 probes)
	var r1 QuickResult
	for r := range qp.PingAll(context.Background(), targets, false) {
		r1 = r
	}
	if r1.FromCache || r1.CacheSource != CacheSourceLive || r1.LatencyMs != 47 || calls != 3 {
		t.Fatalf("warm-up failed: %+v calls=%d", r1, calls)
	}

	// 2. Background cache hit
	var r2 QuickResult
	for r := range qp.PingAll(context.Background(), targets, false) {
		r2 = r
	}
	if !r2.FromCache {
		t.Fatalf("expected cache hit within 15s, got %+v", r2)
	}

	// 3. Simulated network change (Wi-Fi -> LTE) invalidates cache -> cache=false
	qp.InvalidateAll()
	var r3 QuickResult
	for r := range qp.PingAll(context.Background(), targets, false) {
		r3 = r
	}
	if r3.FromCache {
		t.Fatalf("expected fresh probe (cache=false) after network change, got %+v", r3)
	}

	// 4. Manual Test all (force=true) strictly ignores warm cache
	var r4 QuickResult
	for r := range qp.PingAll(context.Background(), targets, true) {
		r4 = r
	}
	if r4.FromCache {
		t.Fatalf("manual force=true must ignore cache, got %+v", r4)
	}

	// 5. Bench-sourced measurements NEVER enter live UI cache
	qp.InvalidateAll()
	qp.SetCacheSource(CacheSourceBench)
	for range qp.PingAll(context.Background(), targets, false) {
	}
	qp.SetCacheSource(CacheSourceLive)
	if _, ok := qp.cache.Get("eu-1"); ok {
		t.Fatalf("bench-sourced result leaked into live cache!")
	}
}

func TestICMPSkippedNeverZeroInMedianOrLatency(t *testing.T) {
	icmpRes := RunICMPLayer("198.51.100.10", 3, time.Second, func(string, time.Duration) (int, bool, string, error) {
		return 0, true, "access_denied", fmt.Errorf("skipped (no admin)")
	})
	if !icmpRes.Skipped || icmpRes.LatencyMs != -1 {
		t.Fatalf("skipped ICMP must have Skipped=true and LatencyMs=-1, got %+v", icmpRes)
	}

	orch := NewOrchestrator(DefaultSettings())
	res := orch.RecordFullLayers(
		TargetSpec{LocationID: "icmp-skip", Name: "Warsaw-1", Protocol: "valtis-aegis", Address: "198.51.100.10", Port: 443},
		[]LayerResult{
			icmpRes,
			{Layer: LayerTCP, Success: true, LatencyMs: 55},
			{Layer: LayerTLS, Success: true, LatencyMs: 62},
			{Layer: LayerProtocol, Success: true, LatencyMs: 68, Detail: "VALTIS-Aegis OK"},
		},
	)
	if res.LatencyMs != 68 || res.LatencyLayer != LayerProtocol {
		t.Fatalf("expected 68ms (Protocol) unaffected by skipped ICMP, got %dms (%s)", res.LatencyMs, res.LatencyLayer)
	}

	// Even if only skipped ICMP is present, LatencyMs must remain -1 (never 0)
	resOnlyICMP := orch.RecordFullLayers(
		TargetSpec{LocationID: "icmp-only-skip", Protocol: "valtis-aegis", Address: "198.51.100.10", Port: 443},
		[]LayerResult{icmpRes},
	)
	if resOnlyICMP.LatencyMs != -1 {
		t.Fatalf("skipped-only ICMP must NOT yield 0ms latency, got %d", resOnlyICMP.LatencyMs)
	}
}

func TestSanityWarningSubMsWANAndDegradedOver5000ms(t *testing.T) {
	// External WAN IP returning 0ms -> Suspicious=true + logged [sanity] warning
	qp := NewQuickPinger(5, time.Second, 15*time.Second)
	qp.SetDialFunc(func(context.Context, string) (int, error) { return 0, nil })
	var sus QuickResult
	for r := range qp.PingAll(context.Background(), []TargetSpec{
		{LocationID: "wan-sus", Name: "External", Address: "8.8.8.8", Port: 443},
	}, true) {
		sus = r
	}
	if !sus.Suspicious || sus.HostKind != HostKindWAN {
		t.Fatalf("expected suspicious=true on <1ms external WAN IP, got %+v", sus)
	}
	foundSanityLog := false
	for _, line := range RecentDebugLogs() {
		if strings.Contains(line, "[sanity]") && strings.Contains(line, "8.8.8.8:443") {
			foundSanityLog = true
			break
		}
	}
	if !foundSanityLog {
		t.Fatalf("expected [sanity] warning in RecentDebugLogs")
	}

	// Latency > 5000ms -> QuickStatusDegraded
	qp.SetDialFunc(func(context.Context, string) (int, error) { return 5400, nil })
	var deg QuickResult
	for r := range qp.PingAll(context.Background(), []TargetSpec{
		{LocationID: "wan-deg", Name: "Slow", Address: "8.8.8.8", Port: 443},
	}, true) {
		deg = r
	}
	if deg.Status != QuickStatusDegraded || deg.LatencyMs != 5400 {
		t.Fatalf("expected degraded status for >5000ms, got %+v", deg)
	}

	// Partial failure (1 fail + 2 ok) -> median computed ONLY from successful probes
	attempt := 0
	qp.SetDialFunc(func(context.Context, string) (int, error) {
		attempt++
		if attempt == 2 {
			return -1, fmt.Errorf("transient error")
		}
		if attempt == 1 {
			return 46, nil
		}
		return 50, nil
	})
	var partial QuickResult
	for r := range qp.PingAll(context.Background(), []TargetSpec{
		{LocationID: "wan-part", Name: "Partial", Address: "198.51.100.10", Port: 443},
	}, true) {
		partial = r
	}
	if partial.Status != QuickStatusOK || partial.LatencyMs != 48 || len(partial.RawProbes) != 2 {
		t.Fatalf("expected median 48 from [46,50] ignoring failed probe, got %+v", partial)
	}
}

func TestLiveDiagnosticLoopbackVsWANVsTestNet(t *testing.T) {
	// 1. Local loopback TCP listener
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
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
	loopPort := ln.Addr().(*net.TCPAddr).Port

	qp := NewQuickPinger(15, 1500*time.Millisecond, 15*time.Second)
	targets := []TargetSpec{
		{LocationID: "loopback", Name: "127.0.0.1", Protocol: "vless", Address: "127.0.0.1", Port: loopPort},
		{LocationID: "testnet", Name: "192.0.2.1", Protocol: "vless", Address: "192.0.2.1", Port: 443},
		{LocationID: "eu-1", Name: "Public-DNS-1 (1.1.1.1)", Protocol: "vless", Address: "1.1.1.1", Port: 443},
		{LocationID: "eu-2", Name: "Public-DNS-2 (9.9.9.9)", Protocol: "vless", Address: "9.9.9.9", Port: 443},
	}

	got := make(map[string]QuickResult)
	for r := range qp.PingAll(context.Background(), targets, true) {
		got[r.LocationID] = r
		t.Logf("DIAG | %-24s | method=%-4s | raw=%v | median=%dms (subMs=%v) | jitter=%dms | host=%-8s | suspicious=%v | cache=%v | source=%s | status=%s",
			r.Name, r.Method, r.RawProbes, r.LatencyMs, r.SubMs, r.JitterMs, r.HostKind, r.Suspicious, r.FromCache, r.CacheSource, r.Status)
	}

	lb := got["loopback"]
	if lb.Status != QuickStatusOK || lb.HostKind != HostKindLoopback || lb.LatencyMs >= 30 {
		t.Fatalf("loopback expected <30ms ok loopback, got %+v", lb)
	}
	tn := got["testnet"]
	if tn.Status != QuickStatusTimeout || tn.LatencyMs != -1 {
		t.Fatalf("192.0.2.1 TEST-NET MUST timeout with latency=-1 (never fake 0/1ms!), got %+v", tn)
	}

	// Real WAN check: if reachable from this host, public WAN target must classify as WAN with positive latency.
	eu1 := got["eu-1"]
	if eu1.Status == QuickStatusOK {
		if eu1.HostKind != HostKindWAN || eu1.LatencyMs < 1 {
			t.Fatalf("WAN target expected HostKindWAN and latency >= 1ms, got %+v", eu1)
		}
		t.Logf("REAL WAN VERIFIED: WAN=%dms vs Loopback=%dms", eu1.LatencyMs, lb.LatencyMs)
	} else {
		t.Logf("NOTE: Real WAN target unreachable in this test environment (status=%s err=%s)", eu1.Status, eu1.ErrorCode)
	}
}

func TestClassifyHostVirtualInterfacesAndInvalidationHelpers(t *testing.T) {
	if ClassifyHost("localhost") != HostKindLoopback || ClassifyHost("127.0.0.1:443") != HostKindLoopback {
		t.Fatalf("expected loopback classification")
	}
	if ClassifyHost("192.168.1.1") != HostKindLAN || ClassifyHost("10.0.0.5:80") != HostKindLAN {
		t.Fatalf("expected LAN classification")
	}
	if ClassifyHost("198.51.100.10") != HostKindWAN || ClassifyHost("example.com") != HostKindWAN {
		t.Fatalf("expected WAN classification")
	}
	if !isVirtualOrTunnelInterface("happ-xray") || !isVirtualOrTunnelInterface("vEthernet (Default Switch)") || isVirtualOrTunnelInterface("Беспроводная сеть") {
		t.Fatalf("virtual/tunnel interface classifier mismatch")
	}
	if DebugLogPath() == "" {
		t.Fatalf("expected non-empty debug log path")
	}
	qp := NewQuickPinger(5, time.Second, 15*time.Second)
	qp.InvalidateLocation("missing")
	fp := NewFullProber(time.Second, 2, 42)
	fp.InvalidateLocation("missing")
	fp.InvalidateAll()
	orch := NewOrchestrator(DefaultSettings())
	orch.InvalidateLocation("missing")
	orch.InvalidateAll()

	// Exercise directTCPProbe on unreachable port and realTCPDial invalid addr fallback
	badOut := directTCPProbe(context.Background(), "127.0.0.1", 1, "")
	if badOut.Err == nil || badOut.LatencyMs != -1 {
		t.Fatalf("expected error on closed port 1, got %+v", badOut)
	}
	if _, err := realTCPDial(context.Background(), "invalid-no-port"); err == nil {
		t.Fatalf("expected error on invalid addr without port")
	}
}
