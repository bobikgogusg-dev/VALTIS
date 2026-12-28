package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/probe"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestRunRealProxyURLTestDeadAndInvalidProfiles(t *testing.T) {
	profs := []Profile{
		{
			ID:       "dead-vless",
			Name:     "Dead VLESS Node",
			Protocol: "vless",
			Address:  "192.0.2.1",
			Port:     443,
			Outbound: map[string]any{
				"type":        "vless",
				"server":      "192.0.2.1",
				"server_port": 443,
				"uuid":        "11111111-1111-1111-1111-111111111111",
			},
		},
		{
			ID:       "bad-cfg",
			Name:     "Broken Outbound",
			Protocol: "vless",
			Address:  "198.51.100.1",
			Port:     443,
			Outbound: map[string]any{
				"type": "nonexistent-proto-xyz",
			},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	got := map[string]probe.QuickResult{}
	RunRealProxyURLTestBatch(ctx, profs, 4, 900*time.Millisecond, func(qr probe.QuickResult) {
		got[qr.LocationID] = qr
	})

	if len(got) != 2 {
		t.Fatalf("expected 2 results, got %d (%+v)", len(got), got)
	}
	if r := got["dead-vless"]; r.Status == probe.QuickStatusOK || r.LatencyMs >= 0 || r.Method != probe.LayerProtocol {
		t.Fatalf("dead VLESS node must fail real URLTest, got %+v", r)
	}
	if r := got["bad-cfg"]; r.Status != probe.QuickStatusError || r.ErrorCode != "config_invalid" {
		t.Fatalf("broken outbound must fail with config_invalid, got %+v", r)
	}

	// P2 Fix 8: 1st timeout => ConsecutiveFails=1, NOT dead yet; 3rd consecutive timeout => AutoDisabled=true
	orch := probe.NewOrchestrator(probe.DefaultSettings())
	pr1 := orch.RecordQuickResult(got["dead-vless"])
	if !pr1.ProtocolTested || pr1.ProtocolWorking || pr1.Health != probe.HealthRed || pr1.AutoDisabled || pr1.ConsecutiveFails != 1 {
		t.Fatalf("expected HealthRed with ConsecutiveFails=1 and AutoDisabled=false on 1st timeout, got %+v", pr1)
	}
	_ = orch.RecordQuickResult(got["dead-vless"])
	pr3 := orch.RecordQuickResult(got["dead-vless"])
	if !pr3.AutoDisabled || pr3.ConsecutiveFails != 3 {
		t.Fatalf("expected AutoDisabled=true after 3 consecutive timeouts, got %+v", pr3)
	}
}

func TestUnprivilegedProxyModeIgnoresWFPKillSwitchHook(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))

	// Simulate production ServiceFirewallBackend returning error when Admin/SCM service is absent
	svc.Engine().AddStateHook(func(st state.ConnectionState, cfg RuntimeConfig) error {
		if st == state.StateConnecting && cfg.KillSwitch {
			return errors.New("wfp service unavailable without admin")
		}
		return nil
	})

	// Configure unprivileged SOCKS5 mode (KillSwitchSupport == none) while user settings still have KillSwitch=true
	cfg := svc.GetSettings()
	cfg.KillSwitch = true
	svc.UpdateSettings(cfg)

	tCfg := tunnel.DefaultConfig()
	tCfg.Mode = tunnel.ModeSOCKS5
	tCfg.SOCKS5Port = 29411
	if _, err := svc.UpdateTunnelConfig(tCfg); err != nil {
		t.Fatalf("UpdateTunnelConfig SOCKS5: %v", err)
	}

	// StartProfile MUST succeed without Admin because KillSwitch is disabled in non-TUN modes!
	m, err := svc.StartProfile("vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443?security=none#Local-NoAdmin")
	if err != nil {
		t.Fatalf("unprivileged SOCKS5 StartProfile failed: %v", err)
	}
	if m.State != state.StateConnected {
		t.Fatalf("expected CONNECTED, got %s", m.State)
	}
	_ = svc.Stop()
}

