package netselect

import "testing"

func TestAutoProtocolSelectionWiFiLTEFallbackAndUserForce(t *testing.T) {
	sel := NewSelector(PolicyAuto)

	// 1. Wi-Fi + healthy primary -> valtis-aegis (xhttp-reality)
	rWiFi := sel.Select(NetworkWiFi, true)
	if rWiFi.SelectedProtocol != "valtis-aegis" || rWiFi.SelectedGear != "xhttp-reality" {
		t.Fatalf("expected valtis-aegis/xhttp-reality on Wi-Fi, got %+v", rWiFi)
	}

	// 2. Wi-Fi -> LTE/5G transition -> switches gear to ru-bridge (mobile whitelist resilience)
	rLTE := sel.Select(NetworkLTE, true)
	if rLTE.SelectedProtocol != "valtis-aegis" || rLTE.SelectedGear != "ru-bridge" {
		t.Fatalf("expected valtis-aegis/ru-bridge on LTE, got %+v", rLTE)
	}
	r5G := sel.Select(Network5G, true)
	if r5G.SelectedProtocol != "valtis-aegis" || r5G.SelectedGear != "ru-bridge" {
		t.Fatalf("expected valtis-aegis/ru-bridge on 5G, got %+v", r5G)
	}

	// 3. Primary gear unavailable on Wi-Fi -> fallback to anytls-pad
	rFallback := sel.Select(NetworkWiFi, false)
	if rFallback.SelectedProtocol != "valtis-aegis" || rFallback.SelectedGear != "anytls-pad" {
		t.Fatalf("expected fallback to anytls-pad when primary fails, got %+v", rFallback)
	}

	// 4. User forced gear is NEVER overridden on Wi-Fi -> LTE switch
	if _, err := sel.SetPolicy(PolicyForceXHTTP); err != nil {
		t.Fatalf("SetPolicy force-xhttp: %v", err)
	}
	if sel.Select(NetworkLTE, false).SelectedGear != "xhttp-reality" {
		t.Fatalf("forced xhttp must stay xhttp-reality even on LTE")
	}
	_, _ = sel.SetPolicy(PolicyForceVision)
	if sel.Select(NetworkWiFi, true).SelectedGear != "vision-reality" {
		t.Fatalf("forced vision must stay vision-reality on Wi-Fi")
	}
	_, _ = sel.SetPolicy(PolicyForceAnyTLS)
	if sel.Select(NetworkEthernet, true).SelectedGear != "anytls-pad" {
		t.Fatalf("forced anytls must stay anytls-pad on Ethernet")
	}
	_, _ = sel.SetPolicy(PolicyForceBridge)
	if sel.Select(NetworkWiFi, true).SelectedGear != "ru-bridge" {
		t.Fatalf("forced bridge must stay ru-bridge on Wi-Fi")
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
	sel.ApplyProviderPolicy(PolicyForceAnyTLS, true)
	if !sel.Locked() || sel.Policy() != PolicyForceAnyTLS {
		t.Fatalf("expected locked PolicyForceAnyTLS")
	}
	if _, err := sel.SetPolicy(PolicyAuto); err == nil {
		t.Fatalf("expected provider lock error")
	}
	selDef := NewSelector("unknown-policy")
	if selDef.Policy() != PolicyAuto {
		t.Fatalf("expected fallback PolicyAuto, got %s", selDef.Policy())
	}
	_ = selDef.Select("", true)
}
