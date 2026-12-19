package netselect

import "testing"

func TestAutoProtocolSelectionWiFiLTEFallbackAndUserForce(t *testing.T) {
	sel := NewSelector(PolicyAuto)

	// 1. Wi-Fi + healthy GHOST -> valtis-ghost (speed)
	rWiFi := sel.Select(NetworkWiFi, true)
	if rWiFi.SelectedProtocol != "valtis-ghost" {
		t.Fatalf("expected valtis-ghost on Wi-Fi, got %+v", rWiFi)
	}

	// 2. Wi-Fi -> LTE transition -> switches to valtis-anchor (stability)
	rLTE := sel.Select(NetworkLTE, true)
	if rLTE.SelectedProtocol != "valtis-anchor" {
		t.Fatalf("expected valtis-anchor on LTE, got %+v", rLTE)
	}
	r5G := sel.Select(Network5G, true)
	if r5G.SelectedProtocol != "valtis-anchor" {
		t.Fatalf("expected valtis-anchor on 5G, got %+v", r5G)
	}

	// 3. Probe reports GHOST blocked on Wi-Fi -> APEX ladder fallback to ANCHOR
	rFallback := sel.Select(NetworkWiFi, false)
	if rFallback.SelectedProtocol != "valtis-anchor" || rFallback.Reason != "apex_fallback_ghost_unavailable" {
		t.Fatalf("expected APEX fallback to anchor when GHOST fails, got %+v", rFallback)
	}

	// 4. User forced protocol is NEVER overridden on Wi-Fi -> LTE switch
	if _, err := sel.SetPolicy(PolicyForceGhost); err != nil {
		t.Fatalf("SetPolicy force-ghost: %v", err)
	}
	if sel.Select(NetworkLTE, false).SelectedProtocol != "valtis-ghost" {
		t.Fatalf("forced ghost must stay ghost even on LTE")
	}
	_, _ = sel.SetPolicy(PolicyForceAnchor)
	if sel.Select(NetworkWiFi, true).SelectedProtocol != "valtis-anchor" {
		t.Fatalf("forced anchor must stay anchor on Wi-Fi")
	}
	_, _ = sel.SetPolicy(PolicyForceApex)
	if sel.Select(NetworkEthernet, true).SelectedProtocol != "valtis-apex" {
		t.Fatalf("forced apex must stay apex on Ethernet")
	}

	// 5. Interface classifier & live detection
	if ClassifyInterfaceName("Беспроводная сеть") != NetworkWiFi {
		t.Fatalf("expected Russian Wi-Fi adapter -> NetworkWiFi")
	}
	if ClassifyInterfaceName("Ethernet 2") != NetworkEthernet {
		t.Fatalf("expected Ethernet -> NetworkEthernet")
	}
	if ClassifyInterfaceName("Cellular LTE") != NetworkLTE {
		t.Fatalf("expected Cellular LTE -> NetworkLTE")
	}
	if ClassifyInterfaceName("5G Modem") != Network5G {
		t.Fatalf("expected 5G Modem -> Network5G")
	}
	if ClassifyInterfaceName("happ-xray") != NetworkUnknown || ClassifyInterfaceName("") != NetworkUnknown {
		t.Fatalf("expected TUN/empty -> NetworkUnknown")
	}
	_ = DetectNetworkType()

	// 6. Provider lock enforcement (Invariant #11/#14)
	sel.ApplyProviderPolicy(PolicyForceApex, true)
	if !sel.Locked() || sel.Policy() != PolicyForceApex {
		t.Fatalf("expected locked PolicyForceApex")
	}
	if _, err := sel.SetPolicy(PolicyAuto); err == nil {
		t.Fatalf("expected provider lock error")
	}
	// Unknown policy falls back to PolicyAuto
	selDef := NewSelector("unknown-policy")
	if selDef.Policy() != PolicyAuto {
		t.Fatalf("expected fallback PolicyAuto, got %s", selDef.Policy())
	}
	_ = selDef.Select("", true)
}