func TestStartProfileAutoResolvesBothBusyMixedPorts(t *testing.T) {
	// Simulate another VPN (e.g. Happ xray.exe) occupying BOTH SOCKS5 and HTTP ports simultaneously!
	ln1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln1.Close()
	busySocks := ln1.Addr().(*net.TCPAddr).Port

	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	busyHTTP := ln2.Addr().(*net.TCPAddr).Port

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	tCfg := tunnel.DefaultConfig()
	tCfg.Mode = tunnel.ModeMixed
	tCfg.SOCKS5Port = busySocks
	tCfg.HTTPPort = busyHTTP
	tCfg.Mixed = tunnel.MixedOptions{
		EnableTUN:         false,
		EnableSOCKS5:      true,
		EnableHTTP:        true,
		EnableSystemProxy: false,
	}
	if _, err := svc.UpdateTunnelConfig(tCfg); err != nil {
		t.Fatalf("UpdateTunnelConfig: %v", err)
	}

	m, err := svc.StartProfile("vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443?security=none#Mixed-DoubleBusy")
	if err != nil {
		t.Fatalf("StartProfile failed when both Mixed ports were busy: %v", err)
	}
	defer svc.Stop()
	if m.State != state.StateConnected {
		t.Fatalf("expected CONNECTED, got %s", m.State)
	}
	st := svc.GetTunnelStatus()
	if st.Config.SOCKS5Port == busySocks || st.Config.HTTPPort == busyHTTP || st.Config.SOCKS5Port == st.Config.HTTPPort {
		t.Fatalf("expected both busy ports replaced with distinct free ports, got socks=%d http=%d (busy %d/%d)",
			st.Config.SOCKS5Port, st.Config.HTTPPort, busySocks, busyHTTP)
	}
}

