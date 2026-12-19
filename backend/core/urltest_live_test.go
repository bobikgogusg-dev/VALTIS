package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"valtis-next/backend/probe"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestLiveCanvasProxySampleIfPresent(t *testing.T) {
	if os.Getenv("VALTIS_RUN_LIVE_SUB_CHECK") != "1" {
		t.Skip("set VALTIS_RUN_LIVE_SUB_CHECK=1 to run live local subscription check")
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

	// Sample 12 diverse profiles across the subscription (every ~10th profile)
	step := len(d.Profiles) / 12
	if step < 1 {
		step = 1
	}
	var sample []Profile
	for i := 0; i < len(d.Profiles) && len(sample) < 12; i += step {
		sample = append(sample, d.Profiles[i])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var okCount, failCount int
	var firstWorking Profile
	RunRealProxyURLTestBatch(ctx, sample, 12, 4500*time.Millisecond, func(qr probe.QuickResult) {
		if qr.Status == probe.QuickStatusOK {
			okCount++
			if firstWorking.ID == "" {
				for _, p := range sample {
					if p.ID == qr.LocationID {
						firstWorking = p
						break
					}
				}
			}
			t.Logf("LIVE_OK   %4dms  %-35s", qr.LatencyMs, qr.Name)
		} else {
			failCount++
			t.Logf("LIVE_FAIL %-18s  %-35s", qr.ErrorCode, qr.Name)
		}
	})
	t.Logf("LIVE_SUMMARY: sample=%d ok=%d fail=%d", len(sample), okCount, failCount)

	// Prove real unprivileged VPN connect + real internet HTTP & HTTPS through CoreService.StartProfile
	// WITH FULL Smart RoutingEngine + DoH DNSManager (identical to desktop GUI)!
	if firstWorking.ID != "" {
		ln1, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		freeSocksPort := ln1.Addr().(*net.TCPAddr).Port
		_ = ln1.Close()

		ln2, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		freeHTTPPort := ln2.Addr().(*net.TCPAddr).Port
		_ = ln2.Close()

		svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
		_ = svc.AttachStorage(filepath.Join(t.TempDir(), "test_valtis.json"))
		svc.mu.Lock()
		svc.profiles = []Profile{firstWorking}
		svc.mu.Unlock()

		tCfg := tunnel.DefaultConfig()
		tCfg.Mode = tunnel.ModeMixed
		tCfg.SOCKS5Port = freeSocksPort
		tCfg.HTTPPort = freeHTTPPort
		tCfg.Mixed = tunnel.MixedOptions{
			EnableTUN:         false,
			EnableSOCKS5:      true,
			EnableHTTP:        true,
			EnableSystemProxy: false, // don't mutate host WinINET in test
		}
		if _, err := svc.UpdateTunnelConfig(tCfg); err != nil {
			t.Fatalf("UpdateTunnelConfig: %v", err)
		}

		m, err := svc.StartProfile(firstWorking.ID)
		if err != nil {
			t.Fatalf("REAL StartProfile(%s) FAILED: %v", firstWorking.Name, err)
		}
		defer svc.Stop()
		if m.State != state.StateConnected {
			t.Fatalf("expected CONNECTED, got %s", m.State)
		}

		pURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", freeHTTPPort))
		client := &http.Client{
			Timeout:   10 * time.Second,
			Transport: &http.Transport{Proxy: http.ProxyURL(pURL)},
		}
		for _, target := range []string{"http://cp.cloudflare.com/generate_204", "https://www.google.com/generate_204", "https://api.ipify.org"} {
			start := time.Now()
			resp, err := client.Get(target)
			if err != nil {
				t.Fatalf("LIVE VPN %s FAILED: %v", target, err)
			}
			_ = resp.Body.Close()
			t.Logf("LIVE_VPN_OK target=%s status=%d elapsed=%dms", target, resp.StatusCode, time.Since(start).Milliseconds())
		}
	}
}
