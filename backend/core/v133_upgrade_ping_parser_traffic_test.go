package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

func TestV133TolerantParserAndXrayJSON(t *testing.T) {
	// 1. Mixed raw subscription with real-world edge cases that previously caused silent drops:
	//    - XHTTP with unescaped JSON extra={...}, raw spaces & literal '%' in fragment, publicKey/shortId aliases
	//    - Hysteria2 with port-hopping range 20000-40000, salamander obfs, and user:pass auth
	//    - URI-style vmess:// (not base64 JSON)
	//    - Trojan with httpupgrade transport
	//    - HTTP proxy URI with credentials
	//    - Plus 1 intentionally malformed line to verify ParseSubscriptionWithStats skipped counter
	bundle := strings.Join([]string{
		`vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?type=xhttp&security=reality&publicKey=abcDEF123456&shortId=a1b2&sni=example.com&extra={"xPaddingBytes":"100-1000","mode":"auto"}#Auto #1 · Fast 100% EU`,
		`hy2://user:pass123@203.0.113.11:20000-40000/?sni=example.org&obfs=salamander&obfs-password=obfspw#HY2 Hopping FI`,
		`vmess://22222222-2222-2222-2222-222222222222@203.0.113.12:443?type=ws&path=/ws&sni=ws.example.com#VMess URI NL`,
		`trojan://secretpass@203.0.113.13:443?type=httpupgrade&path=/up&host=cdn.example.com&sni=cdn.example.com#Trojan Upgrade DE`,
		`http://proxyuser:proxypass@203.0.113.14:8080#HTTP Proxy PL`,
		`not-a-valid-scheme://broken`,
	}, "\n")

	profs, skipped, err := ParseSubscriptionWithStats(bundle)
	if err != nil {
		t.Fatalf("ParseSubscriptionWithStats failed: %v", err)
	}
	if len(profs) != 5 {
		t.Fatalf("expected 5 valid parsed profiles, got %d (skipped=%d)", len(profs), skipped)
	}
	if skipped != 1 {
		t.Fatalf("expected skipped=1 for malformed line, got %d", skipped)
	}

	// Verify VLESS XHTTP extra + publicKey/shortId aliases + fragment preservation
	vlessOb := profs[0].Outbound
	tlsMap, _ := vlessOb["tls"].(map[string]any)
	realMap, _ := tlsMap["reality"].(map[string]any)
	if realMap["public_key"] != "abcDEF123456" || realMap["short_id"] != "a1b2" {
		t.Fatalf("VLESS publicKey/shortId alias parse failed: %+v", realMap)
	}
	if !strings.Contains(profs[0].Name, "100%") {
		t.Fatalf("VLESS fragment with literal %% was lost: %q", profs[0].Name)
	}

	// Verify Hysteria2 port-hopping + salamander obfs + user:pass
	hy2Ob := profs[1].Outbound
	if hy2Ob["password"] != "user:pass123" {
		t.Fatalf("expected HY2 user:pass preserved, got %v", hy2Ob["password"])
	}
	if ports, ok := hy2Ob["server_ports"].([]string); !ok || len(ports) != 1 || ports[0] != "20000:40000" {
		t.Fatalf("expected HY2 server_ports=[20000:40000], got %+v", hy2Ob["server_ports"])
	}
	if obfs, ok := hy2Ob["obfs"].(map[string]any); !ok || obfs["type"] != "salamander" {
		t.Fatalf("expected HY2 salamander obfs, got %+v", hy2Ob["obfs"])
	}

	// Verify URI-style VMess, Trojan HTTPUpgrade, HTTP Proxy
	if profs[2].Protocol != "vmess" || profs[2].Port != 443 {
		t.Fatalf("URI-style VMess failed: %+v", profs[2])
	}
	if tr, ok := profs[3].Outbound["transport"].(map[string]any); !ok || tr["type"] != "httpupgrade" {
		t.Fatalf("Trojan httpupgrade transport failed: %+v", profs[3].Outbound)
	}
	if profs[4].Protocol != "http" || profs[4].Outbound["username"] != "proxyuser" {
		t.Fatalf("HTTP proxy parse failed: %+v", profs[4])
	}

	// 2. Xray-core JSON subscription (Happ / 3x-ui / Remnawave export format)
	xrayJSON := `{
		"outbounds": [
			{
				"tag": "Germany XHTTP",
				"protocol": "vless",
				"settings": {
					"vnext": [{
						"address": "203.0.113.20",
						"port": 443,
						"users": [{"id": "33333333-3333-3333-3333-333333333333", "encryption": "none"}]
					}]
				},
				"streamSettings": {
					"network": "xhttp",
					"security": "reality",
					"realitySettings": {"serverName": "example.com", "fingerprint": "chrome", "publicKey": "pubXYZ", "shortId": "ff01"},
					"xhttpSettings": {"path": "/x", "mode": "auto"}
				}
			},
			{
				"tag": "Finland Trojan",
				"protocol": "trojan",
				"settings": {
					"servers": [{"address": "203.0.113.21", "port": 443, "password": "tpw"}]
				},
				"streamSettings": {"network": "tcp", "security": "tls", "tlsSettings": {"serverName": "fi.example.com"}}
			},
			{"tag": "direct", "protocol": "freedom"},
			{"tag": "block", "protocol": "blackhole"}
		]
	}`
	xprofs, err := ParseSubscription(xrayJSON)
	if err != nil {
		t.Fatalf("Xray JSON subscription parse failed: %v", err)
	}
	if len(xprofs) != 2 {
		t.Fatalf("expected 2 proxy profiles from Xray JSON (ignoring freedom/blackhole), got %d", len(xprofs))
	}
	if xprofs[0].Protocol != "vless" || !RequiresXrayCore(xprofs[0]) {
		t.Fatalf("expected Xray VLESS+XHTTP profile to require Xray sidecar: %+v", xprofs[0])
	}
	if xprofs[1].Protocol != "trojan" || xprofs[1].Country != "FI" {
		t.Fatalf("expected Finland Trojan profile, got %+v", xprofs[1])
	}
}

