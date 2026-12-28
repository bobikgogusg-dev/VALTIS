package provider

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"valtis-next/backend/packet"
	"valtis-next/backend/protocols/registry"
)

func deterministicEd25519(t *testing.T, seed int64) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	pub, priv, err := ed25519.GenerateKey(rng)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func sampleAcmeConfig(t *testing.T, priv ed25519.PrivateKey) RemoteConfig {
	t.Helper()
	pad := 0.10
	showPowered := true
	cfg := RemoteConfig{
		Version:    1,
		ProviderID: "acme-vpn",
		Brand: BrandConfig{
			Name:          "AcmeVPN",
			LogoURL:       "https://acme.example/logo.svg",
			Colors:        BrandColors{Primary: "#FF6B00", Secondary: "#00E5FF", Bg: "#07090F", Surface: "#111623", Text: "#FFFFFF"},
			ShowPoweredBy: &showPowered,
		},
		SubscriptionURL:  "https://provider.acme.example/sub/{uuid}",
		PingEndpoint:     "https://provider.acme.example/ping",
		AllowedPingTypes: []string{"tcp", "tls", "protocol"},
		AllowedProtocols: []string{"valtis-aegis", "anytls", "acme-stealth-v1"},
		LockedSettings: map[string]any{
			"mtu":            1420,
			"padding_budget": 0.12,
			"fragmentation":  "stealth",
		},
		CustomProtocols: []registry.CustomProtocolSpec{
			{
				Name:      "acme-stealth-v1",
				URIPrefix: "acme-vpn://",
				Base:      "valtis-aegis",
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
		UpdateChannel: "https://provider.acme.example/updates/manifest.json",
	}
	if err := SignConfig(priv, &cfg); err != nil {
		t.Fatalf("SignConfig failed: %v", err)
	}
	return cfg
}

func TestProviderRemoteConfigSignVerifyFetchCacheAndLocks(t *testing.T) {
	_, priv := deterministicEd25519(t, 42)
	cfg := sampleAcmeConfig(t, priv)
	raw, _ := json.Marshal(cfg)

	// 1. Valid Ed25519 signature passes against pinned key; empty pinned key, tampered payload, or missing sig fail
	if err := VerifySignature(cfg, ""); !errors.Is(err, ErrMissingPublicKey) {
		t.Fatalf("expected ErrMissingPublicKey when expectedPubKey is empty (no self-signed bypass), got %v", err)
	}
	if err := VerifySignature(cfg, cfg.PublicKey); err != nil {
		t.Fatalf("VerifySignature failed on valid config: %v", err)
	}
	tampered := cfg
	tampered.Brand.Name = "EvilVPN"
	if err := VerifySignature(tampered, cfg.PublicKey); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature on tampered config, got %v", err)
	}
	unsigned := cfg
	unsigned.Signature = ""
	if err := VerifySignature(unsigned, cfg.PublicKey); !errors.Is(err, ErrMissingSignature) {
		t.Fatalf("expected ErrMissingSignature, got %v", err)
	}

	// 2. Serve signed config over HTTPS, load into Manager, verify cache persistence
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "provider_cache.json")
	mgr := NewManager(cachePath, 42)
	mgr.allowLoopbackForTest = true
	mgr.httpClient = srv.Client()
	// ResetToVanilla guarantees clean starting state even when invoked during build_provider.ps1 with an embedded config
	if emb, err := LoadEmbedded(); err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	} else if emb == nil {
		if mgr.State().Enabled || mgr.State().Brand.Name != "VALTIS_NEXT" {
			t.Fatalf("expected vanilla VALTIS before provider load, got %+v", mgr.State())
		}
	} else {
		if !mgr.State().Enabled || mgr.State().Source != "embedded" {
			t.Fatalf("expected embedded provider state, got %+v", mgr.State())
		}
		mgr.ResetToVanilla()
	}

	st, err := mgr.LoadFromURL(srv.URL, cfg.PublicKey)
	if err != nil {
		t.Fatalf("LoadFromURL failed: %v", err)
	}
	if !st.Enabled || !st.Verified || st.Brand.Name != "AcmeVPN" || st.Brand.Colors.Primary != "#FF6B00" {
		t.Fatalf("unexpected active provider state: %+v", st)
	}

	// 3. Reload verified provider from local cache offline
	mgr2 := &Manager{cachePath: cachePath, source: "vanilla", rng: rand.New(rand.NewSource(42))}
	if err := mgr2.LoadFromCache(); err != nil {
		t.Fatalf("LoadFromCache failed: %v", err)
	}
	if !mgr2.State().Enabled || mgr2.State().Source != "cache" || mgr2.State().Brand.Name != "AcmeVPN" {
		t.Fatalf("cache reload failed: %+v", mgr2.State())
	}

	// 4. Locked settings cannot be bypassed by user packet tuning
	base, cons, locks := BuildPacketPolicy(mgr2.ActiveConfig())
	if len(locks) != 3 {
		t.Fatalf("expected 3 locks, got %d", len(locks))
	}
	userAttempt := packet.DefaultTuningConfig()
	userAttempt.MTU = 800
	userAttempt.PaddingBudget = 0.25
	userAttempt.Fragmentation = "off"
	eff := packet.Resolve(base, userAttempt, cons)
	if eff.MTU != 1420 || eff.PaddingBudget != 0.12 || eff.Fragmentation != "stealth" {
		t.Fatalf("locked provider settings bypassed: %+v", eff)
	}

	// 5. Subscription {uuid} template substitution
	subURL, err := ResolveSubscriptionURL(st.SubscriptionURL, "550e8400-e29b-41d4-a716-446655440000")
	if err != nil || subURL != "https://provider.acme.example/sub/550e8400-e29b-41d4-a716-446655440000" {
		t.Fatalf("ResolveSubscriptionURL mismatch: %q err=%v", subURL, err)
	}
	if _, err := ResolveSubscriptionURL(st.SubscriptionURL, ""); err == nil {
		t.Fatal("expected error for missing uuid")
	}

	// 6. Deterministic 24h +/- 2h refresh jitter (not fixed 24h)
	d1 := mgr.NextRefreshInterval()
	d2 := mgr2.NextRefreshInterval()
	if d1 != d2 || d1 < 22*time.Hour || d1 > 26*time.Hour {
		t.Fatalf("unexpected refresh jitter: d1=%v d2=%v", d1, d2)
	}

	// 7. Reset back to vanilla VALTIS
	van := mgr2.ResetToVanilla()
	if van.Enabled || van.Brand.Name != "VALTIS_NEXT" {
		t.Fatalf("ResetToVanilla failed: %+v", van)
	}
}

