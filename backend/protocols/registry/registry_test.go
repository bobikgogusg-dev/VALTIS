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

	"valtis-next/backend/protocols/aegis"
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
		Base:      aegis.TypeName,
		Overrides: ProtocolOverrides{
			Cipher:        "aes-256-gcm",
			KEX:           "x25519",
			PaddingBudget: floatPtr(0.10),
			SNIPool:       []string{"cdn.acme.com", "static.acme.com"},
			Fragment:      "stealth",
			UTLS:          "chrome",
			MTU:           1420,
			BatteryMode:   boolPtr(false),
			Seed:          77,
		},
		Notes: "AcmeVPN proprietary Aegis profile",
	}

	if err := reg.Register(providerID, spec); err != nil {
		t.Fatalf("Register valid custom protocol failed: %v", err)
	}
	if len(reg.List()) != 1 {
		t.Fatalf("expected 1 registered protocol, got %d", len(reg.List()))
	}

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
	if prof.Protocol != "acme-stealth-v1" || prof.Address != "198.51.100.10" || prof.Outbound["sni"] != "cdn.acme.com" {
		t.Fatalf("unexpected parsed custom profile: %+v", prof)
	}

	uriAuth := "acme-vpn://" + pub + "@198.51.100.11:8443?psk=" + psk + "#Acme-Frankfurt"
	prof2, err := reg.ParseURI(uriAuth)
	if err != nil || prof2.Port != 8443 || prof2.Name != "Acme-Frankfurt" {
		t.Fatalf("ParseURI(authority) failed: %+v err=%v", prof2, err)
	}

	// Register onto real sing-box outbound.Registry and instantiate the CustomOutbound
	obReg := outbound.NewRegistry()
	reg.RegisterWithSingBox(obReg)
	opts := aegis.DefaultConfig()
	opts.Server = "198.51.100.10"
	opts.ServerPort = 443
	opts.PublicKey = pub
	opts.PSK = psk
	opts.Seed = 42
	inst, err := obReg.CreateOutbound(context.Background(), nil, log.NewNOPFactory().NewLogger("test"), "acme-out", "acme-stealth-v1", &opts)
	if err != nil {
		t.Fatalf("sing-box CreateOutbound for plugin protocol failed: %v", err)
	}
	if inst == nil || inst.Tag() != "acme-out" {
		t.Fatalf("unexpected outbound instance: %v", inst)
	}
}

func TestCustomProtocolSecurityAndWhitelistRejections(t *testing.T) {
	reg := New()
	reg.TrustProvider("good-provider")

	if err := reg.Register("untrusted-attacker", CustomProtocolSpec{
		Name:      "evil-v1",
		URIPrefix: "evil://",
		Base:      aegis.TypeName,
	}); !errors.Is(err, ErrUntrustedProvider) {
		t.Fatalf("expected ErrUntrustedProvider, got %v", err)
	}

	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "bad-base",
		URIPrefix: "badbase://",
		Base:      "wireguard-raw",
	}); !errors.Is(err, ErrUnknownBase) {
		t.Fatalf("expected ErrUnknownBase, got %v", err)
	}

	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "plaintext-vpn",
		URIPrefix: "plain://",
		Base:      aegis.TypeName,
		Overrides: ProtocolOverrides{Cipher: "none"},
	}); !errors.Is(err, ErrUnsafeOverride) {
		t.Fatalf("expected ErrUnsafeOverride for cipher=none, got %v", err)
	}

	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "bad-kex",
		URIPrefix: "badkex://",
		Base:      aegis.TypeName,
		Overrides: ProtocolOverrides{KEX: "none"},
	}); !errors.Is(err, ErrUnsafeOverride) {
		t.Fatalf("expected ErrUnsafeOverride for kex=none, got %v", err)
	}

	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "bad-pad",
		URIPrefix: "badpad://",
		Base:      aegis.TypeName,
		Overrides: ProtocolOverrides{PaddingBudget: floatPtr(0.50)},
	}); !errors.Is(err, ErrUnsafeOverride) {
		t.Fatalf("expected ErrUnsafeOverride for padding_budget=0.50, got %v", err)
	}

	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      "hijack-vless",
		URIPrefix: "vless://",
		Base:      aegis.TypeName,
	}); err == nil {
		t.Fatal("expected reserved prefix collision error")
	}

	if err := reg.Register("good-provider", CustomProtocolSpec{
		Name:      aegis.TypeName,
		URIPrefix: "aegis2://",
		Base:      aegis.TypeName,
	}); err == nil {
		t.Fatal("expected built-in name overwrite error")
	}
}
