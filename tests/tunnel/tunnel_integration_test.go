package tunneltest

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/core"
	"valtis-next/backend/provider"
	"valtis-next/backend/routing"
	"valtis-next/backend/tunnel"
)

func reserveFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func httpGetViaSOCKS5(t *testing.T, socksAddr, targetURL string) string {
	t.Helper()
	u, err := url.Parse(targetURL)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Hostname()
	portNum, _ := strconv.Atoi(u.Port())

	conn, err := net.DialTimeout("tcp", socksAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial socks5 %s: %v", socksAddr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	// RFC 1928 Greeting: VER=5, NMETHODS=1, NO AUTH (0x00)
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		t.Fatal(err)
	}
	resp := make([]byte, 2)
	if _, err := io.ReadFull(conn, resp); err != nil || resp[0] != 0x05 || resp[1] != 0x00 {
		t.Fatalf("socks5 auth handshake failed: %v %x", err, resp)
	}

	// RFC 1928 CONNECT request (IPv4)
	ip := net.ParseIP(host).To4()
	if ip == nil {
		t.Fatalf("expected IPv4 test target, got %q", host)
	}
	req := []byte{0x05, 0x01, 0x00, 0x01, ip[0], ip[1], ip[2], ip[3], byte(portNum >> 8), byte(portNum & 0xff)}
	if _, err := conn.Write(req); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 10)
	if _, err := io.ReadFull(conn, reply); err != nil || reply[1] != 0x00 {
		t.Fatalf("socks5 connect failed: %v %x", err, reply)
	}

	// Send plain HTTP GET through SOCKS5 tunnel
	httpReq := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", u.Host)
	if _, err := conn.Write([]byte(httpReq)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	httpResp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read HTTP over SOCKS5: %v", err)
	}
	defer httpResp.Body.Close()
	body, _ := io.ReadAll(httpResp.Body)
	return string(body)
}

func httpGetViaHTTPProxy(t *testing.T, proxyAddr, targetURL string) string {
	t.Helper()
	pURL, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(pURL),
		},
	}
	resp, err := client.Get(targetURL)
	if err != nil {
		t.Fatalf("HTTP GET via proxy %s failed: %v", proxyAddr, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

func directTestProfile() core.Profile {
	return core.Profile{
		ID:       "direct-test",
		Name:     "Local Integration Direct",
		Protocol: "direct",
		Address:  "127.0.0.1",
		Port:     80,
		Outbound: map[string]any{"type": "direct"},
	}
}

func TestLiveSingBoxSOCKS5HTTPAndMixedModes(t *testing.T) {
	// Live local HTTP target server
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("VALTIS_TUNNEL_OK"))
	}))
	defer targetSrv.Close()

	// 1. Live SOCKS5 inbound through real embedded sing-box
	socksPort := reserveFreePort(t)
	sCfg := tunnel.DefaultConfig()
	sCfg.Mode = tunnel.ModeSOCKS5
	sCfg.SOCKS5Port = socksPort
	sInb := tunnel.BuildSingBoxInbounds(sCfg, false)

	inst, cancel, err := core.NewSingBoxInstance(context.Background(), core.RuntimeConfig{
		Profile:  directTestProfile(),
		Mode:     string(tunnel.ModeSOCKS5),
		DNSMode:  "default",
		Inbounds: sInb,
		RuleSet:  routing.RuleSet{Default: routing.ActionProxy},
	})
	if err != nil {
		t.Fatalf("NewSingBoxInstance SOCKS5 failed: %v", err)
	}
	if err := inst.Start(); err != nil {
		cancel()
		t.Fatalf("sing-box SOCKS5 Start failed: %v", err)
	}
	gotSocks := httpGetViaSOCKS5(t, fmt.Sprintf("127.0.0.1:%d", socksPort), targetSrv.URL)
	_ = inst.Close()
	cancel()
	if !strings.Contains(gotSocks, "VALTIS_TUNNEL_OK") {
		t.Fatalf("unexpected SOCKS5 response: %q", gotSocks)
	}

	// 2. Live HTTP proxy inbound through real embedded sing-box
	httpPort := reserveFreePort(t)
	hCfg := tunnel.DefaultConfig()
	hCfg.Mode = tunnel.ModeHTTP
	hCfg.HTTPPort = httpPort
	hInb := tunnel.BuildSingBoxInbounds(hCfg, false)

	instH, cancelH, err := core.NewSingBoxInstance(context.Background(), core.RuntimeConfig{
		Profile:  directTestProfile(),
		Mode:     string(tunnel.ModeHTTP),
		DNSMode:  "default",
		Inbounds: hInb,
		RuleSet:  routing.RuleSet{Default: routing.ActionProxy},
	})
	if err != nil {
		t.Fatalf("NewSingBoxInstance HTTP failed: %v", err)
	}
	if err := instH.Start(); err != nil {
		cancelH()
		t.Fatalf("sing-box HTTP Start failed: %v", err)
	}
	gotHTTP := httpGetViaHTTPProxy(t, fmt.Sprintf("127.0.0.1:%d", httpPort), targetSrv.URL)
	_ = instH.Close()
	cancelH()
	if !strings.Contains(gotHTTP, "VALTIS_TUNNEL_OK") {
		t.Fatalf("unexpected HTTP proxy response: %q", gotHTTP)
	}

	// 3. Live Mixed mode: SOCKS5 + HTTP simultaneously inside one sing-box instance
	mSocksPort := reserveFreePort(t)
	mHTTPPort := reserveFreePort(t)
	mCfg := tunnel.DefaultConfig()
	mCfg.Mode = tunnel.ModeMixed
	mCfg.SOCKS5Port = mSocksPort
	mCfg.HTTPPort = mHTTPPort
	mCfg.Mixed = tunnel.MixedOptions{EnableTUN: false, EnableSOCKS5: true, EnableHTTP: true}
	mInb := tunnel.BuildSingBoxInbounds(mCfg, false)

	instM, cancelM, err := core.NewSingBoxInstance(context.Background(), core.RuntimeConfig{
		Profile:  directTestProfile(),
		Mode:     string(tunnel.ModeMixed),
		DNSMode:  "default",
		Inbounds: mInb,
		RuleSet:  routing.RuleSet{Default: routing.ActionProxy},
	})
	if err != nil {
		t.Fatalf("NewSingBoxInstance Mixed failed: %v", err)
	}
	if err := instM.Start(); err != nil {
		cancelM()
		t.Fatalf("sing-box Mixed Start failed: %v", err)
	}
	defer func() {
		_ = instM.Close()
		cancelM()
	}()

	gotM1 := httpGetViaSOCKS5(t, fmt.Sprintf("127.0.0.1:%d", mSocksPort), targetSrv.URL)
	gotM2 := httpGetViaHTTPProxy(t, fmt.Sprintf("127.0.0.1:%d", mHTTPPort), targetSrv.URL)
	if !strings.Contains(gotM1, "VALTIS_TUNNEL_OK") || !strings.Contains(gotM2, "VALTIS_TUNNEL_OK") {
		t.Fatalf("Mixed multi-inbound live traffic failed: socks=%q http=%q", gotM1, gotM2)
	}
}

