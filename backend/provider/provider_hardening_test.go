package provider

import (
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"

	"valtis-next/backend/packet"
)

func TestProviderLocksRaceSSRFBrandAndDowngrade(t *testing.T) {
	_, priv := deterministicEd25519(t, 77)
	cfg := sampleAcmeConfig(t, priv)
	cfg.Version = 5
	cfg.PacketConstraints = &packet.Constraints{
		MinMTU:      1200,
		MaxMTU:      1450,
		Locked:      map[string]bool{"mtu": true},
		LockReasons: map[string]string{"mtu": "locked"},
	}
	if err := SignConfig(priv, &cfg); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)

	cachePath := filepath.Join(t.TempDir(), "prov.json")
	mgr := NewManager(cachePath, 77)
	if _, err := mgr.ApplyRawJSON(raw, cfg.PublicKey, "remote", "https://provider.acme.example/cfg.json"); err != nil {
		t.Fatalf("ApplyRawJSON v5 failed: %v", err)
	}

	// 1. Concurrent State() + BuildPacketPolicy must NOT race on shared maps
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				_ = mgr.State()
				_, _, _ = BuildPacketPolicy(mgr.ActiveConfig())
			}
		}()
	}
	wg.Wait()

	// 2. Downgrade from version 5 -> 3 must be rejected
	oldCfg := cfg
	oldCfg.Version = 3
	if err := SignConfig(priv, &oldCfg); err != nil {
		t.Fatal(err)
	}
	oldRaw, _ := json.Marshal(oldCfg)
	if _, err := mgr.ApplyRawJSON(oldRaw, cfg.PublicKey, "remote", "https://provider.acme.example/cfg.json"); err == nil {
		t.Fatalf("expected version downgrade (5 -> 3) to be rejected")
	}

	// 3. LoadFromURL must reject plaintext HTTP and loopback/metadata SSRF
	for _, badURL := range []string{
		"http://provider.acme.example/cfg.json",
		"https://127.0.0.1/cfg.json",
		"https://169.254.169.254/latest/meta-data",
		"https://localhost./cfg.json",
	} {
		if _, err := mgr.LoadFromURL(badURL, cfg.PublicKey); err == nil {
			t.Fatalf("expected LoadFromURL(%q) to fail closed, got nil", badURL)
		}
	}

	// 4. ResetToVanilla must clear pinnedPub so another provider key works afterward
	mgr.ResetToVanilla()
	_, priv2 := deterministicEd25519(t, 99)
	cfg2 := sampleAcmeConfig(t, priv2)
	raw2, _ := json.Marshal(cfg2)
	if _, err := mgr.ApplyRawJSON(raw2, cfg2.PublicKey, "remote", "https://other.acme.example/cfg.json"); err != nil {
		t.Fatalf("ApplyRawJSON with second key after ResetToVanilla failed: %v", err)
	}
	if err := mgr.LoadFromCache(); err != nil {
		t.Fatalf("LoadFromCache with second provider key failed after ResetToVanilla: %v", err)
	}

	// 5. BrandConfig.Normalize must sanitize javascript: / file: SupportURL and LogoURL
	b := BrandConfig{
		Name:       "Evil",
		SupportURL: "javascript:alert(1)",
		LogoURL:    "file:///C:/Windows/System32/calc.exe",
	}.Normalize(true)
	if b.SupportURL != "" {
		t.Fatalf("expected dangerous SupportURL stripped, got %q", b.SupportURL)
	}
	if b.LogoURL != "" {
		t.Fatalf("expected dangerous LogoURL stripped, got %q", b.LogoURL)
	}

	// 6. ResolveSubscriptionURL must reject http://, private hosts, and query/path injection in uuid
	if _, err := ResolveSubscriptionURL("http://provider.acme.example/sub/{uuid}", "abc"); err == nil {
		t.Fatalf("expected http:// subscription template rejected")
	}
	if _, err := ResolveSubscriptionURL("https://127.0.0.1/sub/{uuid}", "abc"); err == nil {
		t.Fatalf("expected loopback subscription template rejected")
	}
	res, err := ResolveSubscriptionURL("https://provider.acme.example/sub?id={uuid}&plan=pro", "abc&admin=1")
	if err == nil && res == "https://provider.acme.example/sub?id=abc&admin=1&plan=pro" {
		t.Fatalf("uuid query injection succeeded: %s", res)
	}
	if _, err := ResolveSubscriptionURL("https://provider.acme.example/sub/{uuid}", "../../etc/passwd"); err == nil {
		t.Fatalf("expected path traversal uuid rejected")
	}
}
