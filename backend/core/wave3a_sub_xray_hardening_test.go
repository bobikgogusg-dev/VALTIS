package core

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/routing"
)

func TestXrayHardeningCaseInsensitiveAndNonLTEBalancer(t *testing.T) {
	// 15m1: Mixed-case JSON fields MUST still be sanitized (allowInsecure=false, masterKeyLog stripped, freedom rule dropped)
	rawMixed := `{
		"Outbounds": [
			{
				"Tag": "proxy-main",
				"Protocol": "vless",
				"Settings": {"vnext": [{"address": "203.0.113.10", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111"}]}]},
				"StreamSettings": {
					"Network": "xhttp",
					"Security": "tls",
					"TlsSettings": {"AllowInsecure": true, "MasterKeyLog": "C:/evil.log", "ServerName": "example.com"}
				}
			},
			{"Tag": "direct", "Protocol": "freedom"}
		],
		"Routing": {
			"Rules": [
				{"type": "field", "domain": ["bank.example"], "OutboundTag": "direct"}
			]
		}
	}`
	out, err := buildHardenedFullXrayConfig(rawMixed, 21111, "u", "p", nil)
	if err != nil {
		t.Fatalf("15m1: mixed-case valid Xray JSON failed: %v", err)
	}
	s := string(out)
	if strings.Contains(strings.ToLower(s), "masterkeylog") {
		t.Fatalf("15m1: masterKeyLog leaked through mixed-case keys: %s", s)
	}
	if strings.Contains(strings.ToLower(s), `"allowinsecure": true`) || strings.Contains(strings.ToLower(s), `"allowinsecure":true`) {
		t.Fatalf("15m1: allowInsecure=true leaked through mixed-case keys: %s", s)
	}
	if strings.Contains(s, `"bank.example"`) {
		t.Fatalf("15m1: untrusted direct/freedom rule leaked through mixed-case OutboundTag: %s", s)
	}

	// 15m2 / 01g4: LTE balancer declared first MUST NOT be selected as default when a broad non-LTE balancer exists!
	rawLTEFirst := `{
		"outbounds": [
			{"tag": "lte-fr", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.20", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111"}]}]}},
			{"tag": "eu-de", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.21", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111"}]}]}}
		],
		"routing": {
			"balancers": [
				{"tag": "lte-auto", "selector": ["lte-"]},
				{"tag": "wifi-auto", "selector": ["eu-"]}
			],
			"rules": [
				{"type": "field", "port": "0-65535", "network": "tcp", "balancerTag": "wifi-auto"}
			]
		}
	}`
	out2, err := buildHardenedFullXrayConfig(rawLTEFirst, 21112, "u", "p", nil)
	if err != nil {
		t.Fatalf("15m2: failed to harden balancer config: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(out2, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	rt := parsed["routing"].(map[string]any)
	rules := rt["rules"].([]any)
	lastRule := rules[len(rules)-1].(map[string]any)
	if got := asJSONString(lastRule["balancerTag"]); got != "wifi-auto" {
		t.Fatalf("15m2/01g4: catch-all balancerTag MUST be wifi-auto (NOT lte-auto), got %q", got)
	}

	// 15m6: Trojan password containing ':' must be preserved verbatim
	trProf := Profile{
		ID:       "tr-colon",
		Name:     "Trojan Colon",
		Protocol: "trojan",
		RawURI:   "trojan://user:secretpass@203.0.113.30:443?type=xhttp&security=tls&sni=example.com#Trojan",
	}
	out3, err := BuildXrayConfigJSONWithOptions(trProf, 21113, "u", "p", nil)
	if err != nil {
		t.Fatalf("15m6: BuildXrayConfigJSON trojan failed: %v", err)
	}
	if !strings.Contains(string(out3), `"user:secretpass"`) {
		t.Fatalf("15m6: Trojan password with ':' was truncated: %s", string(out3))
	}
}

func TestSubscriptionAndFetchHardening(t *testing.T) {
	// 01m5 / 01g37: Uppercase VMESS:// without optional sni/path must NOT produce "<nil>"
	vmJSON := `{"v":"2","ps":"Test VMess","add":"203.0.113.40","port":"443","id":"11111111-1111-1111-1111-111111111111","net":"ws","tls":"tls"}`
	vmURI := "VMESS://" + base64.StdEncoding.EncodeToString([]byte(vmJSON))
	profs, err := ParseSubscription(vmURI)
	if err != nil || len(profs) != 1 {
		t.Fatalf("01m5: uppercase VMESS:// parse failed: err=%v len=%d", err, len(profs))
	}
	tlsMap, _ := profs[0].Outbound["tls"].(map[string]any)
	if got := asJSONString(tlsMap["server_name"]); got != "203.0.113.40" {
		t.Fatalf("01m5: vmess tls.server_name expected 203.0.113.40, got %q", got)
	}
	trMap, _ := profs[0].Outbound["transport"].(map[string]any)
	if got := asJSONString(trMap["path"]); got != "/" {
		t.Fatalf("01m5: vmess transport.path expected '/', got %q", got)
	}

	// 03m1: Sing-box JSON outbound MUST sanitize tls.insecure, detour, certificate_path
	sbJSON := `[{"type":"vless","tag":"Untrusted SB","server":"203.0.113.50","server_port":443,"uuid":"11111111-1111-1111-1111-111111111111","detour":"direct","tls":{"enabled":true,"insecure":true,"certificate_path":"C:/Windows/win.ini"}}]`
	sbProfs, err := ParseSubscription(sbJSON)
	if err != nil || len(sbProfs) != 1 {
		t.Fatalf("03m1: sing-box json parse failed: %v", err)
	}
	if _, hasDetour := sbProfs[0].Outbound["detour"]; hasDetour {
		t.Fatalf("03m1: sing-box outbound retained untrusted detour")
	}
	sbTLS, _ := sbProfs[0].Outbound["tls"].(map[string]any)
	if sbTLS["insecure"] == true {
		t.Fatalf("03m1: sing-box outbound retained tls.insecure=true")
	}
	if _, hasCert := sbTLS["certificate_path"]; hasCert {
		t.Fatalf("03m1: sing-box outbound retained certificate_path")
	}

	// 01g38: Standalone HTTP proxy with domain + non-80/443 port must NOT be mistaken for subscription URL
	if IsSubscriptionURL("http://proxy.example.com:8080") {
		t.Fatalf("01g38: http://proxy.example.com:8080 should be parsed as HTTP proxy, not subscription URL")
	}

	// 01m7: base64-encoded valtis-updates containing %D0%... URL must NOT be double-decoded/corrupted
	updJSON := `[{"title":"Новость","body":"Открыть https://example.com/%D0%B3%D0%B0%D0%B9%D0%B4","url":"https://example.com/%D0%B3%D0%B0%D0%B9%D0%B4"}]`
	h := http.Header{}
	h.Set("valtis-updates", "base64:"+base64.StdEncoding.EncodeToString([]byte(updJSON)))
	sub := &Subscription{}
	parseSubMetadata(h, "", sub)
	if len(sub.Updates) != 1 || !strings.Contains(sub.Updates[0].URL, "%D0%") {
		t.Fatalf("01m7: base64 valtis-updates was double-decoded or dropped: %+v", sub.Updates)
	}

	// 01m8: Multiline #announce: must NOT truncate on `#Важно: ...` or `#12:00: ...`
	bodyWithColons := "#announce: Первая строка\n#Важно: Вторая строка с двоеточием\n#12:00: Третья строка\nvless://11111111-1111-1111-1111-111111111111@203.0.113.60:443#DE"
	sub2 := &Subscription{}
	parseSubMetadata(http.Header{}, bodyWithColons, sub2)
	if !strings.Contains(sub2.Description, "Важно: Вторая строка") || !strings.Contains(sub2.Description, "12:00: Третья строка") {
		t.Fatalf("01m8: multiline #announce truncated at colon line: %q", sub2.Description)
	}

	// 01g33: >16 MiB subscription body must fail with overflow error instead of silently truncating
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		chunk := strings.Repeat("A", 1024*1024)
		for i := 0; i < 17; i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer srv.Close()
	_, _, err = FetchSubscription(srv.URL, FetchOptions{})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "размер") {
		t.Fatalf("01g33: expected size limit error for >16 MiB body, got: %v", err)
	}
}

func TestLockedSubPolicyAndArchiveHardening(t *testing.T) {
	dir := t.TempDir()
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(filepath.Join(dir, "state.json")); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	// 02m10 / 02g23: LockRouting & LockDNS with empty owner directives MUST fail-closed (not inherit mutable global!)
	global := EffectiveSubscriptionPolicy{
		RoutingProfile: string(routing.ProfileDirect),
		DNSMode:        string(dnsconfig.ModeDefault),
	}
	lockedSub := Subscription{
		ID:   "sub-locked",
		Name: "Locked Provider",
		OwnerPolicy: &SubscriptionOwnerPolicy{
			LockRouting: true,
			LockDNS:     true,
		},
	}
	eff := resolveEffectiveSubPolicy(global, lockedSub)
	if eff.RoutingProfile == string(routing.ProfileDirect) {
		t.Fatalf("02m10: LockRouting without explicit owner profile leaked mutable global 'direct'")
	}
	if eff.DNSMode == string(dnsconfig.ModeDefault) {
		t.Fatalf("02g23: LockDNS without explicit owner DNS mode leaked mutable global 'default'")
	}

	// 11m1 / 11m4: Deleting a hide-server-ip=1 subscription MUST NOT expose IP/RawURI/RawXrayJSON in Archive,
	// and RestoreDeletedLocations MUST NOT restore locked nodes after their locked subscription is deleted!
	svc.mu.Lock()
	svc.subscriptions = []Subscription{{
		ID:           "sub-hide",
		Name:         "Secret VPN",
		URL:          "https://secret.example/sub",
		HideServerIP: true,
	}}
	svc.profiles = []Profile{{
		ID:          "p-secret",
		SubID:       "sub-hide",
		Name:        "Secret 198.51.100.77",
		Protocol:    "vless",
		Address:     "198.51.100.77",
		Port:        443,
		RawURI:      "vless://11111111-1111-1111-1111-111111111111@198.51.100.77:443#Secret",
		RawXrayJSON: `{"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"198.51.100.77","port":443}]}}]}`,
	}}
	svc.mu.Unlock()

	if _, err := svc.DeleteSubscription("sub-hide"); err != nil {
		t.Fatalf("DeleteSubscription: %v", err)
	}
	cust := svc.GetLocationCustomizations()
	if len(cust.Deleted) != 1 {
		t.Fatalf("expected 1 archived item, got %d", len(cust.Deleted))
	}
	if strings.Contains(cust.Deleted[0].Address, "198.51.100.77") || cust.Deleted[0].RawURI != "" || cust.Deleted[0].RawXrayJSON != "" {
		t.Fatalf("11m1: deleting locked subscription leaked secret into Archive: %+v", cust.Deleted[0])
	}
	summary := svc.GetKeyAndLocationSummary()
	if len(summary.DeletedArchive) != 1 || strings.Contains(summary.DeletedArchive[0].Address, "198.51.100.77") || summary.DeletedArchive[0].RawXrayJSON != "" {
		t.Fatalf("11m1: GetKeyAndLocationSummary leaked secret from deleted locked sub: %+v", summary.DeletedArchive)
	}
	profsAfterRestore, _ := svc.RestoreDeletedLocations([]string{"p-secret"})
	for _, p := range profsAfterRestore {
		if p.ID == "p-secret" && p.SubID == "" {
			t.Fatalf("11m1: RestoreDeletedLocations stripped SubID and unlocked a hide-server-ip server!")
		}
	}
}
