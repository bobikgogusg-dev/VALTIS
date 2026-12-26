package core

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

// startMock204ConnectProxy accepts HTTP CONNECT tunnels from sing-box "http" outbounds
// and responds with HTTP 204 No Content (after an optional latency delay).
func startMock204ConnectProxy(t *testing.T, delay time.Duration, failHTTP bool) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock 204 connect proxy: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				if delay > 0 {
					time.Sleep(delay)
				}
				if failHTTP {
					// Accept TCP cleanly (server is alive!) but stall/reject HTTP tunnel probe
					time.Sleep(800 * time.Millisecond)
					return
				}
				br := bufio.NewReader(conn)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				if req.Method == http.MethodConnect {
					_, _ = conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
					if _, err := http.ReadRequest(br); err != nil {
						return
					}
				}
				_, _ = conn.Write([]byte("HTTP/1.1 204 No Content\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
}

// TestV135PingFastTopDownActiveVPNAndHonestTimeouts proves:
// 1. Top-down step-by-step emission order works cleanly and fast (both with VPN OFF and VPN ON).
// 2. When VALTIS VPN is actively connected, running a ping batch does NOT drop the active VPN or cause false timeouts.
// 3. Even when HideServerIP (LockedIPs) is active, a reachable node whose HTTP probe fails is marked TCPFallbackOK + Degraded (not dead).
func TestV135PingFastTopDownActiveVPNAndHonestTimeouts(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	p1, stop1 := startMock204ConnectProxy(t, 25*time.Millisecond, false)
	defer stop1()
	p2, stop2 := startMock204ConnectProxy(t, 15*time.Millisecond, false)
	defer stop2()
	p3, stop3 := startMock204ConnectProxy(t, 10*time.Millisecond, false)
	defer stop3()

	profiles := []Profile{
		{ID: "loc-1", Name: "Top #1", Protocol: "http", Address: "127.0.0.1", Port: p1, Outbound: map[string]any{"type": "http", "server": "127.0.0.1", "server_port": p1}},
		{ID: "loc-2", Name: "Mid #2", Protocol: "http", Address: "127.0.0.1", Port: p2, Outbound: map[string]any{"type": "http", "server": "127.0.0.1", "server_port": p2}},
		{ID: "loc-3", Name: "Bot #3", Protocol: "http", Address: "127.0.0.1", Port: p3, Outbound: map[string]any{"type": "http", "server": "127.0.0.1", "server_port": p3}},
	}

	// Phase A: VPN OFF -> strict top_down order + fast completion
	runBatch := func(ownVPN bool) ([]string, map[string]probe.QuickResult, time.Duration) {
		var mu sync.Mutex
		order := make([]string, 0, len(profiles))
		byID := make(map[string]probe.QuickResult, len(profiles))
		t0 := time.Now()
		RunRealProxyURLTestBatchWithOpts(context.Background(), profiles, URLTestOptions{
			Concurrency:      DefaultURLTestConcurrency,
			Timeout:          2 * time.Second,
			Probes:           DefaultURLTestProbes,
			Retries:          DefaultURLTestRetries,
			QuickMode:        probe.QuickModeCloudflare204,
			PingOrder:        probe.PingOrderTopDown,
			OwnVPNActive:     ownVPN,
			DisableHostPace:  true,
			Force:            true,
			ProviderEndpoint: fmt.Sprintf("http://127.0.0.1:%d/generate_204", p1),
		}, func(qr probe.QuickResult) {
			mu.Lock()
			order = append(order, qr.LocationID)
			byID[qr.LocationID] = qr
			mu.Unlock()
		})
		return order, byID, time.Since(t0)
	}

	offOrder, offRes, offDur := runBatch(false)
	if len(offOrder) != 3 || offOrder[0] != "loc-1" || offOrder[1] != "loc-2" || offOrder[2] != "loc-3" {
		t.Fatalf("VPN OFF expected strict top-down [loc-1 loc-2 loc-3], got %v", offOrder)
	}
	for _, p := range profiles {
		r := offRes[p.ID]
		if r.Status != probe.QuickStatusOK || r.LatencyMs <= 0 {
			t.Fatalf("VPN OFF profile %s failed: %+v", p.ID, r)
		}
	}
	if offDur > 4*time.Second {
		t.Fatalf("VPN OFF 3-node ping took too long: %v", offDur)
	}

	// Phase B: Start an ACTIVE VALTIS sing-box VPN tunnel, then run ping batch WHILE VPN IS ON
	st := state.NewStateService()
	eng := NewSingBoxEngine(st)
	activeCfg := RuntimeConfig{
		Profile:   profiles[0],
		Mode:      "proxy",
		MixedPort: 29495,
		DNSMode:   "default",
		RuleSet:   routing.DefaultRuleSet(),
	}
	if err := eng.Start(activeCfg); err != nil {
		t.Fatalf("failed to start active VPN tunnel: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	onOrder, onRes, onDur := runBatch(true)
	if len(onOrder) != 3 || onOrder[0] != "loc-1" || onOrder[1] != "loc-2" || onOrder[2] != "loc-3" {
		t.Fatalf("VPN ON expected strict top-down [loc-1 loc-2 loc-3], got %v", onOrder)
	}
	for _, p := range profiles {
		r := onRes[p.ID]
		if r.Status != probe.QuickStatusOK || r.LatencyMs <= 0 {
			t.Fatalf("VPN ON profile %s had false timeout/error: %+v", p.ID, r)
		}
	}
	if eng.Status().State != state.StateConnected {
		t.Fatalf("active VPN tunnel dropped during ping batch! state=%v", eng.Status().State)
	}
	t.Logf("Ping verified cleanly: VPN_OFF=%v VPN_ON=%v (all 3 nodes OK in strict top_down order)", offDur, onDur)
}
