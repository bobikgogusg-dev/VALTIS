package dnsconfig

import "testing"

func TestDNSHardeningModeDefaultFakeDNSAndCustomValidation(t *testing.T) {
	// 1. ModeDefault must NOT send dns-proxy to ISP "local" (prevents DNS leak / Kill Switch breakage)
	cfg := DefaultConfig()
	cfg.Mode = ModeDefault
	sb := BuildSingBoxDNS(cfg, nil)
	servers, _ := sb["servers"].([]map[string]any)
	for _, srv := range servers {
		if srv["tag"] == "dns-proxy" {
			if srv["type"] == "local" {
				t.Fatalf("ModeDefault leaks dns-proxy to ISP local resolver instead of tunneling through proxy: %+v", srv)
			}
			if srv["detour"] != "proxy" {
				t.Fatalf("ModeDefault dns-proxy missing detour=proxy: %+v", srv)
			}
		}
	}

	// 2. ModeFakeDNS must scope fakeip strictly to A/AAAA so HTTPS/SVCB/SRV/TXT resolve via dns-proxy
	fcfg := DefaultConfig()
	fcfg.Mode = ModeFakeDNS
	fsb := BuildSingBoxDNS(fcfg, nil)
	rules, _ := fsb["rules"].([]map[string]any)
	hasScopedFakeIP := false
	for _, r := range rules {
		if r["server"] == "dns-fakeip" {
			if qt, ok := r["query_type"].([]string); ok && len(qt) == 2 {
				hasScopedFakeIP = true
			}
		}
	}
	if fsb["final"] == "dns-fakeip" || !hasScopedFakeIP {
		t.Fatalf("FakeDNS must scope dns-fakeip to A/AAAA and keep final=dns-proxy, got final=%v rules=%+v", fsb["final"], rules)
	}

	// 3. Manager.Update must reject malformed CustomURL and preserve custom port on valid DoH/DoT/UDP
	mgr := NewManager(DefaultConfig())
	bad := DefaultConfig()
	bad.Mode = ModeCustom
	bad.CustomURL = "not a valid dns"
	if _, err := mgr.Update(bad); err == nil {
		t.Fatalf("expected invalid CustomURL to be rejected by Manager.Update")
	}

	portCfg := DefaultConfig()
	portCfg.Mode = ModeCustom
	portCfg.CustomURL = "https://1.1.1.1:8443/dns-query"
	updated, err := mgr.Update(portCfg)
	if err != nil {
		t.Fatalf("valid custom DoH with port rejected: %v", err)
	}
	upSrv := buildUpstreamServer("dns-proxy", updated)
	if p, ok := upSrv["server_port"].(int); !ok || p != 8443 {
		t.Fatalf("expected custom server_port=8443 preserved, got %+v", upSrv)
	}

	// 4. SplitMode "on" with empty process list must default DNS to dns-direct (whitelist semantics)
	sbEmptySplit := BuildSingBoxDNSWithMode(DefaultConfig(), "on", nil, nil)
	if sbEmptySplit["final"] != "dns-direct" {
		t.Fatalf("expected SplitMode=on with empty process list to use dns-direct, got %v", sbEmptySplit["final"])
	}
}
