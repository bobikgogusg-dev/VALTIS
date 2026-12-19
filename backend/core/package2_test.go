package core

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"

	"valtis-next/backend/hwid"
)

func TestRequiresXrayCoreAndConfigGeneration(t *testing.T) {
	xhttpURI := `vless://11111111-2222-3333-4444-555555555555@198.51.100.101:443?encryption=mlkem768x25519plus.native.0rtt.examplekey&type=xhttp&path=%2Fapi%2Fv2%2Fupload&host=cdn.example.com&mode=packet-up&security=tls&sni=cdn.example.com&fp=firefox&alpn=h2,http/1.1#Sweden%20XHTTP`
	p, err := ParseURI(xhttpURI)
	if err != nil {
		t.Fatalf("ParseURI xhttp failed: %v", err)
	}
	if !RequiresXrayCore(p) {
		t.Fatalf("expected RequiresXrayCore=true for XHTTP+ML-KEM profile")
	}
	cfgBytes, err := BuildXrayConfigJSON(p, 29001)
	if err != nil {
		t.Fatalf("BuildXrayConfigJSON failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(cfgBytes, &doc); err != nil {
		t.Fatalf("invalid xray json: %v", err)
	}
	txt := string(cfgBytes)
	if !strings.Contains(txt, `"xhttpSettings"`) || !strings.Contains(txt, `"mlkem768x25519plus.native.0rtt.examplekey"`) {
		t.Fatalf("xray json missing xhttpSettings or encryption: %s", txt)
	}

	// Regular VLESS+Reality with encryption=none must stay on native sing-box (not Xray)
	stdURI := `vless://11111111-2222-3333-4444-555555555555@198.51.100.103:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=example.com&fp=chrome&pbk=abc123&sid=deadbeef&type=tcp#Standard%20Reality`
	stdP, err := ParseURI(stdURI)
	if err != nil {
		t.Fatalf("ParseURI std failed: %v", err)
	}
	if RequiresXrayCore(stdP) {
		t.Fatalf("standard VLESS+Reality profile should NOT require Xray sidecar")
	}

	// Verify XrayBypassHost generates loop-safe sing-box TUN config passing strict ParseSingBoxOptions
	rawSB, err := BuildSingBoxJSON(RuntimeConfig{
		Profile: Profile{
			Name:     p.Name,
			Protocol: "vless",
			Address:  "198.51.100.101",
			Port:     443,
			Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 29001},
		},
		Mode:           "tun",
		MixedPort:      20808,
		DNSMode:        "default",
		XrayBypassHost: "198.51.100.101",
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON with XrayBypassHost failed: %v", err)
	}
	if _, err := ParseSingBoxOptions(context.Background(), rawSB); err != nil {
		t.Fatalf("ParseSingBoxOptions rejected Xray TUN chain config: %v", err)
	}
	if !strings.Contains(string(rawSB), `"route_exclude_address"`) || !strings.Contains(string(rawSB), `"198.51.100.101/32"`) || !strings.Contains(string(rawSB), `"xray.exe"`) {
		t.Fatalf("expected TUN route_exclude_address and xray.exe bypass in config: %s", string(rawSB))
	}
}

func TestEncryptedSubscriptionURIAndHWIDLock(t *testing.T) {
	target := "https://sub.example.com/v1/token123"
	localHWID := hwid.Get().HWID

	enc, err := EncryptSubscriptionURI(target, localHWID, "VIP Sub")
	if err != nil {
		t.Fatalf("EncryptSubscriptionURI failed: %v", err)
	}
	if !strings.HasPrefix(enc, "valtis://crypt/") {
		t.Fatalf("unexpected prefix: %s", enc)
	}
	got, err := UnwrapInput(enc)
	if err != nil {
		t.Fatalf("UnwrapInput valid hwid failed: %v", err)
	}
	if got != target {
		t.Fatalf("expected %q, got %q", target, got)
	}

	// Mismatched HWID must be rejected cleanly
	locked, err := EncryptSubscriptionURI(target, "DIFFERENT-DEVICE-HWID-9999", "Locked")
	if err != nil {
		t.Fatalf("EncryptSubscriptionURI locked failed: %v", err)
	}
	if _, err := UnwrapInput(locked); err == nil {
		t.Fatalf("expected HWID mismatch error")
	}

	// Tampered ciphertext must fail GCM authentication
	tampered := enc[:len(enc)-2] + "AA"
	if _, err := DecryptSubscriptionURI(tampered); err == nil {
		t.Fatalf("expected GCM auth error on tampered link")
	}
}

func TestUniversalParserWireGuardAmneziaAndClashYAML(t *testing.T) {
	// 1. Plain WireGuard URI + sing-box 1.14 ParseSingBoxOptions validation
	wgURI := "wireguard://YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE=@198.51.100.10:51820?publickey=YmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmI=&address=10.7.0.2/32&mtu=1280&reserved=1,2,3#Germany%20WG"
	wgProf, err := ParseURI(wgURI)
	if err != nil {
		t.Fatalf("ParseURI wireguard failed: %v", err)
	}
	if wgProf.Protocol != "wireguard" || wgProf.Country != "DE" {
		t.Fatalf("unexpected wg profile: %+v", wgProf)
	}
	sbWG, err := BuildSingBoxJSON(RuntimeConfig{Profile: wgProf, Mode: "mixed", MixedPort: 20810, DNSMode: "default"})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON wireguard failed: %v", err)
	}
	if _, err := ParseSingBoxOptions(context.Background(), sbWG); err != nil {
		t.Fatalf("sing-box 1.14 rejected WireGuard endpoint config: %v\n%s", err, string(sbWG))
	}

	// 2. AmneziaWG URI with jc/jmin/h1
	awgURI := "wg://YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE=@198.51.100.11:51820?publickey=YmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmI=&jc=4&jmin=40&jmax=70&h1=12345#Finland"
	awgProf, err := ParseURI(awgURI)
	if err != nil {
		t.Fatalf("ParseURI amneziawg failed: %v", err)
	}
	if awgProf.Protocol != "amneziawg" {
		t.Fatalf("expected amneziawg protocol, got %s", awgProf.Protocol)
	}

	// 3. AmneziaVPN vpn:// qCompress zlib container
	innerCfg := `{"hostName":"198.51.100.12","port":44321,"client_priv_key":"YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE=","server_pub_key":"YmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmI=","client_ip":"10.8.1.5"}`
	outerObj := map[string]any{
		"hostName":    "198.51.100.12",
		"description": "Netherlands AWG",
		"containers": []map[string]any{
			{"awg": map[string]any{"last_config": innerCfg}},
		},
	}
	rawOuter, _ := json.Marshal(outerObj)
	var zbuf bytes.Buffer
	var lenHdr [4]byte
	binary.BigEndian.PutUint32(lenHdr[:], uint32(len(rawOuter)))
	zbuf.Write(lenHdr[:])
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(rawOuter)
	_ = zw.Close()
	vpnURI := "vpn://" + base64.RawURLEncoding.EncodeToString(zbuf.Bytes())
	vpnProf, err := ParseURI(vpnURI)
	if err != nil {
		t.Fatalf("ParseURI vpn:// failed: %v", err)
	}
	if vpnProf.Protocol != "amneziawg" || vpnProf.Port != 44321 || vpnProf.Country != "NL" {
		t.Fatalf("unexpected vpn:// profile: %+v", vpnProf)
	}

	// 4. Clash / Mihomo YAML subscription
	clashYAML := `
proxies:
  - name: "Poland Reality"
    type: vless
    server: 198.51.100.20
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    servername: example.com
    client-fingerprint: chrome
    reality-opts:
      public-key: pubkey123
      short-id: abcd
  - name: "Sweden HY2"
    type: hysteria2
    server: 198.51.100.21
    port: 8443
    password: secret
    sni: hy2.example.com
  - name: "Germany WG"
    type: wireguard
    server: 198.51.100.22
    port: 51820
    ip: 10.0.0.5
    private-key: YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE=
    public-key: YmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmJiYmI=
`
	profs, err := ParseSubscription(clashYAML)
	if err != nil {
		t.Fatalf("ParseSubscription Clash YAML failed: %v", err)
	}
	if len(profs) != 3 {
		t.Fatalf("expected 3 Clash YAML profiles, got %d", len(profs))
	}
	for _, p := range profs {
		sb, err := BuildSingBoxJSON(RuntimeConfig{Profile: p, Mode: "mixed", MixedPort: 20811, DNSMode: "default"})
		if err != nil {
			t.Fatalf("BuildSingBoxJSON(%s) failed: %v", p.Name, err)
		}
		if _, err := ParseSingBoxOptions(context.Background(), sb); err != nil {
			t.Fatalf("ParseSingBoxOptions(%s) failed: %v", p.Name, err)
		}
	}
}

func TestQRCodeGenerateAndScanRoundtrip(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	svc := NewCoreService(nil)
	sampleURI := "vless://11111111-2222-3333-4444-555555555555@198.51.100.55:443?encryption=none&security=tls&sni=qr.example.com#Finland%20QR"
	dataURL, err := GenerateQRDataURL(sampleURI)
	if err != nil {
		t.Fatalf("GenerateQRDataURL failed: %v", err)
	}
	if !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected QR data url prefix")
	}
	res, err := svc.ScanQRFromBase64Image(dataURL)
	if err != nil {
		t.Fatalf("ScanQRFromBase64Image failed: %v", err)
	}
	if res.Payload != sampleURI || res.ImportedCount < 1 {
		t.Fatalf("unexpected QR scan result: %+v", res)
	}
}
