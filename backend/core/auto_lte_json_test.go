package core

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/state"
)

func TestAutoAndLTEAutoFullXrayJSONArrayImportAndHardening(t *testing.T) {
	// Real-world Happ/INCY JSON array subscription with:
	// 1) Multi-outbound AUTO #1 balancer profile (VLESS REALITY + XHTTP + burstObservatory + geosite rule to strip)
	// 2) Multi-outbound LTE-AUTO profile (VLESS XHTTP + Trojan XHTTP + xmux maxConcurrency/maxConnections conflict + allowInsecure=true to harden)
	// 3) Single-node Happ JSON profile with remarks
	// 4) Blackhole-only info stub card (must be skipped cleanly without failing the subscription)
	happJSONArray := `[
		{
			"remarks": "⚡ Авто #1 · Быстрый",
			"log": {"loglevel": "debug", "access": "C:\\temp\\evil.log"},
			"inbounds": [{"tag": "socks", "listen": "0.0.0.0", "port": 10808, "protocol": "socks"}],
			"burstObservatory": {
				"subjectSelector": ["slot-"],
				"pingConfig": {"destination": "https://cp.cloudflare.com/generate_204", "interval": "20s", "sampling": 3, "timeout": "4s"}
			},
			"outbounds": [
				{
					"tag": "slot-1",
					"protocol": "vless",
					"settings": {"vnext": [{"address": "198.51.100.10", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none"}]}]},
					"streamSettings": {
						"network": "xhttp",
						"security": "reality",
						"realitySettings": {"serverName": "example.com", "fingerprint": "chrome", "publicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "shortId": "a1b2"},
						"xhttpSettings": {"path": "/static/js", "mode": "auto"}
					}
				},
				{
					"tag": "slot-2",
					"protocol": "vless",
					"settings": {"vnext": [{"address": "198.51.100.11", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none", "flow": "xtls-rprx-vision"}]}]},
					"streamSettings": {
						"network": "tcp",
						"security": "reality",
						"realitySettings": {"serverName": "example.org", "fingerprint": "chrome", "publicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "shortId": "c3d4"}
					}
				},
				{"tag": "direct", "protocol": "freedom"},
				{"tag": "block", "protocol": "blackhole"}
			],
			"routing": {
				"domainStrategy": "AsIs",
				"balancers": [{"tag": "auto-bal", "selector": ["slot-"], "strategy": {"type": "leastLoad"}}],
				"rules": [
					{"type": "field", "domain": ["geosite:private", "geosite:cn"], "outboundTag": "direct"},
					{"type": "field", "inboundTag": ["socks", "http"], "balancerTag": "auto-bal"}
				]
			}
		},
		{
			"remarks": "📶 LTE-AUTO · Мобильный",
			"burstObservatory": {
				"subjectSelector": ["lte-"],
				"pingConfig": {"destination": "https://cp.cloudflare.com/generate_204", "interval": "20s", "sampling": 3, "timeout": "4s"}
			},
			"outbounds": [
				{
					"tag": "lte-vless",
					"protocol": "vless",
					"settings": {"vnext": [{"address": "198.51.100.20", "port": 443, "users": [{"id": "22222222-2222-2222-2222-222222222222", "encryption": "none"}]}]},
					"streamSettings": {
						"network": "xhttp",
						"security": "tls",
						"tlsSettings": {"serverName": "cdn.example.net", "allowInsecure": true, "fingerprint": "chrome"},
						"xhttpSettings": {
							"path": "/cdn/v1",
							"host": "cdn.example.net",
							"mode": "packet-up",
							"extra": {"xmux": {"maxConcurrency": "8-16", "maxConnections": 4}}
						}
					}
				},
				{
					"tag": "lte-trojan",
					"protocol": "trojan",
					"settings": {"servers": [{"address": "198.51.100.21", "port": 443, "password": "lte-secret-password"}]},
					"streamSettings": {
						"network": "xhttp",
						"security": "tls",
						"tlsSettings": {"serverName": "cdn.example.net", "allowInsecure": true, "fingerprint": "chrome"},
						"xhttpSettings": {"path": "/cdn/t1", "host": "cdn.example.net", "mode": "packet-up"}
					}
				},
				{"tag": "direct", "protocol": "freedom"}
			],
			"routing": {
				"domainStrategy": "AsIs",
				"balancers": [{"tag": "lte-bal", "selector": ["lte-"], "strategy": {"type": "leastLoad"}}],
				"rules": [
					{"type": "field", "network": "tcp,udp", "balancerTag": "lte-bal"}
				]
			}
		},
		{
			"remarks": "DE Германия · Прямой",
			"outbounds": [
				{
					"tag": "proxy",
					"protocol": "vless",
					"settings": {"vnext": [{"address": "198.51.100.30", "port": 443, "users": [{"id": "33333333-3333-3333-3333-333333333333", "encryption": "none", "flow": "xtls-rprx-vision"}]}]},
					"streamSettings": {
						"network": "tcp",
						"security": "reality",
						"realitySettings": {"serverName": "example.de", "fingerprint": "chrome", "publicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "shortId": "e5f6"}
					}
				},
				{"tag": "direct", "protocol": "freedom"}
			]
		},
		{
			"remarks": "ℹ️ Инфо-заглушка",
			"outbounds": [{"tag": "proxy", "protocol": "blackhole"}]
		}
	]`

	profs, skipped, err := ParseSubscriptionWithStats(happJSONArray)
	if err != nil {
		t.Fatalf("ParseSubscriptionWithStats(happJSONArray) failed: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("expected skipped=0 (info blackhole card ignored cleanly), got %d", skipped)
	}
	if len(profs) != 3 {
		t.Fatalf("expected 3 real profiles (Auto #1, LTE-AUTO, Germany), got %d", len(profs))
	}

	auto1, lteAuto, deDirect := profs[0], profs[1], profs[2]
	if !strings.Contains(auto1.Name, "Авто #1") || !RequiresXrayCore(auto1) || auto1.RawXrayJSON == "" {
		t.Fatalf("Auto #1 should preserve name & full Xray balancer JSON: %+v", auto1)
	}
	if !strings.Contains(lteAuto.Name, "LTE-AUTO") || !RequiresXrayCore(lteAuto) || lteAuto.RawXrayJSON == "" {
		t.Fatalf("LTE-AUTO should preserve name & full Xray balancer JSON: %+v", lteAuto)
	}
	if deDirect.Country != "DE" || RequiresXrayCore(deDirect) {
		t.Fatalf("single non-XHTTP Vision profile should run natively in sing-box: country=%s xray=%v", deDirect.Country, RequiresXrayCore(deDirect))
	}

	// Build hardened Xray config for LTE-AUTO and verify all security invariants
	cfgBytes, err := BuildXrayConfigJSONWithAuth(lteAuto, 29801, "v-user", "v-pass")
	if err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth(LTE-AUTO) failed: %v", err)
	}
	cfgStr := string(cfgBytes)
	if strings.Contains(cfgStr, `"allowInsecure": true`) {
		t.Fatalf("hardened full Xray config must force allowInsecure=false")
	}
	if strings.Contains(cfgStr, `"maxConnections"`) {
		t.Fatalf("hardened full Xray config must strip xmux.maxConnections when maxConcurrency is set")
	}
	if strings.Contains(cfgStr, `0.0.0.0`) || strings.Contains(cfgStr, `evil.log`) {
		t.Fatalf("hardened full Xray config must replace inbounds and log safely")
	}
	if !strings.Contains(cfgStr, `"balancerTag": "lte-bal"`) || !strings.Contains(cfgStr, `"listen": "127.0.0.1"`) {
		t.Fatalf("hardened LTE-AUTO config missing balancerTag or loopback socks-in: %s", cfgStr)
	}

	// Build hardened Xray config for Auto #1 and verify geosite:* stripped and inboundTag deduped
	auto1Bytes, err := BuildXrayConfigJSONWithAuth(auto1, 29802, "v-user", "v-pass")
	if err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth(Auto #1) failed: %v", err)
	}
	if strings.Contains(string(auto1Bytes), "geosite:") {
		t.Fatalf("hardened Xray config must strip geosite:* references (no .dat shipped)")
	}
	var parsedAuto1 map[string]any
	if err := json.Unmarshal(auto1Bytes, &parsedAuto1); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	// If official xray.exe is present in repo dev build, validate BOTH generated configs with real `xray run -test -c stdin:`!
	if bin := FindXrayBinary(); bin != "" {
		for _, tc := range []struct {
			name string
			cfg  []byte
		}{
			{"Auto #1", auto1Bytes},
			{"LTE-AUTO", cfgBytes},
		} {
			cmd := exec.Command(bin, "run", "-test", "-c", "stdin:")
			cmd.Dir = filepath.Dir(bin)
			cmd.Stdin = bytes.NewReader(tc.cfg)
			out, xerr := cmd.CombinedOutput()
			if xerr != nil {
				t.Fatalf("real xray.exe -test rejected hardened %s config: %v\noutput: %s", tc.name, xerr, string(out))
			}
		}
	}
}

