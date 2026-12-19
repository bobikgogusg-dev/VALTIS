package core

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"math/rand"
	"net"
	"path/filepath"
	"testing"

	"valtis-next/backend/packet"
	"valtis-next/backend/ping"
	"valtis-next/backend/protocols/registry"
	"valtis-next/backend/provider"
	"valtis-next/backend/state"
)

func TestProviderAcmeSimulationCustomProtocolHotReloadAndPing(t *testing.T) {
	// Start local TCP target for ping verification
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	_ = svc.AttachStorage(filepath.Join(t.TempDir(), "valtis_data.json"))
	cfg := svc.GetSettings()
	cfg.Mode = "proxy"
	cfg.MixedPort = 29451
	cfg.KillSwitch = false
	svc.UpdateSettings(cfg)

	// Build Ed25519-signed AcmeVPN Provider Config
	rng := rand.New(rand.NewSource(42))
	_, priv, _ := ed25519.GenerateKey(rng)
	pad := 0.10
	show := true
	acme := provider.RemoteConfig{
		Version:    1,
		ProviderID: "acme-vpn",
		Brand: provider.BrandConfig{
			Name:          "AcmeVPN",
			Colors:        provider.BrandColors{Primary: "#FF6B00", Secondary: "#00E5FF", Bg: "#07090F", Surface: "#111623", Text: "#FFFFFF"},
			ShowPoweredBy: &show,
		},
		SubscriptionURL:  "https://provider.acme.example/sub/{uuid}",
		PingEndpoint:     ln.Addr().String(),
		AllowedPingTypes: []string{ping.TypeTCP, ping.TypeTLS, ping.TypeProtocol},
		AllowedProtocols: []string{"valtis-ghost", "valtis-anchor", "acme-stealth-v1"},
		LockedSettings: map[string]any{
			"mtu":            1420,
			"padding_budget": 0.12,
		},
		CustomProtocols: []registry.CustomProtocolSpec{
			{
				Name:      "acme-stealth-v1",
				URIPrefix: "acme-vpn://",
				Base:      "valtis-ghost",
				Overrides: registry.ProtocolOverrides{
					Cipher:        "aes-256-gcm",
					KEX:           "x25519",
					PaddingBudget: &pad,
					SNIPool:       []string{"cdn.acme.com", "static.acme.com"},
					Fragment:      "stealth",
					UTLS:          "chrome",
				},
			},
		},
	}
	if err := provider.SignConfig(priv, &acme); err != nil {
		t.Fatal(err)
	}
	rawJSON, _ := json.Marshal(acme)

	// Apply signed provider JSON -> verifies branding, locks, ICMP restriction, custom protocol
	pst, err := svc.ApplyProviderConfigJSON(string(rawJSON), acme.PublicKey)
	if err != nil {
		t.Fatalf("ApplyProviderConfigJSON failed: %v", err)
	}
	if !pst.Enabled || pst.Brand.Name != "AcmeVPN" || pst.Brand.Colors.Primary != "#FF6B00" {
		t.Fatalf("unexpected AcmeVPN provider state: %+v", pst)
	}

	// ICMP blocked by AcmeVPN provider policy
	if _, err := svc.RunPingProbe(ping.TypeICMP, "127.0.0.1", ""); err == nil {
		t.Fatal("expected ICMP ping blocked by AcmeVPN policy")
	}
	// TCP ping allowed and succeeds against local listener
	sample, err := svc.RunPingProbe(ping.TypeTCP, "", "")
	if err != nil || !sample.OK {
		t.Fatalf("TCP ping via provider endpoint failed: %+v err=%v", sample, err)
	}
	if svc.GetPingStats().SampleCount < 1 {
		t.Fatal("expected recorded ping sample in 5-min stats")
	}

	// Parse & connect using custom provider protocol acme-vpn:// in sing-box!
	k, _ := ecdh.X25519().GenerateKey(rand.New(rand.NewSource(99)))
	pub := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	acmeURI := "acme-vpn://" + pub + "@127.0.0.1:443?psk=" + psk + "&seed=42#PL-Acme-Warsaw"

	if _, err := svc.StartProfile(acmeURI); err != nil {
		t.Fatalf("StartProfile(acme-vpn://) failed: %v", err)
	}

	// Disallowed protocol (vless) rejected under AcmeVPN allowed_protocols
	vlessURI := "vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443?security=tls#Blocked"
	if _, err := svc.StartProfile(vlessURI); err == nil {
		t.Fatal("expected disallowed VLESS protocol to be rejected by AcmeVPN policy")
	}

	// Hot reload packet tuning while connected (locked MTU=1420 cannot be bypassed!)
	attempt := packet.DefaultTuningConfig()
	attempt.MTU = 900
	attempt.PaddingBudget = 0.25
	attempt.JitterBudgetMs = 20
	snap, err := svc.UpdatePacketTuning(attempt)
	if err != nil {
		t.Fatalf("hot-reload UpdatePacketTuning failed: %v", err)
	}
	if snap.Tuning.MTU != 1420 || snap.Tuning.PaddingBudget != 0.12 {
		t.Fatalf("locked provider tuning bypassed during hot reload: %+v", snap.Tuning)
	}

	_ = svc.Stop()
	// Reset to vanilla VALTIS
	van := svc.ResetProviderConfig()
	if van.Enabled || van.Brand.Name != "VALTIS_NEXT" {
		t.Fatalf("ResetProviderConfig failed: %+v", van)
	}
}
