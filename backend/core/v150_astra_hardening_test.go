package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/custom"
	"valtis-next/backend/probe"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestAstraP0_XrayCrashKeepsKillSwitchArmedUntilExplicitStop(t *testing.T) {
	eng := NewSingBoxEngine(state.NewStateService())
	idleCalls := 0
	eng.AddStateHook(func(st state.ConnectionState, cfg RuntimeConfig) error {
		if st == state.StateIdle {
			idleCalls++
		}
		return nil
	})

	sc := &XraySidecar{}
	eng.mu.Lock()
	eng.xraySidecar = sc
	eng.lastCfg = RuntimeConfig{KillSwitch: true}
	eng.mu.Unlock()

	eng.handleXrayUnexpectedExit(sc, "simulated crash")
	if idleCalls != 0 {
		t.Fatalf("unexpected Xray exit with KillSwitch=true MUST NOT fire StateIdle hook (got %d calls)", idleCalls)
	}

	// Explicit user Disconnect MUST fire StateIdle hook to disarm WFP cleanly.
	if err := eng.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if idleCalls != 1 {
		t.Fatalf("explicit Stop MUST fire StateIdle hook once, got %d", idleCalls)
	}
}

func TestAstraP1_BalancerFirstBroadRuleWinsAndHTTPGstaticObservatoryPreserved(t *testing.T) {
	raw := `{
		"remarks": "Auto #1 WiFi",
		"burstObservatory": {
			"subjectSelector": ["wifi-"],
			"pingConfig": {
				"destination": "http://www.gstatic.com/generate_204",
				"connectivity": "http://127.0.0.1:9999/ssrf",
				"interval": "30s"
			}
		},
		"outbounds": [
			{"tag": "wifi-de", "protocol": "vless", "settings": {"vnext": [{"address": "198.51.100.10", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none"}]}]}, "streamSettings": {"network": "xhttp", "security": "reality", "realitySettings": {"serverName": "example.com", "publicKey": "abc", "shortId": "01"}}},
			{"tag": "wifi-nl", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.20", "port": 443, "users": [{"id": "22222222-2222-2222-2222-222222222222", "encryption": "none"}]}]}, "streamSettings": {"network": "xhttp", "security": "reality", "realitySettings": {"serverName": "example.com", "publicKey": "abc", "shortId": "02"}}},
			{"tag": "lte-only", "protocol": "vless", "settings": {"vnext": [{"address": "192.0.2.30", "port": 443, "users": [{"id": "33333333-3333-3333-3333-333333333333", "encryption": "none"}]}]}, "streamSettings": {"network": "xhttp", "security": "tls", "tlsSettings": {"serverName": "lte.example.com"}}}
		],
		"routing": {
			"balancers": [
				{"tag": "lte-bal", "selector": ["lte-"]},
				{"tag": "wifi-bal", "selector": ["wifi-"]}
			],
			"rules": [
				{"type": "field", "inboundTag": ["tun-in"], "network": "tcp,udp", "balancerTag": "wifi-bal"},
				{"type": "field", "port": "8443", "balancerTag": "lte-bal"}
			]
		}
	}`
	profs, err := ParseSubscription(raw)
	if err != nil || len(profs) != 1 {
		t.Fatalf("ParseSubscription failed: len=%d err=%v", len(profs), err)
	}
	hosts := ExtractXrayOutboundHosts(profs[0])
	if len(hosts) != 3 {
		t.Fatalf("expected all 3 outbound hosts extracted for TUN/WFP bypass, got %v", hosts)
	}

	built, err := BuildXrayConfigJSONWithAuth(profs[0], 29111, "u", "p")
	if err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(built, &doc); err != nil {
		t.Fatalf("invalid generated json: %v", err)
	}
	bo := doc["burstObservatory"].(map[string]any)
	pc := bo["pingConfig"].(map[string]any)
	if pc["destination"] != "http://www.gstatic.com/generate_204" {
		t.Fatalf("expected provider http gstatic observatory destination preserved, got %v", pc["destination"])
	}
	if _, hasConn := pc["connectivity"]; hasConn {
		t.Fatalf("expected SSRF connectivity field stripped")
	}
	rt := doc["routing"].(map[string]any)
	rules := rt["rules"].([]any)
	lastRule := rules[len(rules)-1].(map[string]any)
	if lastRule["balancerTag"] != "wifi-bal" {
		t.Fatalf("expected catch-all balancerTag=wifi-bal (NOT overwritten by later port-restricted lte-bal!), got %v", lastRule["balancerTag"])
	}

	// Verify multi-outbound TUN route_exclude_address contains ALL 3 IPs!
	sbRaw, err := BuildSingBoxJSON(RuntimeConfig{
		Profile:         Profile{Name: profs[0].Name, Protocol: "vless", Address: "198.51.100.10", Port: 443, Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 29111}},
		Mode:            "tun",
		XrayBypassHost:  "198.51.100.10",
		XrayBypassHosts: hosts,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON failed: %v", err)
	}
	sbStr := string(sbRaw)
	for _, want := range []string{"198.51.100.10/32", "203.0.113.20/32", "192.0.2.30/32"} {
		if !strings.Contains(sbStr, want) {
			t.Fatalf("expected multi-outbound TUN bypass %s in sing-box config", want)
		}
	}
}