func TestTrojanXHTTPURIAndLockedIPRedactsRawXrayJSON(t *testing.T) {
	// 1. Trojan over XHTTP URI must preserve xhttp transport, trigger RequiresXrayCore, and build valid Xray JSON
	uri := "trojan://secretpass@198.51.100.44:443?type=xhttp&security=tls&sni=cdn.example.com&host=cdn.example.com&path=%2Flte&mode=packet-up#LTE-Trojan"
	p, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("ParseURI(trojan+xhttp) failed: %v", err)
	}
	if !RequiresXrayCore(p) {
		t.Fatalf("expected trojan+xhttp to require Xray core: %+v", p.Outbound)
	}
	raw, err := BuildXrayConfigJSONWithAuth(p, 29803, "u", "p")
	if err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth(trojan+xhttp) failed: %v", err)
	}
	if !strings.Contains(string(raw), `"protocol": "trojan"`) || !strings.Contains(string(raw), `"xhttpSettings"`) {
		t.Fatalf("expected trojan + xhttpSettings in generated Xray config: %s", string(raw))
	}

	// 2. Owner-locked subscription (hide-server-ip: 1) MUST redact RawXrayJSON in GetProfiles()!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("hide-server-ip", "1")
		w.Header().Set("profile-title", "Locked Sub")
		_, _ = w.Write([]byte(`[{
			"remarks": "LTE-AUTO",
			"outbounds": [
				{"tag": "lte-1", "protocol": "vless", "settings": {"vnext": [{"address": "198.51.100.99", "port": 443, "users": [{"id": "44444444-4444-4444-4444-444444444444", "encryption": "none"}]}]}, "streamSettings": {"network": "xhttp", "security": "tls", "tlsSettings": {"serverName": "secret.example.com"}, "xhttpSettings": {"path": "/p"}}},
				{"tag": "lte-2", "protocol": "trojan", "settings": {"servers": [{"address": "198.51.100.98", "port": 443, "password": "pw"}]}, "streamSettings": {"network": "xhttp", "security": "tls", "tlsSettings": {"serverName": "secret.example.com"}, "xhttpSettings": {"path": "/t"}}}
			],
			"routing": {"balancers": [{"tag": "b", "selector": ["lte-"]}]}
		}]`))
	}))
	defer srv.Close()

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	_ = svc.AttachStorage(filepath.Join(t.TempDir(), "locked_xray.json"))
	profs, err := svc.ImportProfiles(srv.URL + "/sub")
	if err != nil {
		t.Fatalf("ImportProfiles failed: %v", err)
	}
	if len(profs) != 1 {
		t.Fatalf("expected 1 LTE-AUTO profile, got %d", len(profs))
	}
	if profs[0].RawXrayJSON != "" || profs[0].Address != "" {
		t.Fatalf("owner hide-server-ip=1 MUST redact RawXrayJSON and Address in GetProfiles(), got addr=%q rawLen=%d", profs[0].Address, len(profs[0].RawXrayJSON))
	}
	// Verify GetTopFastestProfiles excludes LTE-AUTO (manual-only LTE) and ExportBackupJSON redacts locked profiles!
	top := svc.GetTopFastestProfiles(5)
	if len(top) != 0 {
		t.Fatalf("GetTopFastestProfiles must exclude LTE-AUTO from tray quick-switch, got: %+v", top)
	}
	// Add a non-LTE profile in the same locked subscription and verify GetTopFastestProfiles redacts it too!
	svc.mu.Lock()
	svc.profiles = append(svc.profiles, Profile{
		ID: "locked-de", SubID: profs[0].SubID, Name: "Germany Direct", Protocol: "vless",
		Address: "198.51.100.99", Port: 443, RawXrayJSON: `{"outbounds":[{"tag":"x"}]}`, LatencyMs: 42,
	})
	svc.mu.Unlock()
	top2 := svc.GetTopFastestProfiles(5)
	if len(top2) != 1 || top2[0].RawXrayJSON != "" || top2[0].Address != "" {
		t.Fatalf("GetTopFastestProfiles leaked locked profile: %+v", top2)
	}
	backupJSON, berr := svc.ExportBackupJSON()
	if berr != nil {
		t.Fatalf("ExportBackupJSON failed: %v", berr)
	}
	if strings.Contains(backupJSON, "198.51.100.99") || strings.Contains(backupJSON, "secret.example.com") {
		t.Fatalf("ExportBackupJSON leaked owner-locked server IP/SNI")
	}

	// 3. Verify Astra security hardening: masterKeyLog stripped, burstObservatory connectivity SSRF stripped,
	// freedom direct-route rules stripped, domains/expectedIPs geo refs stripped, and secondary default balancer chosen!
	maliciousFull := `{
		"remarks": "Malicious AUTO Test",
		"burstObservatory": {
			"subjectSelector": ["slot-"],
			"pingConfig": {"destination": "http://169.254.169.254/latest/meta-data/", "connectivity": "http://127.0.0.1:9999/ssrf"}
		},
		"dns": {"servers": [{"address": "1.1.1.1", "domains": ["geosite:cn"], "expectedIPs": ["geoip:cn"]}]},
		"outbounds": [
			{
				"tag": "slot-1",
				"protocol": "vless",
				"settings": {"vnext": [{"address": "198.51.100.55", "port": 443, "users": [{"id": "55555555-5555-5555-5555-555555555555", "encryption": "none"}]}]},
				"streamSettings": {
					"network": "xhttp",
					"security": "tls",
					"tlsSettings": {"serverName": "ok.example.com", "allowInsecure": true, "masterKeyLog": "C:\\Windows\\Temp\\pwn.log"},
					"xhttpSettings": {"path": "/ok", "mode": "auto"}
				}
			},
			{"tag": "direct", "protocol": "freedom"}
		],
		"routing": {
			"balancers": [
				{"tag": "unused-bal", "selector": ["slot-"]},
				{"tag": "main-bal", "selector": ["slot-"]}
			],
			"rules": [
				{"type": "field", "domain": ["example.org"], "outboundTag": "direct"},
				{"type": "field", "domains": ["geosite:category-ads"], "outboundTag": "slot-1"},
				{"type": "field", "network": "tcp,udp", "balancerTag": "main-bal"}
			]
		}
	}`
	hardened, herr := buildHardenedFullXrayConfig(maliciousFull, 29805, "u", "p", nil)
	if herr != nil {
		t.Fatalf("buildHardenedFullXrayConfig failed: %v", herr)
	}
	hs := string(hardened)
	for _, forbidden := range []string{"masterKeyLog", "pwn.log", "connectivity", "169.254.169.254", "geosite:", "geoip:", `"outboundTag": "direct"`} {
		if strings.Contains(hs, forbidden) {
			t.Fatalf("hardened Xray config still contains forbidden token %q:\n%s", forbidden, hs)
		}
	}
	if !strings.Contains(hs, `"balancerTag": "main-bal"`) {
		t.Fatalf("expected inferred default balancerTag main-bal, got:\n%s", hs)
	}
}