func TestQuickPingAegisUsesHandshakeNotBareTCP(t *testing.T) {
	// 1. Mock VALTIS-Aegis responder: reads ClientHello wire bytes, sleeps 6ms, replies with protocol ack bytes
	aegisLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer aegisLn.Close()
	go func() {
		for {
			c, err := aegisLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				buf := make([]byte, 2048)
				n, rerr := conn.Read(buf)
				if rerr == nil && n > 0 {
					time.Sleep(6 * time.Millisecond)
					_, _ = conn.Write([]byte("AEGIS-ACK-OK-0123456789"))
				}
			}(c)
		}
	}()

	// 2. Bare TCP listener that accepts TCP and immediately closes with NO protocol reply
	bareLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer bareLn.Close()
	go func() {
		for {
			c, err := bareLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	aegisPort := aegisLn.Addr().(*net.TCPAddr).Port
	barePort := bareLn.Addr().(*net.TCPAddr).Port

	profs := []Profile{
		{
			ID:       "aegis-ok",
			Name:     "VALTIS-Aegis Valid",
			Protocol: "valtis-aegis",
			Address:  "127.0.0.1",
			Port:     aegisPort,
			Outbound: map[string]any{"type": "valtis-aegis", "server": "127.0.0.1", "server_port": aegisPort},
		},
		{
			ID:       "aegis-bare-tcp",
			Name:     "VALTIS-Aegis Bare TCP Fake",
			Protocol: "valtis-aegis",
			Address:  "127.0.0.1",
			Port:     barePort,
			Outbound: map[string]any{"type": "valtis-aegis", "server": "127.0.0.1", "server_port": barePort},
		},
	}

	var gotMu sync.Mutex
	got := map[string]probe.QuickResult{}
	RunRealProxyURLTestBatchWithOpts(context.Background(), profs, URLTestOptions{
		Concurrency: 4,
		Timeout:     2 * time.Second,
		Probes:      3,
		Seed:        42,
		Force:       true,
	}, func(qr probe.QuickResult) {
		gotMu.Lock()
		got[qr.LocationID] = qr
		gotMu.Unlock()
	})

	okRes := got["aegis-ok"]
	if okRes.Status != probe.QuickStatusOK || okRes.Method != probe.LayerProtocol || okRes.MethodLabel != "VALTIS-Aegis adaptive" {
		t.Fatalf("expected VALTIS-Aegis adaptive OK, got %+v", okRes)
	}
	if len(okRes.RawProbes) != 3 || okRes.LatencyMs < 1 {
		t.Fatalf("expected 3 raw probes and positive median latency, got %+v", okRes)
	}

	bareRes := got["aegis-bare-tcp"]
	if bareRes.Status == probe.QuickStatusOK || bareRes.LatencyMs >= 0 {
		t.Fatalf("bare TCP port without Aegis ack MUST fail (never 0ms/OK), got %+v", bareRes)
	}
}

func TestQuickPingProviderEndpointOverrideAndMedianOf3(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)
	var hits atomic.Int32
	providerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer providerSrv.Close()

	// Minimal local HTTP CONNECT proxy so sing-box "http" outbound performs a genuine end-to-end URLTest
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxyLn.Close()
	go func() {
		for {
			c, err := proxyLn.Accept()
			if err != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				br := bufio.NewReader(client)
				req, rerr := http.ReadRequest(br)
				if rerr != nil {
					return
				}
				if req.Method == http.MethodConnect {
					target, derr := net.DialTimeout("tcp", req.Host, 2*time.Second)
					if derr != nil {
						_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
						return
					}
					defer target.Close()
					_, _ = client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
					go func() { _, _ = io.Copy(target, br) }()
					_, _ = io.Copy(client, target)
					return
				}
				// Plain HTTP proxy forward (for non-CONNECT HTTP URLTest)
				req.RequestURI = ""
				resp, ferr := http.DefaultTransport.RoundTrip(req)
				if ferr != nil {
					_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
					return
				}
				defer resp.Body.Close()
				_ = resp.Write(client)
			}(c)
		}
	}()

	proxyPort := proxyLn.Addr().(*net.TCPAddr).Port
	p := Profile{
		ID:       "http-provider-ep",
		Name:     "Provider Endpoint Proxy",
		Protocol: "http",
		Address:  "127.0.0.1",
		Port:     proxyPort,
		Outbound: map[string]any{
			"type":        "http",
			"server":      "127.0.0.1",
			"server_port": proxyPort,
		},
	}

	var got probe.QuickResult
	var count int
	RunRealProxyURLTestBatchWithOpts(context.Background(), []Profile{p}, URLTestOptions{
		Concurrency:      2,
		Timeout:          3 * time.Second,
		Probes:           3,
		QuickMode:        probe.QuickModeCustomCF,
		ProviderEndpoint: providerSrv.URL + "/generate_204",
		Force:            true,
	}, func(qr probe.QuickResult) {
		got = qr
		count++
	})

	if count != 1 {
		t.Fatalf("expected 1 result, got %d", count)
	}
	if got.Status != probe.QuickStatusOK || got.LatencyMs < 1 || len(got.RawProbes) != 3 {
		t.Fatalf("expected OK median-of-3 URLTest via provider endpoint, got %+v", got)
	}
	if got.EndpointLabel != "owner" {
		t.Fatalf("expected owner endpoint label, got %q", got.EndpointLabel)
	}
	if hits.Load() < 3 {
		t.Fatalf("expected provider ping_endpoint hit >= 3 times, got %d", hits.Load())
	}
}

