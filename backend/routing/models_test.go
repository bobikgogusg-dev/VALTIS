package routing

import "testing"

func TestPriorityHierarchyOverrides(t *testing.T) {
	raw := `{
		"version": 1,
		"defaultAction": "proxy",
		"rules": [
			{"id": "geoip-ru", "type": "geoip", "value": "geoip-ru", "action": "direct"},
			{"id": "geosite-ru", "type": "geosite", "value": "geosite-ru", "action": "direct"},
			{"id": "ru-suffix", "type": "domain_suffix", "value": ".ru", "action": "direct"},
			{"id": "force-proxy-sub", "type": "fixed_domain", "value": "blocked.example.ru", "action": "proxy"},
			{"id": "cidr-corp", "type": "cidr", "value": "198.51.100.0/24", "action": "direct"},
			{"id": "exact-ip-reject", "type": "fixed_ip", "value": "198.51.100.42", "action": "reject"},
			{"id": "steam-bypass", "type": "process", "value": "Steam.exe", "action": "direct"}
		]
	}`

	rs, err := ParseRuleSetJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ParseRuleSetJSON failed: %v", err)
	}

	// fixed_ip (100) beats cidr (200)
	if act, r := rs.Evaluate(MatchRequest{IP: "198.51.100.42"}); act != ActionReject || r.ID != "exact-ip-reject" {
		t.Fatalf("expected fixed_ip reject, got %s (%v)", act, r)
	}
	// cidr (200) matches other IP in subnet
	if act, r := rs.Evaluate(MatchRequest{IP: "198.51.100.99"}); act != ActionDirect || r.ID != "cidr-corp" {
		t.Fatalf("expected cidr direct, got %s (%v)", act, r)
	}
	// fixed_domain (300) beats domain_suffix (400) and geosite (500)
	if act, r := rs.Evaluate(MatchRequest{Domain: "blocked.example.ru", Geosites: []string{"geosite-ru"}}); act != ActionProxy || r.ID != "force-proxy-sub" {
		t.Fatalf("expected fixed_domain proxy override, got %s (%v)", act, r)
	}
	// domain_suffix (400) matches normal .ru
	if act, r := rs.Evaluate(MatchRequest{Domain: "sberbank.ru"}); act != ActionDirect || r.ID != "ru-suffix" {
		t.Fatalf("expected ru suffix direct, got %s (%v)", act, r)
	}
	// process (50) beats fixed_ip (100)
	if act, r := rs.Evaluate(MatchRequest{Process: "steam.exe", IP: "198.51.100.42"}); act != ActionDirect || r.ID != "steam-bypass" {
		t.Fatalf("expected process split-tunnel direct, got %s (%v)", act, r)
	}
	// default fallback
	if act, r := rs.Evaluate(MatchRequest{Domain: "openai.com"}); act != ActionProxy || r != nil {
		t.Fatalf("expected default proxy, got %s (%v)", act, r)
	}
}

func TestExportSingBoxRules(t *testing.T) {
	rs := DefaultRuleSet()
	exported := rs.ExportSingBoxRules("valtis-aegis")
	if len(exported) < 5 {
		t.Fatalf("expected sniff + hijack-dns + private + default rules, got %d", len(exported))
	}
	if exported[0]["action"] != "sniff" || exported[1]["action"] != "hijack-dns" {
		t.Fatalf("missing sniff/hijack-dns prefix: %+v", exported[:2])
	}
}

func TestParseRuleSetYAML(t *testing.T) {
	raw := `
version: 1
defaultAction: proxy
dns:
  proxyDoh: https://1.1.1.1/dns-query
  directDns: 77.88.8.8
  blockIpv6Leaks: true
  independentCache: true
rules:
  - id: ru-banks
    type: domain_suffix
    value: ru
    action: direct
  - id: exact-override
    type: fixed_domain
    value: test.ru
    action: proxy
`
	rs, err := ParseRuleSetYAML([]byte(raw))
	if err != nil {
		t.Fatalf("ParseRuleSetYAML failed: %v", err)
	}
	if act, r := rs.Evaluate(MatchRequest{Domain: "test.ru"}); act != ActionProxy || r.ID != "exact-override" {
		t.Fatalf("expected fixed_domain override from YAML, got %s (%v)", act, r)
	}
}

func TestValidationErrorsAndAllRuleExports(t *testing.T) {
	if _, err := ParseRuleSetJSON([]byte("")); err == nil {
		t.Fatal("expected error on empty json")
	}
	if _, err := ParseRuleSetYAML([]byte("   ")); err == nil {
		t.Fatal("expected error on empty yaml")
	}
	if _, err := CanonicalPriority(RuleType("unknown")); err == nil {
		t.Fatal("expected error on unknown rule type")
	}
	if p, err := CanonicalPriority(RuleDefault); err != nil || p != PriorityDefault {
		t.Fatalf("expected PriorityDefault, got %d %v", p, err)
	}

	bad := RuleSet{Default: Action("nope")}
	if err := bad.Normalize(); err == nil {
		t.Fatal("expected invalid default action error")
	}
	badIP := RuleSet{Rules: []Rule{{Type: RuleFixedIP, Value: "not-an-ip", Action: ActionDirect}}}
	if err := badIP.Normalize(); err == nil {
		t.Fatal("expected invalid fixed_ip error")
	}
	badCIDR := RuleSet{Rules: []Rule{{Type: RuleCIDR, Value: "10.0.0.1", Action: ActionDirect}}}
	if err := badCIDR.Normalize(); err == nil {
		t.Fatal("expected invalid cidr error")
	}

	full := RuleSet{
		Rules: []Rule{
			{ID: "p1", Type: RuleProcess, Value: "game.exe", Action: ActionDirect},
			{ID: "ip4", Type: RuleFixedIP, Value: "1.1.1.1", Action: ActionProxy},
			{ID: "ip6", Type: RuleFixedIP, Value: "2606:4700:4700::1111", Action: ActionReject},
			{ID: "dom", Type: RuleFixedDomain, Value: "ads.example.com", Action: ActionReject},
			{ID: "gi", Type: RuleGeoIP, Value: "geoip-ru", Action: ActionDirect},
			{ID: "def", Type: RuleDefault, Action: ActionProxy},
		},
	}
	if err := full.Normalize(); err != nil {
		t.Fatalf("Normalize full failed: %v", err)
	}
	if act, r := full.Evaluate(MatchRequest{GeoIPs: []string{"geoip-ru"}}); act != ActionDirect || r.ID != "gi" {
		t.Fatalf("expected geoip match, got %s %v", act, r)
	}
	if act, r := full.Evaluate(MatchRequest{Domain: "unmatched.org"}); act != ActionProxy || r.ID != "def" {
		t.Fatalf("expected explicit default rule match, got %s %v", act, r)
	}
	exported := full.ExportSingBoxRules("")
	if len(exported) < 8 {
		t.Fatalf("expected all rule types exported, got %d", len(exported))
	}
}
