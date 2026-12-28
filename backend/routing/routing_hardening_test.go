package routing

import "testing"

func TestRoutingHardeningGlobalNoUserDirectAndValidation(t *testing.T) {
	// 1. ProfileGlobal must NEVER include user direct rules (100% VPN tunnel guarantee)
	eng := NewEngine("")
	if err := eng.SetUserRules([]Rule{
		{ID: "u1", Type: RuleFixedDomain, Value: "leak-test.example.com", Action: ActionDirect},
	}); err != nil {
		t.Fatalf("SetUserRules failed: %v", err)
	}
	if err := eng.SetProfile(ProfileGlobal); err != nil {
		t.Fatalf("SetProfile(Global) failed: %v", err)
	}
	dec := eng.Evaluate(t.Context(), Packet{Domain: "leak-test.example.com"})
	if dec.Action != ActionProxy {
		t.Fatalf("ProfileGlobal leaked user direct rule to %s instead of proxy", dec.Action)
	}

	// 2. IPv6 RuleFixedIP must export /128, and invalid port >65535 must be rejected
	badPort := RuleSet{
		Default: ActionProxy,
		Rules:   []Rule{{ID: "p1", Type: RulePort, Value: "70000", Action: ActionDirect}},
	}
	if err := badPort.Normalize(); err == nil {
		t.Fatalf("expected port 70000 to be rejected by Normalize")
	}

	eng2 := NewEngine("")
	if err := eng2.SetUserRules([]Rule{
		{ID: "v6", Type: RuleFixedIP, Value: "2606:4700:4700::1111", Action: ActionDirect},
	}); err != nil {
		t.Fatalf("SetUserRules IPv6 failed: %v", err)
	}
	if err := eng2.SetProfile(ProfileCustom); err != nil {
		t.Fatal(err)
	}
	rules, _ := eng2.ExportSingBoxRules("proxy")
	found128 := false
	for _, r := range rules {
		if cidrs, ok := r["ip_cidr"].([]string); ok {
			for _, c := range cidrs {
				if c == "2606:4700:4700::1111/128" {
					found128 = true
				}
				if c == "2606:4700:4700::1111/32" {
					t.Fatalf("IPv6 fixed_ip exported with wrong /32 mask!")
				}
			}
		}
	}
	if !found128 {
		t.Fatalf("expected IPv6 fixed_ip exported as /128, got %+v", rules)
	}

	// 3. ProfileCustom must NOT emit ServiceRoutingToggles SRS rules overriding user rules
	srsSets, srsRules := BuildSingBoxSRSSection("", DefaultServiceRoutingToggles(), ProfileCustom)
	if len(srsSets) != 0 || len(srsRules) != 0 {
		t.Fatalf("expected ProfileCustom to skip ServiceRoutingToggles SRS overrides, got %d rules", len(srsRules))
	}

	// 4. CustomRuleSet URL validation must block localhost. trailing dot
	if _, err := validateCustomRuleSetURL("https://localhost./rules.srs"); err == nil {
		t.Fatalf("expected trailing-dot localhost. blocked by SSRF guard")
	}
}
