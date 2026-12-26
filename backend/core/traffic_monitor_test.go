package core

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"

	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

// startMockConnectProxy starts a minimal RFC 7231 HTTP CONNECT server that accepts tunnel requests
// from sing-box's "http" outbound and serves a valid HTTP/1.1 200 OK response with payloadSize bytes.
func startMockConnectProxy(t *testing.T, payloadSize int) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock connect proxy: %v", err)
	}
	payload := bytes.Repeat([]byte("V"), payloadSize)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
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
				hdr := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", len(payload))
				_, _ = conn.Write([]byte(hdr))
				_, _ = conn.Write(payload)
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
}

func TestLiveTrafficTrackerCountsBytesAndQuickRule(t *testing.T) {
	upPort, stopProxy := startMockConnectProxy(t, 16384)
	defer stopProxy()

	st := state.NewStateService()
	eng := NewSingBoxEngine(st)
	svc := NewCoreService(eng)

	cfg := RuntimeConfig{
		Profile: Profile{
			ID:       "proxy-test",
			Name:     "Proxy Test",
			Protocol: "http",
			Address:  "127.0.0.1",
			Port:     upPort,
			Outbound: map[string]any{"type": "http", "tag": "proxy", "server": "127.0.0.1", "server_port": upPort},
		},
		Mode:      "proxy",
		MixedPort: 29481,
		DNSMode:   "default",
		RuleSet:   routing.DefaultRuleSet(),
	}
	if err := eng.Start(cfg); err != nil {
		t.Fatalf("eng.Start failed: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", cfg.MixedPort))
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			DisableKeepAlives: true,
			DialContext:       (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		},
		Timeout: 5 * time.Second,
	}

	// Non-private hostname routes strictly through "proxy" outbound (not ip_is_private -> direct)
	resp, err := client.Get("http://valtis-test.example.invalid/payload")
	if err != nil {
		t.Fatalf("HTTP via sing-box proxy failed: %v", err)
	}
	n, _ := io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if n < 16384 {
		t.Fatalf("expected >=16384 bytes read, got %d", n)
	}

	time.Sleep(500 * time.Millisecond)
	snap := svc.GetTrafficSnapshot()
	if snap.TotalDownBytes < 16384 {
		t.Fatalf("expected live tracker TotalDownBytes >= 16384, got %d", snap.TotalDownBytes)
	}
	if snap.DownBps <= 0 {
		t.Fatalf("expected live DownBps > 0 after transfer, got %d", snap.DownBps)
	}
	m := svc.GetMetrics()
	if m.TotalDown < 16384 {
		t.Fatalf("expected Metrics.TotalDown >= 16384, got %d", m.TotalDown)
	}

	// Verify 1-click QuickAddRoutingRule works cleanly
	if err := svc.QuickAddRoutingRule("domain", "example.org", "direct"); err != nil {
		t.Fatalf("QuickAddRoutingRule failed: %v", err)
	}
	found := false
	for _, r := range svc.GetRoutingState().UserRules {
		if r.Value == "example.org" && r.Action == routing.ActionDirect {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("QuickAddRoutingRule did not persist example.org -> direct")
	}
}
