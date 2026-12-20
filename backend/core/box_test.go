package core

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"math/rand"
	"testing"

	"valtis-next/backend/state"
)

func genPubB64(t *testing.T, seed int64) string {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.New(rand.NewSource(seed)))
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
}

func TestSingBoxParsesAllCustomAndStandardProtocols(t *testing.T) {
	pub := genPubB64(t, 42)
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

	uris := []string{
		"valtis-aegis://11111111-2222-3333-4444-555555555555@127.0.0.1:443?pbk=" + pub + "&psk=" + psk + "&seed=42&gear=xhttp-reality#DE-Aegis",
		"valtis-aegis://11111111-2222-3333-4444-555555555555@127.0.0.1:443?pbk=" + pub + "&gear=vision-reality#PL-Aegis-Vision",
		"anytls://secretpass@127.0.0.1:443?sni=www.microsoft.com#FI-AnyTLS",
		"vless://11111111-2222-3333-4444-555555555555@127.0.0.1:443?security=reality&sni=www.microsoft.com&pbk=" + pub + "&sid=0102#NL-Reality",
		"ss://YWVzLTI1Ni1nY206cGFzczEyMw@127.0.0.1:8388#FI-SS",
		"hy2://secretpass@127.0.0.1:443?sni=example.com#FR-HY2",
	}

	for _, uri := range uris {
		p, err := ParseURI(uri)
		if err != nil {
			t.Fatalf("ParseURI(%s) failed: %v", uri, err)
		}
		raw, err := BuildSingBoxJSON(RuntimeConfig{
			Profile:    p,
			Mode:       "proxy",
			MixedPort:  29100,
			KillSwitch: true,
			DNSMode:    "doh",
			SplitProcs: []string{"steam.exe"},
		})
		if err != nil {
			t.Fatalf("BuildSingBoxJSON(%s) failed: %v", p.Protocol, err)
		}
		if _, err := ParseSingBoxOptions(context.Background(), raw); err != nil {
			t.Fatalf("ParseSingBoxOptions(%s) failed: %v", p.Protocol, err)
		}
	}
}

func TestCoreServiceLiveStartStopAndSettings(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	hookHits := 0
	svc.Engine().AddStateHook(func(st state.ConnectionState, cfg RuntimeConfig) error {
		hookHits++
		return nil
	})

	pub := genPubB64(t, 77)
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	uri := "valtis-aegis://11111111-2222-3333-4444-555555555555@127.0.0.1:443?pbk=" + pub + "&psk=" + psk + "&seed=42&gear=vision-reality#Germany-Aegis"

	cfg := svc.GetSettings()
	cfg.MixedPort = 29188
	cfg.Mode = "proxy"
	svc.UpdateSettings(cfg)

	m, err := svc.StartProfile(uri)
	if err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	if m.State != state.StateConnected || m.Protocol != "valtis-aegis" {
		t.Fatalf("unexpected metrics after start: %+v", m)
	}
	st, err := svc.GetState()
	if err != nil || st.State != state.StateConnected {
		t.Fatalf("expected CONNECTED state, got %+v %v", st, err)
	}
	if len(svc.GetLogs()) == 0 {
		t.Fatal("expected non-empty core logs")
	}

	// Custom icon preservation across re-import
	profs := svc.GetProfiles()
	if len(profs) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profs))
	}
	if _, err := svc.SetProfileIcon(profs[0].ID, "flag:PL"); err != nil {
		t.Fatalf("SetProfileIcon failed: %v", err)
	}
	if _, err := svc.ImportProfiles(uri); err != nil {
		t.Fatalf("re-import failed: %v", err)
	}
	if svc.GetProfiles()[0].CustomIcon != "flag:PL" {
		t.Fatalf("custom icon lost on refresh: %+v", svc.GetProfiles()[0])
	}
	if _, err := svc.SetProfileIcon(profs[0].ID, "bad:format"); err == nil {
		t.Fatal("expected error for unsupported custom icon format")
	}

	if err := svc.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if hookHits < 2 {
		t.Fatalf("expected platform hook on start + stop, got %d", hookHits)
	}
	if svc.GetActiveProfileID() != profs[0].ID {
		t.Fatal("active profile id mismatch")
	}
	if err := svc.SelectProfile("missing"); err == nil {
		t.Fatal("expected error for missing profile")
	}
	if _, err := svc.StartProfile(""); err == nil {
		t.Fatal("expected error for empty StartProfile")
	}
}