func TestV133PingNoSharedHostCircuitBreakerAndSpikeRecheck(t *testing.T) {
	if DefaultURLTestTimeout < 3000*time.Millisecond || ActiveVPNURLTestTimeout < 4500*time.Millisecond {
		t.Fatalf("unexpected ping timeouts: default=%v activeVPN=%v", DefaultURLTestTimeout, ActiveVPNURLTestTimeout)
	}

	// Shared RU->EU bridge IP: 5 consecutive dead routes must NEVER trigger false timeout for remaining healthy routes
	pacer := newHostPacer(120*time.Millisecond, 450*time.Millisecond, nil)
	for i := 0; i < 5; i++ {
		pacer.recordOutcome("203.0.113.50", probe.QuickResult{Status: probe.QuickStatusTimeout})
	}
	if pacer.isDeadHost("203.0.113.50") {
		t.Fatalf("shared host circuit breaker falsely marked host dead; healthy nodes sharing a bridge IP would get false timeouts")
	}

	// 2-probe spike recheck:
	// Case A: fast recovery on probe #1 (320ms vs prev 55ms -> probe1=58ms) -> recovers immediately in 1 probe
	settings := probe.DefaultSettings()
	settings.SpikeAction = probe.SpikeActionRecheck
	settings.SpikeDeltaMs = 80
	settings.SpikeRatio = 2.0
	opts := URLTestOptions{Timeout: time.Second, SpikeSettings: settings}

	spike := probe.QuickResult{LocationID: "loc-1", Status: probe.QuickStatusOK, LatencyMs: 320, RawProbes: []int{320}}
	calls := 0
	out := applySpikePolicy(context.Background(), spike, 55, opts, func(ctx context.Context) (int, bool) {
		calls++
		return 58, true
	})
	if calls != 1 || !out.SpikeDetected || !out.SpikeRechecked || !out.SpikeRecovered || out.LatencyMs != 58 {
		t.Fatalf("expected fast 1-probe recovery to 58ms, got calls=%d res=%+v", calls, out)
	}

	// Case B: probe #1 still elevated (260ms), probe #2 drops back to 61ms -> takes min(260, 61) = 61ms and recovers!
	calls = 0
	out2 := applySpikePolicy(context.Background(), spike, 55, opts, func(ctx context.Context) (int, bool) {
		calls++
		if calls == 1 {
			return 260, true
		}
		return 61, true
	})
	if calls != 2 || !out2.SpikeDetected || !out2.SpikeRechecked || !out2.SpikeRecovered || out2.LatencyMs != 61 {
		t.Fatalf("expected 2-probe confirmation recovery to 61ms, got calls=%d res=%+v", calls, out2)
	}

	// Case C: sustained spike (probe1=310ms, probe2=330ms) -> confirmed spike with min(310,330)=310ms
	calls = 0
	out3 := applySpikePolicy(context.Background(), spike, 55, opts, func(ctx context.Context) (int, bool) {
		calls++
		if calls == 1 {
			return 310, true
		}
		return 330, true
	})
	if calls != 2 || !out3.SpikeDetected || !out3.SpikeRechecked || out3.SpikeRecovered || out3.LatencyMs != 310 {
		t.Fatalf("expected confirmed sustained spike at 310ms, got calls=%d res=%+v", calls, out3)
	}
}