func TestAstraP1_FailedProxyTCPFallbackNeverMarkedWorking(t *testing.T) {
	orch := probe.NewOrchestrator(probe.DefaultSettings())
	res := orch.RecordQuickResult(probe.QuickResult{
		LocationID:    "loc-1",
		Name:          "Node 1",
		Protocol:      "vless",
		Target:        "198.51.100.5",
		Method:        probe.LayerProtocol,
		Status:        probe.QuickStatusTimeout,
		TCPFallbackOK: true,
		LatencyMs:     -1,
		ErrorCode:     "timeout",
		Timestamp:     time.Now(),
	})
	if res.ProtocolWorking || res.LocationAlive {
		t.Fatalf("failed proxy with bare TCP fallback MUST NEVER be marked ProtocolWorking/LocationAlive: %+v", res)
	}
	if res.QuickStatus == probe.QuickStatusDegraded || res.QuickStatus == probe.QuickStatusOK {
		t.Fatalf("failed proxy MUST NOT be upgraded to OK/Degraded: got %s", res.QuickStatus)
	}
}

func TestAstraP1_LANAuthRequiredAndDPAPIProtectsStores(t *testing.T) {
	cfg := tunnel.DefaultConfig()
	cfg.AllowLAN = true
	cfg.Username = ""
	cfg.Password = ""
	if err := cfg.NormalizeAndValidate(); err == nil {
		t.Fatal("expected AllowLAN without username/password to fail validation")
	}

	dir := t.TempDir()
	cs := custom.NewStore(dir)
	if err := cs.ArchiveDeleted([]custom.DeletedLocation{{
		ID:          "d1",
		Name:        "Secret Node",
		Protocol:    "vless",
		Address:     "198.51.100.99",
		Port:        443,
		RawURI:      "vless://secret-uuid-1234@198.51.100.99:443#Secret",
		RawXrayJSON: `{"remarks":"Secret"}`,
	}}); err != nil {
		t.Fatalf("ArchiveDeleted failed: %v", err)
	}
	rawDel, err := os.ReadFile(filepath.Join(dir, "deleted_cache.json"))
	if err != nil {
		t.Fatalf("read deleted_cache.json failed: %v", err)
	}
	if runtime.GOOS == "windows" && strings.Contains(string(rawDel), "secret-uuid-1234") {
		t.Fatal("deleted_cache.json MUST be DPAPI-encrypted on Windows (plaintext credential found!)")
	}
	cs2 := custom.NewStore(dir)
	list := cs2.ListDeleted()
	if len(list) != 1 || list[0].RawXrayJSON != `{"remarks":"Secret"}` {
		t.Fatalf("expected encrypted deleted_cache to round-trip RawXrayJSON cleanly, got %+v", list)
	}
}

func TestAstraP2_RotatedSubscriptionKeepsNativeKeyOrder(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	sub := Subscription{ID: "sub-order", Name: "TestSub", URL: "https://example.com/sub"}
	pA := Profile{ID: "id-a", Name: "Auto #1", Protocol: "vless", Address: "198.51.100.1", Port: 443}
	pB := Profile{ID: "id-b", Name: "Game #1", Protocol: "vless", Address: "198.51.100.2", Port: 443}
	pC := Profile{ID: "id-c", Name: "USA Direct", Protocol: "vless", Address: "198.51.100.3", Port: 443}
	pD := Profile{ID: "id-d", Name: "NL Direct", Protocol: "vless", Address: "198.51.100.4", Port: 443}

	svc.replaceSubscriptionProfiles(sub, []Profile{pA, pB, pC, pD})
	_, _ = svc.SetLocationOrder([]string{"id-a", "id-b", "id-c", "id-d"})

	// Now provider rotates Auto #1 and Game #1 (new IDs!), keeping USA and NL unchanged.
	pA2 := Profile{ID: "id-a-rot", Name: "Auto #1", Protocol: "vless", Address: "198.51.100.11", Port: 443}
	pB2 := Profile{ID: "id-b-rot", Name: "Game #1", Protocol: "vless", Address: "198.51.100.12", Port: 443}
	svc.replaceSubscriptionProfiles(sub, []Profile{pA2, pB2, pC, pD})

	got := svc.GetProfiles()
	if len(got) != 4 || got[0].Name != "Auto #1" || got[1].Name != "Game #1" || got[2].Name != "USA Direct" || got[3].Name != "NL Direct" {
		names := make([]string, len(got))
		for i, p := range got {
			names[i] = p.Name
		}
		t.Fatalf("expected exact native subscription key order after rotation, got %v", names)
	}
}
