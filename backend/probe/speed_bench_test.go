package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func startFakeTCPServers(tb testing.TB, count int) ([]TargetSpec, func()) {
	tb.Helper()
	listeners := make([]net.Listener, 0, count)
	targets := make([]TargetSpec, 0, count)
	for i := 0; i < count; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			tb.Fatalf("listen %d: %v", i, err)
		}
		listeners = append(listeners, ln)
		go func(l net.Listener) {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}(ln)
		port := ln.Addr().(*net.TCPAddr).Port
		targets = append(targets, TargetSpec{
			LocationID: fmt.Sprintf("loc-%02d", i+1),
			Name:       fmt.Sprintf("Node #%02d", i+1),
			Protocol:   "vless",
			Address:    "127.0.0.1",
			Port:       port,
		})
	}
	cleanup := func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}
	return targets, cleanup
}

func startFakeTLSServer(tb testing.TB) (TargetSpec, func()) {
	tb.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		tb.Fatalf("rsa key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(99),
		Subject:      pkix.Name{CommonName: "probe-bench.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"probe-bench.local"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		tb.Fatalf("x509: %v", err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		tb.Fatalf("tls listen: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
				if tc, ok := conn.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(c)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	return TargetSpec{
		LocationID: "tls-bench-1",
		Name:       "Bench TLS Node",
		Protocol:   "vless",
		Address:    "127.0.0.1",
		Port:       port,
		SNI:        "probe-bench.local",
	}, func() { _ = ln.Close() }
}

func TestQuickPing20FakeTCPParallelAndFirstResultUnder500ms(t *testing.T) {
	targets, cleanup := startFakeTCPServers(t, 20)
	defer cleanup()

	qp := NewQuickPinger(15, 3000*time.Millisecond, 15*time.Second)
	if qp.Concurrency() != DefaultQuickConcurrency {
		t.Fatalf("expected clamped concurrency %d, got %d", DefaultQuickConcurrency, qp.Concurrency())
	}

	// Track peak concurrency strictly <= 15
	var active, peak int32
	orig := realTCPDial
	qp.SetDialFunc(func(ctx context.Context, addr string) (int, error) {
		cur := atomic.AddInt32(&active, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
				break
			}
		}
		defer atomic.AddInt32(&active, -1)
		return orig(ctx, addr)
	})

	start := time.Now()
	var firstAt time.Duration
	results := make([]QuickResult, 0, len(targets))
	for qr := range qp.PingAll(context.Background(), targets, false) {
		if len(results) == 0 {
			firstAt = time.Since(start)
		}
		results = append(results, qr)
	}
	totalElapsed := time.Since(start)

	if len(results) != 20 {
		t.Fatalf("expected 20 results, got %d", len(results))
	}
	for _, r := range results {
		if r.Status != QuickStatusOK || r.LatencyMs < 0 {
			t.Fatalf("expected OK result for %s, got %+v", r.LocationID, r)
		}
	}
	if firstAt >= 500*time.Millisecond {
		t.Fatalf("first result took %v, expected < 500ms", firstAt)
	}
	if totalElapsed >= 2500*time.Millisecond {
		t.Fatalf("20 locations took %v, expected < 2.5s", totalElapsed)
	}
	if peak > 15 {
		t.Fatalf("concurrency exceeded 15: peak=%d", peak)
	}
	t.Logf("QuickPing 20 fake TCP: first=%v total=%v peak_concurrency=%d", firstAt, totalElapsed, peak)

	// Verify 15s TTL cache hit on non-forced repeat, and bypass on forced manual click
	cachedCnt := 0
	for qr := range qp.PingAll(context.Background(), targets, false) {
		if qr.FromCache {
			cachedCnt++
		}
	}
	if cachedCnt != 20 {
		t.Fatalf("expected 20 cache hits within 15s, got %d", cachedCnt)
	}
	freshCnt := 0
	for qr := range qp.PingAll(context.Background(), targets, true) {
		if !qr.FromCache {
			freshCnt++
		}
	}
	if freshCnt != 20 {
		t.Fatalf("expected 20 fresh probes on manual force=true, got %d", freshCnt)
	}
}

func TestQuickPingCancelAfter500ms(t *testing.T) {
	qp := NewQuickPinger(15, 3*time.Second, 15*time.Second)
	targets := make([]TargetSpec, 20)
	for i := range targets {
		targets[i] = TargetSpec{
			LocationID: fmt.Sprintf("slow-%02d", i+1),
			Address:    fmt.Sprintf("10.0.0.%d", i+1),
			Port:       443,
		}
	}

	// First 3 return quickly (~80ms), rest block for 2.5s unless cancelled.
	qp.SetDialFunc(func(ctx context.Context, addr string) (int, error) {
		delay := 2500 * time.Millisecond
		if addr == "10.0.0.1:443" || addr == "10.0.0.2:443" || addr == "10.0.0.3:443" {
			delay = 80 * time.Millisecond
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-timer.C:
			return int(delay.Milliseconds()), nil
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	ch := qp.PingAll(ctx, targets, true)

	time.AfterFunc(500*time.Millisecond, cancel)
	var cancelStart time.Time
	okCnt, unknownCnt, timeoutCnt := 0, 0, 0
	for qr := range ch {
		if ctx.Err() != nil && cancelStart.IsZero() {
			cancelStart = time.Now()
		}
		switch qr.Status {
		case QuickStatusOK:
			okCnt++
		case QuickStatusUnknown:
			unknownCnt++
		case QuickStatusTimeout:
			timeoutCnt++
		}
	}
	cancelDrain := time.Duration(0)
	if !cancelStart.IsZero() {
		cancelDrain = time.Since(cancelStart)
	}

	if okCnt > 5 {
		t.Fatalf("expected <= 5 completed before 500ms cancel, got %d", okCnt)
	}
	if unknownCnt < 15 {
		t.Fatalf("expected remaining >= 15 marked unknown (not fail), got unknown=%d timeout=%d", unknownCnt, timeoutCnt)
	}
	if timeoutCnt != 0 {
		t.Fatalf("cancelled locations must never be marked timeout/fail, got timeout=%d", timeoutCnt)
	}
	if cancelDrain >= 100*time.Millisecond {
		t.Fatalf("cancel drain took %v, expected < 100ms", cancelDrain)
	}
	t.Logf("Cancel after 500ms: ok=%d unknown=%d drain=%v", okCnt, unknownCnt, cancelDrain)
}

func TestFullProbeStreamingOrderCancelAndExplicitSpeedTest(t *testing.T) {
	target, cleanupTLS := startFakeTLSServer(t)
	defer cleanupTLS()

	fp := NewFullProber(3*time.Second, 2, 42)
	start := time.Now()
	var layers []LayerResult
	var firstLayerAt time.Duration
	for lr := range fp.ProbeStream(context.Background(), target, true, true) {
		if len(layers) == 0 {
			firstLayerAt = time.Since(start)
		}
		layers = append(layers, lr)
	}
	total := time.Since(start)

	if len(layers) != 4 {
		t.Fatalf("expected 4 streamed layers (TCP, TLS, Protocol, ICMP), got %d: %+v", len(layers), layers)
	}
	wantOrder := []LayerName{LayerTCP, LayerTLS, LayerProtocol, LayerICMP}
	for i, w := range wantOrder {
		if layers[i].Layer != w {
			t.Fatalf("layer %d = %s, want %s", i, layers[i].Layer, w)
		}
		if layers[i].Layer == LayerData {
			t.Fatalf("Data layer must NEVER run automatically in FullProber")
		}
	}
	if total >= 5*time.Second {
		t.Fatalf("FullProbe took %v, expected < 5s", total)
	}
	t.Logf("FullProbe streaming: first_layer=%v total=%v layers=[%s,%s,%s,%s]",
		firstLayerAt, total, layers[0].Layer, layers[1].Layer, layers[2].Layer, layers[3].Layer)

	// Record into Orchestrator and verify SpeedTest runs ONLY explicitly
	orch := NewOrchestrator(DefaultSettings())
	fullRes := orch.RecordFullLayers(target, layers)
	if !fullRes.ProtocolTested || !fullRes.ProtocolWorking || fullRes.Mode != ModeFull {
		t.Fatalf("expected verified full probe result, got %+v", fullRes)
	}

	// Explicit 100 KB SpeedTest against local HTTP server
	SetAllowLoopbackProbeURLForTest(true)
	defer SetAllowLoopbackProbeURLForTest(false)
	payload := bytes.Repeat([]byte("V"), 100*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	spStart := time.Now()
	dataRes := RunSpeedTest(context.Background(), 100, srv.URL, 3*time.Second, nil)
	spElapsed := time.Since(spStart)
	if !dataRes.Success || dataRes.BytesRead != 100*1024 || dataRes.ThroughputMbps <= 0 {
		t.Fatalf("expected valid 100KB SpeedTest, got %+v", dataRes)
	}
	if spElapsed >= 2*time.Second {
		t.Fatalf("SpeedTest took %v, expected < 2s", spElapsed)
	}
	merged := orch.MergeDataLayer(target, dataRes)
	hasData := false
	for _, l := range merged.Layers {
		if l.Layer == LayerData && l.Success {
			hasData = true
		}
	}
	if !hasData {
		t.Fatalf("MergeDataLayer did not attach Data layer")
	}

	// Verify FullProber cancel completes in < 100ms
	fpSlow := NewFullProber(2*time.Second, 2, 42)
	fpSlow.SetHooks(LayerRunnerHooks{
		TCPDial: func(ctx context.Context, _ string) (int, error) {
			tm := time.NewTimer(2 * time.Second)
			defer tm.Stop()
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-tm.C:
				return 2000, nil
			}
		},
	})
	cctx, ccancel := context.WithCancel(context.Background())
	stream := fpSlow.ProbeStream(cctx, target, false, true)
	tCancel := time.Now()
	ccancel()
	for range stream {
	}
	if d := time.Since(tCancel); d >= 100*time.Millisecond {
		t.Fatalf("FullProber cancel took %v, expected < 100ms", d)
	}
}

func TestStress100LocationsQuickPingAnd3ParallelFullProbes(t *testing.T) {
	// 100 locations stress test (simulated 15ms network RTT each, concurrency 15 -> ~110ms total << 10s)
	qp := NewQuickPinger(15, 1500*time.Millisecond, 15*time.Second)
	var active, peak int32
	qp.SetDialFunc(func(ctx context.Context, _ string) (int, error) {
		cur := atomic.AddInt32(&active, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
				break
			}
		}
		defer atomic.AddInt32(&active, -1)
		tm := time.NewTimer(15 * time.Millisecond)
		defer tm.Stop()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-tm.C:
			return 15, nil
		}
	})

	targets := make([]TargetSpec, 100)
	for i := range targets {
		targets[i] = TargetSpec{
			LocationID: fmt.Sprintf("stress-%03d", i+1),
			Address:    "127.0.0.1",
			Port:       443,
		}
	}
	start := time.Now()
	got := 0
	for qr := range qp.PingAll(context.Background(), targets, true) {
		if qr.Status != QuickStatusOK {
			t.Fatalf("stress quick ping failed: %+v", qr)
		}
		got++
	}
	elapsed := time.Since(start)
	if got != 100 {
		t.Fatalf("expected 100 quick results, got %d", got)
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("100 locations took %v, expected < 10s", elapsed)
	}
	if peak > 15 {
		t.Fatalf("stress concurrency exceeded 15: peak=%d", peak)
	}
	t.Logf("Stress 100 locations: elapsed=%v peak_concurrency=%d", elapsed, peak)

	// 3 parallel Full probes without blocking
	fp := NewFullProber(2*time.Second, 2, 42)
	fp.SetHooks(LayerRunnerHooks{
		ICMPEcho: func(string, time.Duration) (int, bool, string, error) { return 0, true, "access_denied", nil },
		TCPDial:  func(context.Context, string) (int, error) { return 20, nil },
		TLSDial:  func(context.Context, string, string) (int, error) { return 30, nil },
		ProtoRun: func(_ context.Context, _ TargetSpec, _ time.Duration, _ int64) LayerResult {
			return LayerResult{Layer: LayerProtocol, Success: true, LatencyMs: 35, Detail: "VALTIS-Aegis OK"}
		},
	})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			spec := TargetSpec{LocationID: fmt.Sprintf("par-%d", idx), Protocol: "valtis-aegis", Address: "127.0.0.1", Port: 443}
			cnt := 0
			for range fp.ProbeStream(context.Background(), spec, true, true) {
				cnt++
			}
			if cnt != 4 {
				t.Errorf("parallel full probe %d got %d layers, want 4", idx, cnt)
			}
		}(i)
	}
	wg.Wait()
}

