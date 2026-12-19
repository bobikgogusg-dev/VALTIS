package registry

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/rand"
	"testing"

	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	"valtis-next/backend/protocols/ghost"
)

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

func TestCustomProtocolRegistrationSingBoxAndURIParsing(t *testing.T) {
	reg := New()
	providerID := "acme-ed25519-pub-key"
	reg.TrustProvider(providerID)

	spec := CustomProtocolSpec{
		Name:      "acme-stealth-v1",
		URIPrefix: "acme-vpn://",
		Base:      "valtis-ghost",
		Overrides: ProtocolOverrides{
			Cipher:        "aes-256-gcm",
			KEX:           "x25519",
			PaddingBudget: floatPtr(0.10),
			SNIPool:       []string{"cdn.acme.com", "static.acme.com"},
			Fragment:      "stealth",
			UTLS:          "chrome",
			MTU:           1420,
		},
		Notes: "AcmeVPN proprietary configuration",
	}

	if err := reg.Register(providerID, spec); err != nil {
		t.Fatalf("Register valid custom protocol failed: %v", err)
	}
	if len(reg.List()) != 1 {
		t.Fatalf("expected 1 registered protocol, got %d", len(reg.List()))
	}

	// 1. Parse base64url JSON acme-vpn:// URI
	k, _ := ecdh.X25519().GenerateKey(rand.New(rand.NewSource(42)))
	pub := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

	payload, _ := json.Marshal(map[string]any{
		"name":              "Acme Warsaw #1",
		"server":            "198.51.100.10",
		"server_port":       443,
		"server_public_key": pub,
		"psk":               psk,
		"seed":              77,
	})
	uriB64 := "acme-vpn://" + base64.RawURLEncoding.EncodeToString(payload)
	if !reg.HasPrefix(uriB64) {
		t.Fatal("expected HasPrefix=true for acme-vpn://")
	}
	prof, err := reg.ParseURI(uriB64)
	if err != nil {
		t.Fatalf("ParseURI(base64) failed: %v", err)
	}
	if prof.Protocol != "acme-stealth-v1" || prof.Address != "198.51.100.10" || prof.Outbound["prefer_aes_gcm"] != true {
		t.Fatalf("unexpected parsed custom profile: %+v", prof)
	}

	// 2. Parse authority-style acme-vpn:// URI
	uriAuth := "acme-vpn://" + pub + "@198.51.100.11:8443?psk=" + psk + "#Acme-Frankfurt"
	prof2, err := reg.ParseURI(uriAuth)
	if err != nil || prof2.Port != 8443 || prof2.Name != "Acme-Frankfurt" {
		t.Fatalf("ParseURI(authority) failed: %+v err=%v", prof2, err)
	}

	// 3. Register onto real sing-box outbound.Registry and instantiate the CustomOutbound
	obReg := outbound.NewRegistry()
	reg.RegisterWithSingBox(obReg)
	opts := ghost.Config{
		Server:     "198.51.100.10",
		ServerPort: 443,
		PublicKey:  pub,
		PSK:        psk,
		Seed:       42,
	}
	inst, err := obReg.CreateOutbound(context.Background(), nil, log.NewNOPFactory().NewLogger("test"), "acme-out", "acme-stealth-v1", &opts)
	if err != nil {
		t.Fatalf("sing-box CreateOutbound for plugin protocol failed: %v", err)
	}
	if inst == nil || inst.Tag() != "acme-out" {
		t.Fatalf("unexpected outbound instance: %v", inst)
	}
}

func TestCustomProtocolAnchorAndApexBases(t *testing.T) {
	reg := New()
	reg.TrustProvider("trusted-prov")
	if err := reg.Register("trusted-prov", CustomProtocolSpec{
		Name:      "acme-lowpower",
		URIPrefix: "acme-lp://",
		Base:      "valtis-anchor",
		Overrides: ProtocolOverrides{BatteryMode: boolPtr(true), Seed: 99},
	}); err != nil {
		t.Fatalf("register anchor plugin failed: %v", err)
	}
	if err := reg.Register("trusted-prov", CustomProtocolSpec{
		Name:      "acme-auto",
		URIPrefix: "acme-auto://",
		Base:      "valtis-apex",
		Overrides: ProtocolOverrides{Seed: 101},
	}); err != nil {
		t.Fatalf("register apex plugin failed: %v", err)
	}

	obReg := outbound.NewRegistry()
	reg.RegisterWithSingBox(obReg)

	if _, err := reg.ParseURI("acme-auto://user@198.51.100.20:443#Auto"); err != nil {
		t.Fatalf("ParseURI apex plugin failed: %v", err)
	}
}

func TestCustomProtocolSecurityAndWhitelistRejections(t *testing.T) {
	reg := New()
	reg.TrustProvider("good-provider")

	// Untrusted provider rejected
	err := reg.Register("untrusted-attacker", CustomProtocolSpec{
		Name:      "evil-v1",
		URIPrefix: "evil://",
		Base:      "valtis-ghost",
	})
	if !errors.Is(err, ErrUntrustedProvider) {
		t.Fatalf("expected ErrUntrustedProvider, got %v", err)
	}

	// Unknown base rejected
	err = reg.Register("good-provider", CustomProtocolSpec{
		Name:      "bad-base",
		URIPrefix: "badbase://",
		Base:      "wireguard-raw",
	})
	if !errors.Is(err, ErrUnknownBase) {
		t.Fatalf("expected ErrUnknownBase, got %v", err)
	}

	// Unsafe cipher: "none" rejected
	err = reg.Register("good-provider", CustomProtocolSpec{
		Name:      "plaintext-vpn",
		URIPrefix: "plain://",
		Base:      "valtis-ghost",
		Overrides: ProtocolOverrides{Cipher: "none"},
	})
	if !errors.Is(err, ErrUnsafeOverride) {
		t.Fatalf("expected ErrUnsafeOverride for cipher=none, got %v", err)
	}

	// Unsafe KEX rejected
	err = reg.Register("good-provider", CustomProtocolSpec{
		Name:      "bad-kex",
		URIPrefix: "badkex://",
		Base:      "valtis-ghost",
		Overrides: ProtocolOverrides{KEX: "none"},
	})
	if !errors.Is(err, ErrUnsafeOverride) {
		t.Fatalf("expected ErrUnsafeOverride for kex=none, got %v", err)
	}

	// Out-of-range padding_budget (>0.15) rejected
	err = reg.Register("good-provider", CustomProtocolSpec{
		Name:      "bad-pad",
		URIPrefix: "badpad://",
		Base:      "valtis-ghost",
		Overrides: ProtocolOverrides{PaddingBudget: floatPtr(0.50)},
	})
	if !errors.Is(err, ErrUnsafeOverride) {
		t.Fatalf("expected ErrUnsafeOverride for padding_budget=0.50, got %v", err)
	}

	// Reserved prefix collision rejected
	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "hijack-vless",
		URIPrefix: "vless://",
		Base:      "valtis-ghost",
	}); err == nil {
		t.Fatal("expected reserved prefix collision error")
	}

	// Built-in name overwrite rejected
	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "valtis-ghost",
		URIPrefix: "ghost2://",
		Base:      "valtis-ghost",
	}); err == nil {
		t.Fatal("expected built-in name overwrite error")
	}
}