func TestV133ProxyOnlyTrafficAndPerLocationPersistence(t *testing.T) {
	// Upstream mock CONNECT proxy representing the VPN server outbound ("proxy"): returns 24 KB
	proxyPort, stopProxy := startMockConnectProxy(t, 24576)
	defer stopProxy()

	// Local direct endpoint representing RU-bank/LAN bypass ("direct"): returns 32 KB
	directEcho := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 32768))
	}))
	defer directEcho.Close()

	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "valtis_next_data.json")

	st := state.NewStateService()
	eng := NewSingBoxEngine(st)
	svc := NewCoreService(eng)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	directPort := directEcho.Listener.Addr().(*net.TCPAddr).Port

	prof := Profile{
		ID:       "loc-eu-1",
		Name:     "EU Test Node",
		Protocol: "http",
		Address:  "127.0.0.1",
		Port:     proxyPort,
		Outbound: map[string]any{"type": "http", "tag": "proxy", "server": "127.0.0.1", "server_port": proxyPort},
	}
	svc.mu.Lock()
	svc.profiles = []Profile{prof}
	svc.activeProfileID = prof.ID
	svc.mu.Unlock()

	cfg := RuntimeConfig{
		Profile:   prof,
		Mode:      "proxy",
		MixedPort: 29489,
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

	// 1. Request to non-private domain hits "proxy" outbound (24 KB VPN traffic)
	resp1, err := client.Get("http://vpn-tunnel.example.invalid/vpn")
	if err != nil {
		t.Fatalf("proxy request failed: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp1.Body)
	_ = resp1.Body.Close()

	// 2. Request to private IP 127.0.0.1:<directPort> hits "direct" outbound (32 KB bypass traffic)
	resp2, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/direct", directPort))
	if err != nil {
		t.Fatalf("direct request failed: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp2.Body)
	_ = resp2.Body.Close()

	time.Sleep(450 * time.Millisecond)
	snap := svc.GetTrafficSnapshot()
	if snap.TotalDownBytes < 24576 {
		t.Fatalf("expected proxy-only TotalDownBytes >= 24576, got %d", snap.TotalDownBytes)
	}
	if snap.DirectDownBytes < 32768 {
		t.Fatalf("expected DirectDownBytes >= 32768, got %d", snap.DirectDownBytes)
	}
	if snap.TotalDownBytes >= 24576+32768 {
		t.Fatalf("direct bypass traffic leaked into VPN TotalDownBytes! proxy=%d direct=%d", snap.TotalDownBytes, snap.DirectDownBytes)
	}

	// Flush and verify per-location traffic persisted across simulated MSI upgrade restart
	_ = svc.sampleAndAccumulateTraffic(true)
	locStat := svc.GetLocationTraffic(prof.ID)
	if locStat.DownloadBytes < 24576 || locStat.DownloadBytes >= 24576+32768 {
		t.Fatalf("expected PerLocation[%s].DownloadBytes in [24576, 57344), got %d", prof.ID, locStat.DownloadBytes)
	}

	// Simulate fresh ValtisNext.exe launch after MSI upgrade reading the exact same storage file
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reloaded AttachStorage after upgrade failed: %v", err)
	}
	locStat2 := svc2.GetLocationTraffic(prof.ID)
	if locStat2.DownloadBytes != locStat.DownloadBytes {
		t.Fatalf("per-location traffic did not survive upgrade restart: before=%d after=%d", locStat.DownloadBytes, locStat2.DownloadBytes)
	}
}

func TestV133MSIUpgradeWxsAndBranding(t *testing.T) {
	wxsPath := filepath.Join("..", "..", "build", "windows", "msi", "Product.wxs")
	wxsBytes, err := os.ReadFile(wxsPath)
	if err != nil {
		t.Fatalf("read Product.wxs: %v", err)
	}
	wxs := string(wxsBytes)
	for _, want := range []string{
		`Name="VALTIS"`,
		`UpgradeCode="8C9B742E-5A3D-4F18-9A14-4F7C51B20E91"`,
		`AllowSameVersionUpgrades="yes"`,
		`RegistrySearch Id="FindExistingInstallPath"`,
		`Name="InstalledPath"`,
	} {
		if !strings.Contains(wxs, want) {
			t.Fatalf("Product.wxs missing required in-place upgrade directive %q", want)
		}
	}
	if strings.Contains(wxs, `Name="VALTIS 1.1"`) {
		t.Fatalf("Product.wxs still contains stale brand 'VALTIS 1.1'")
	}

	mainBytes, err := os.ReadFile(filepath.Join("..", "..", "main.go"))
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	if strings.Contains(string(mainBytes), `+ " 1.1"`) {
		t.Fatalf("main.go still hardcodes '+ \" 1.1\"' in OS window title")
	}
}