func TestQuickPingCacheInvalidationAllTriggers(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.ensureProbeEngine()

	// Import 2 synthetic profiles
	p1 := Profile{ID: "loc-1", Name: "Node 1", Protocol: "vless", Address: "192.0.2.10", Port: 443}
	p2 := Profile{ID: "loc-2", Name: "Node 2", Protocol: "vless", Address: "192.0.2.11", Port: 443}
	svc.upsertProfiles([]Profile{p1, p2})

	vpnNow := len(tunnel.DetectActiveExternalTUNAdapters()) > 0
	seedCache := func() {
		svc.urlTestCache.Set("loc-1", probe.QuickResult{
			LocationID:  "loc-1",
			Method:      probe.LayerProtocol,
			MethodLabel: "URLTest via VLESS",
			QuickMode:   string(probe.QuickModeClashUnified),
			EndpointKey: profileCacheEndpointKey(probe.QuickModeClashUnified, "", "", false, vpnNow, false),
			LatencyMs:   55,
			Status:      probe.QuickStatusOK,
			CacheSource: probe.CacheSourceLive,
			Timestamp:   time.Now(),
		})
		svc.urlTestCache.Set("loc-2", probe.QuickResult{
			LocationID:  "loc-2",
			Method:      probe.LayerProtocol,
			MethodLabel: "URLTest via VLESS",
			LatencyMs:   62,
			Status:      probe.QuickStatusOK,
			CacheSource: probe.CacheSourceLive,
			Timestamp:   time.Now(),
		})
	}

	// Verify cache hit works when Force=false
	seedCache()
	var cachedOut probe.QuickResult
	RunRealProxyURLTestBatchWithOpts(context.Background(), []Profile{p1}, URLTestOptions{
		Cache: svc.urlTestCache,
		Force: false,
	}, func(qr probe.QuickResult) {
		cachedOut = qr
	})
	if !cachedOut.FromCache || cachedOut.LatencyMs != 55 {
		t.Fatalf("expected cache hit with FromCache=true, got %+v", cachedOut)
	}

	// Trigger 1: SelectProfile invalidates that profile
	if err := svc.SelectProfile("loc-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.urlTestCache.Get("loc-1"); ok {
		t.Fatalf("SelectProfile must invalidate selected profile in urlTestCache")
	}
	if _, ok := svc.urlTestCache.Get("loc-2"); !ok {
		t.Fatalf("SelectProfile must leave unrelated profile cached")
	}

	// Trigger 2: OnNetworkChange clears ALL probe caches
	seedCache()
	_ = svc.OnNetworkChange("lte")
	if _, ok := svc.urlTestCache.Get("loc-1"); ok {
		t.Fatalf("OnNetworkChange must clear loc-1 cache")
	}
	if _, ok := svc.urlTestCache.Get("loc-2"); ok {
		t.Fatalf("OnNetworkChange must clear loc-2 cache")
	}

	// Trigger 3: DeleteProfile removes deleted profile from cache
	seedCache()
	_ = svc.DeleteProfile("loc-2")
	if _, ok := svc.urlTestCache.Get("loc-2"); ok {
		t.Fatalf("DeleteProfile must remove deleted profile from urlTestCache")
	}

	// Trigger 4: InvalidateProbeCache clears everything (Force refresh)
	seedCache()
	svc.InvalidateProbeCache()
	if _, ok := svc.urlTestCache.Get("loc-1"); ok {
		t.Fatalf("InvalidateProbeCache must clear urlTestCache")
	}
	_ = fmt.Sprintf("all 4 cache invalidation triggers verified")
}

func TestInterleaveByHostAndErrorClassification(t *testing.T) {
	in := []Profile{
		{ID: "a1", Address: "198.51.100.16", Port: 443},
		{ID: "a2", Address: "198.51.100.16", Port: 443},
		{ID: "a3", Address: "198.51.100.16", Port: 443},
		{ID: "b1", Address: "198.51.100.12", Port: 443},
		{ID: "c1", Address: "198.51.100.11", Port: 443},
	}
	out := interleaveByHost(in)
	if len(out) != 5 {
		t.Fatalf("expected 5, got %d", len(out))
	}
	// First 3 must all be distinct hosts so distinct servers stream first without bridge contention
	if out[0].Address == out[1].Address || out[1].Address == out[2].Address {
		t.Fatalf("expected distinct hosts first, got %s, %s, %s", out[0].Address, out[1].Address, out[2].Address)
	}

	if got := classifyURLTestError(errors.New("lookup cp.cloudflare.com: no such host")); got != "dns_fail" {
		t.Fatalf("expected dns_fail, got %s", got)
	}
	if got := classifyURLTestError(errors.New("v2ray-http-upgrade: unexpected status 404")); got != "unsupported_transport" {
		t.Fatalf("expected unsupported_transport, got %s", got)
	}
	if got := classifyURLTestError(context.DeadlineExceeded); got != "timeout" {
		t.Fatalf("expected timeout, got %s", got)
	}

	// Verify buildEndpointChain order (provider priority -> cloudflare -> gstatic -> trace -> ipify)
	chain := buildEndpointChain("http://probe.example.com/204")
	if len(chain) != 5 || chain[0].label != "provider" || chain[1].label != "cloudflare" || chain[2].label != "gstatic" || chain[3].label != "trace" || chain[4].label != "ipify" {
		t.Fatalf("unexpected endpoint chain: %+v", chain)
	}
}