func TestProviderRemoteConfigEnforcesTunnelModes(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rc := provider.RemoteConfig{
		Version:            1,
		ProviderID:         "corp-vpn",
		Brand:              provider.BrandConfig{Name: "CorpVPN"},
		AllowedTunnelModes: []string{"socks5", "http"},
		DefaultTunnelMode:  "socks5",
	}
	if err := provider.SignConfig(priv, &rc); err != nil {
		t.Fatal(err)
	}
	rawJSON, _ := json.Marshal(rc)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(rawJSON)
	}))
	defer srv.Close()

	svc := core.NewCoreService(core.NewSingBoxEngine(nil))
	if err := svc.AttachStorage(t.TempDir() + "/valtis.json"); err != nil && !strings.Contains(err.Error(), "cannot find") && !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("AttachStorage: %v", err)
	}
	// Plaintext http:// and unauthorized loopback must be rejected by default production policy
	if _, err := svc.LoadProviderConfigURL("http://example.com/provider.json", rc.PublicKey); err == nil {
		t.Fatal("expected plaintext http:// provider config URL to be rejected")
	}
	if _, err := svc.LoadProviderConfigURL(srv.URL, rc.PublicKey); err == nil {
		t.Fatal("expected default provider manager to reject loopback SSRF URL")
	}
	core.EnableTestProviderLoopbackTLS(svc, srv.Client())
	if _, err := svc.LoadProviderConfigURL(srv.URL, rc.PublicKey); err != nil {
		t.Fatalf("LoadProviderConfigURL: %v", err)
	}

	st := svc.GetTunnelStatus()
	if st.Config.Mode != tunnel.ModeSOCKS5 || len(st.AllowedModes) != 2 {
		t.Fatalf("expected provider default SOCKS5 & 2 allowed modes, got %+v", st)
	}
	if _, err := svc.SetTunnelMode("tun"); err == nil {
		t.Fatal("expected provider override to block TUN mode")
	}
	st2, err := svc.SetTunnelMode("http")
	if err != nil || st2.Config.Mode != tunnel.ModeHTTP {
		t.Fatalf("expected allowed HTTP mode to succeed, got %+v err=%v", st2, err)
	}
}
