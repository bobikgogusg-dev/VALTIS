package dnsconfig

import "testing"

func TestDNSModesDoHFakeDNSCustomAdBlockAndProviderLock(t *testing.T) {
	// 1. Default DoH (Cloudflare + RU Direct + AdBlock sinkhole)
	def := DefaultConfig()
	if def.Mode != ModeDoH || def.ResolvedEndpoint() != "https://1.1.1.1/dns-query" || !def.BlockAds {
		t.Fatalf("unexpected default DNS config: %+v", def)
	}
	doc := BuildSingBoxDNS(def, []string{"steam.exe"})
	if doc["final"] != "dns-proxy" {
		t.Fatalf("expected final=dns-proxy, got %v", doc["final"])
	}
	rules := doc["rules"].([]map[string]any)
	if len(rules) != 3 {
		t.Fatalf("expected 3 DNS rules (adblock, ru-direct, split-proc), got %d", len(rules))
	}
	if rules[0]["action"] != "reject" {
		t.Fatalf("expected first DNS rule to be adblock reject sinkhole, got %+v", rules[0])
	}

	// 2. DoH presets (Google, Quad9, Custom)
	g := def
	g.DoHPreset = DoHGoogle
	if g.ResolvedEndpoint() != "https://8.8.8.8/dns-query" {
		t.Fatalf("google preset mismatch")
	}
	q := def
	q.DoHPreset = DoHQuad9
	if q.ResolvedEndpoint() != "https://9.9.9.9/dns-query" {
		t.Fatalf("quad9 preset mismatch")
	}
	cu := def
	cu.DoHPreset = DoHCustom
	cu.CustomURL = "https://dns.adguard-dns.com/dns-query"
	if cu.ResolvedEndpoint() != "https://dns.adguard-dns.com/dns-query" {
		t.Fatalf("custom DoH mismatch")
	}

	// 3. FakeDNS preserves RU direct & split-tunnel process rules and scopes fakeip to A/AAAA (keeping final=dns-proxy)
	fake := def
	fake.Mode = ModeFakeDNS
	fdoc := BuildSingBoxDNS(fake, []string{"sberbank.exe"})
	if fdoc["final"] != "dns-proxy" {
		t.Fatalf("expected final=dns-proxy in FakeDNS mode (with A/AAAA rule to dns-fakeip), got %v", fdoc["final"])
	}
	fServers := fdoc["servers"].([]map[string]any)
	if len(fServers) != 3 || fServers[2]["type"] != "fakeip" {
		t.Fatalf("expected fakeip server entry, got %+v", fServers)
	}

	// 4. Custom UDP / DoT + System Default
	custUDP := Config{Mode: ModeCustom, CustomURL: "9.9.9.9:53"}
	cDoc := BuildSingBoxDNS(custUDP, nil)
	cSrvs := cDoc["servers"].([]map[string]any)
	if cSrvs[1]["type"] != "udp" || cSrvs[1]["server"] != "9.9.9.9" {
		t.Fatalf("expected custom UDP 9.9.9.9, got %+v", cSrvs[1])
	}
	custTLS := Config{Mode: ModeCustom, CustomURL: "tls://1.1.1.1"}
	tDoc := BuildSingBoxDNS(custTLS, nil)
	if tDoc["servers"].([]map[string]any)[1]["type"] != "tls" {
		t.Fatalf("expected custom DoT tls transport")
	}
	sysDoc := BuildSingBoxDNS(Config{Mode: ModeDefault}, nil)
	if sysDoc["servers"].([]map[string]any)[1]["type"] != "https" || sysDoc["servers"].([]map[string]any)[1]["detour"] != "proxy" {
		t.Fatalf("expected tunneled https DNS over proxy for ModeDefault (zero ISP DNS leak), got %+v", sysDoc["servers"].([]map[string]any)[1])
	}

	// 5. Manager + Provider Lock (Invariant #11/#14)
	mgr := NewManager(DefaultConfig())
	if _, err := mgr.Update(fake); err != nil {
		t.Fatalf("update to FakeDNS: %v", err)
	}
	if mgr.Config().Mode != ModeFakeDNS {
		t.Fatalf("expected ModeFakeDNS after update")
	}
	mgr.ApplyProviderPolicy(Config{Mode: ModeDoH, DoHPreset: DoHQuad9, BlockAds: true}, true)
	if _, err := mgr.Update(Config{Mode: ModeDefault}); err == nil {
		t.Fatalf("expected error updating provider-locked DNS")
	}
}