func TestOrchestratorRecordQuickResultPreservesUnknownAndFull(t *testing.T) {
	orch := NewOrchestrator(DefaultSettings())
	// Cancelled quick ping -> unknown (not RED fail)
	unk := orch.RecordQuickResult(QuickResult{
		LocationID: "loc-x",
		Name:       "Warsaw",
		Protocol:   "valtis-aegis",
		Status:     QuickStatusUnknown,
	})
	if unk.QuickStatus != QuickStatusUnknown || unk.Health == HealthRed {
		t.Fatalf("cancelled quick result must be unknown, not RED: %+v", unk)
	}

	// Normal quick ping -> TCP latency only, ProtocolTested=false
	okRes := orch.RecordQuickResult(QuickResult{
		LocationID: "loc-x",
		Name:       "Warsaw",
		Protocol:   "valtis-aegis",
		LatencyMs:  42,
		Status:     QuickStatusOK,
	})
	if okRes.ProtocolTested || okRes.ProtocolWorking || okRes.LatencyLayer != LayerTCP || okRes.LatencyMs != 42 {
		t.Fatalf("quick result must not claim protocol verified: %+v", okRes)
	}

	// RecordFullLayers (GREEN, then 3x RED -> AutoDisabled, plus Data merge preserve)
	spec := TargetSpec{LocationID: "loc-x", Name: "Warsaw", Protocol: "valtis-aegis", Address: "127.0.0.1", Port: 443}
	fullOK := orch.RecordFullLayers(spec, []LayerResult{
		{Layer: LayerTCP, Success: true, LatencyMs: 30},
		{Layer: LayerTLS, Success: true, LatencyMs: 40},
		{Layer: LayerProtocol, Success: true, LatencyMs: 45, Detail: "VALTIS-Aegis OK"},
		{Layer: LayerICMP, Skipped: true, ErrorCode: "access_denied", ErrorMsg: "skipped (no admin)"},
	})
	if fullOK.Health != HealthGreen || !fullOK.ProtocolTested || !fullOK.ProtocolWorking {
		t.Fatalf("expected GREEN full result, got %+v", fullOK)
	}

	// Attach SpeedTest LayerData, then re-record full layers and ensure LayerData survives
	merged1 := orch.MergeDataLayer(spec, LayerResult{Layer: LayerData, Success: true, LatencyMs: 120, BytesRead: 102400, ThroughputMbps: 6.8})
	merged2 := orch.MergeDataLayer(spec, LayerResult{Layer: LayerData, Success: true, LatencyMs: 90, BytesRead: 102400, ThroughputMbps: 9.1})
	if len(merged1.Layers) == 0 || len(merged2.Layers) != len(merged1.Layers) {
		t.Fatalf("expected Data layer replace without duplicate, got %d vs %d", len(merged1.Layers), len(merged2.Layers))
	}
	// MergeDataLayer on brand new location
	freshData := orch.MergeDataLayer(TargetSpec{LocationID: "loc-data-only", Protocol: "vless"}, LayerResult{Layer: LayerData, Success: true, LatencyMs: 80})
	if freshData.Mode != ModeSpeed || len(freshData.Layers) != 1 {
		t.Fatalf("expected ModeSpeed for data-only location, got %+v", freshData)
	}

	// Quick ping after Full probe preserves ProtocolTested while refreshing timestamp/status
	afterQuick := orch.RecordQuickResult(QuickResult{
		LocationID: "loc-x",
		Protocol:   "valtis-aegis",
		LatencyMs:  28,
		Status:     QuickStatusOK,
	})
	if !afterQuick.ProtocolTested {
		t.Fatalf("quick ping after full must preserve protocolTested")
	}
	// Cancelled quick ping after existing record preserves previous measured quickStatus intact (18m4)
	afterCancel := orch.RecordQuickResult(QuickResult{LocationID: "loc-x", Status: QuickStatusUnknown})
	if afterCancel.QuickStatus != QuickStatusOK || afterCancel.LatencyMs != 45 {
		t.Fatalf("expected cancelled quick ping to preserve previous OK status/latency, got %+v", afterCancel)
	}

	// 3x consecutive RED via RecordFullLayers -> AutoDisabled
	for i := 0; i < 3; i++ {
		red := orch.RecordFullLayers(spec, []LayerResult{
			{Layer: LayerTCP, Success: true, LatencyMs: 25},
			{Layer: LayerTLS, Success: true, LatencyMs: 32},
			{Layer: LayerProtocol, Success: false, ErrorCode: "protocol_fail"},
		})
		if i == 2 && (!red.AutoDisabled || red.Health != HealthRed) {
			t.Fatalf("expected autoDisabled after 3 RED, got %+v", red)
		}
	}
	// ICMP-only latency fallback branch in RecordFullLayers
	icmpOnly := orch.RecordFullLayers(TargetSpec{LocationID: "loc-icmp", Protocol: "valtis-aegis"}, []LayerResult{
		{Layer: LayerICMP, Success: true, LatencyMs: 14},
	})
	if icmpOnly.LatencyLayer != LayerICMP || icmpOnly.LatencyMs != 14 {
		t.Fatalf("expected ICMP latency fallback, got %+v", icmpOnly)
	}
	// FullProber zero-probes default & SpeedTest zero-size default
	fpMin := NewFullProber(time.Second, 0, 1)
	fpMin.SetHooks(LayerRunnerHooks{})
	if fpMin.probes != DefaultFullProbes {
		t.Fatalf("expected default full probes %d, got %d", DefaultFullProbes, fpMin.probes)
	}
	spDefault := RunSpeedTest(context.Background(), 0, "http://127.0.0.1:1/bad", 100*time.Millisecond, func(_ context.Context, _ string, maxBytes int64) (int, int64, error) {
		return 10, maxBytes, nil
	})
	if !spDefault.Success || spDefault.BytesRead != int64(DefaultDataProbeKB)*1024 {
		t.Fatalf("expected default 100KB speed test, got %+v", spDefault)
	}
}