func TestBrandNormalizationAndColorSanitization(t *testing.T) {
	b := BrandConfig{
		Name:   "",
		Colors: BrandColors{Primary: "javascript:alert(1)", Bg: "#123"},
	}.Normalize(false)
	if b.Name != "VALTIS_NEXT" || b.Colors.Primary != "#00FFFF" || b.Colors.Bg != "#050505" {
		t.Fatalf("brand sanitization failed: %+v", b)
	}

	// Cover additional lock branches and error paths
	allLocksCfg := &RemoteConfig{
		Brand: BrandConfig{Name: "LockCorp"},
		LockedSettings: map[string]any{
			"jitter_budget_ms": 25,
			"utls_fingerprint": "firefox",
			"tcp_mss_clamping": "fixed",
			"sni_pool":         true,
			"custom_flag":      "on",
		},
	}
	base, cons, locks := BuildPacketPolicy(allLocksCfg)
	if base.JitterBudgetMs != 25 || base.UTLSFingerprint != "firefox" || !cons.Locked["sni_pool"] || len(locks) != 5 {
		t.Fatalf("all-locks policy failed: base=%+v cons=%+v locks=%d", base, cons, len(locks))
	}
	if err := SignConfig([]byte("short"), &RemoteConfig{}); err == nil {
		t.Fatal("expected error for invalid ed25519 key")
	}
	mgr := NewManager("", 0)
	if _, err := mgr.LoadFromURL("", ""); err == nil {
		t.Fatal("expected error for empty URL")
	}
	if err := mgr.LoadFromCache(); err == nil {
		t.Fatal("expected error for empty cache path")
	}
	if _, err := ResolveSubscriptionURL("ftp://bad", "u"); err == nil {
		t.Fatal("expected error for non-http scheme")
	}
	if _, err := ResolveSubscriptionURL("", "u"); err == nil {
		t.Fatal("expected error for empty template")
	}
}