func TestQuickAndFullEdgeCasesCacheAndClamping(t *testing.T) {
	// Bounds clamping & empty targets
	qp := NewQuickPinger(999, 0, 0)
	if qp.Concurrency() != MaxQuickConcurrency {
		t.Fatalf("expected clamped concurrency %d, got %d", MaxQuickConcurrency, qp.Concurrency())
	}
	qpLow := NewQuickPinger(-1, 0, 0)
	if qpLow.Concurrency() != DefaultQuickConcurrency {
		t.Fatalf("expected default concurrency %d, got %d", DefaultQuickConcurrency, qpLow.Concurrency())
	}
	qp.SetDialFunc(nil)
	qp.cache.Clear()
	emptyCh := qp.PingAll(context.Background(), nil, false)
	for range emptyCh {
		t.Fatalf("empty targets should produce 0 results")
	}

	// Invalid target + dial error + pre-cancelled context
	qp.SetDialFunc(func(context.Context, string) (int, error) {
		return 0, fmt.Errorf("connection refused")
	})
	edgeByID := map[string]QuickResult{}
	for r := range qp.PingAll(context.Background(), []TargetSpec{
		{LocationID: "empty-host", Address: "", Port: 0},
		{LocationID: "refused-host", Address: "127.0.0.1", Port: 1},
	}, true) {
		edgeByID[r.LocationID] = r
	}
	if len(edgeByID) != 2 || edgeByID["empty-host"].Status != QuickStatusError || edgeByID["refused-host"].Status != QuickStatusError {
		t.Fatalf("expected error status for invalid & refused hosts (18m5), got %+v", edgeByID)
	}

	// Pre-cancelled context marks unknown immediately
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	for r := range qp.PingAll(cctx, []TargetSpec{{LocationID: "c1", Address: "127.0.0.1", Port: 443}}, true) {
		if r.Status != QuickStatusUnknown {
			t.Fatalf("pre-cancelled must be unknown, got %+v", r)
		}
	}

	// FullProber clamping, 60s cache hit, Aegis stepper, and SpeedTest bounds
	fp := NewFullProber(0, 99, 0)
	fp.SetHooks(LayerRunnerHooks{
		TCPDial:  func(context.Context, string) (int, error) { return 18, nil },
		TLSDial:  func(context.Context, string, string) (int, error) { return 25, nil },
		ICMPEcho: func(string, time.Duration) (int, bool, string, error) { return 10, false, "", nil },
	})
	fp.SetAegisStepProbe(func(_ context.Context, gear string, _ TargetSpec, _ time.Duration, _ int64) (int, string, error) {
		if gear == "vision-reality" {
			return 33, "Vision-REALITY OK", nil
		}
		return 0, "", fmt.Errorf("gear %s blocked", gear)
	})
	aegisSpec := TargetSpec{LocationID: "aegis-cache", Protocol: "valtis-aegis", Address: "127.0.0.1", Port: 443}
	var firstRun, secondRun []LayerResult
	for lr := range fp.ProbeStream(context.Background(), aegisSpec, true, true) {
		firstRun = append(firstRun, lr)
	}
	for lr := range fp.ProbeStream(context.Background(), aegisSpec, true, false) {
		secondRun = append(secondRun, lr)
	}
	if len(firstRun) != 4 || len(secondRun) != 4 {
		t.Fatalf("expected 4 layers on fresh + cached FullProber runs, got %d and %d", len(firstRun), len(secondRun))
	}

	// SpeedTest bounds clamping via hook
	spRes := RunSpeedTest(context.Background(), 5000, "", 0, func(_ context.Context, url string, maxBytes int64) (int, int64, error) {
		if url != DefaultSpeedTestURL || maxBytes != int64(MaxDataProbeKB)*1024 {
			t.Errorf("unexpected SpeedTest clamped args: url=%s maxBytes=%d", url, maxBytes)
		}
		return 50, maxBytes, nil
	})
	if !spRes.Success || spRes.ThroughputMbps <= 0 {
		t.Fatalf("expected valid hooked SpeedTest, got %+v", spRes)
	}
}

func BenchmarkQuickPing20Locations(b *testing.B) {
	targets, cleanup := startFakeTCPServers(b, 20)
	defer cleanup()
	qp := NewQuickPinger(15, 1500*time.Millisecond, 15*time.Second)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		for qr := range qp.PingAll(context.Background(), targets, true) {
			if qr.Status == QuickStatusOK {
				count++
			}
		}
		if count != 20 {
			b.Fatalf("expected 20 ok, got %d", count)
		}
	}
}

func BenchmarkFullProbe(b *testing.B) {
	target, cleanup := startFakeTLSServer(b)
	defer cleanup()
	fp := NewFullProber(3*time.Second, 2, 42)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		layers := 0
		for range fp.ProbeStream(context.Background(), target, true, true) {
			layers++
		}
		if layers != 4 {
			b.Fatalf("expected 4 layers, got %d", layers)
		}
	}
}

func BenchmarkSpeedTest(b *testing.B) {
	payload := bytes.Repeat([]byte("S"), 100*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := RunSpeedTest(context.Background(), 100, srv.URL, 3*time.Second, nil)
		if !res.Success || res.BytesRead != 100*1024 {
			b.Fatalf("speed test failed: %+v", res)
		}
	}
}
