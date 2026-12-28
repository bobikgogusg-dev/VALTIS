package core

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"valtis-next/backend/state"
)

func TestStoreDPAPIMigrationVLESSTCPEditAndReadOnlyGuard(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "valtis_next_data.json")

	// 1. Seed a legacy plaintext valtis_next_data.json with an edited VLESS TCP profile (no transport field)
	legacy := persistedData{
		ActiveProfileID: "p-vless-tcp",
		Profiles: []Profile{{
			ID:       "p-vless-tcp",
			Name:     "Edited VLESS TCP",
			Protocol: "vless",
			Address:  "203.0.113.99",
			Port:     443,
			RawURI:   "vless://11111111-1111-1111-1111-111111111111@198.51.100.1:443?security=tls&sni=old.example.com#Old",
			Outbound: map[string]any{
				"type":        "vless",
				"tag":         "proxy",
				"server":      "203.0.113.99",
				"server_port": 443,
				"uuid":        "22222222-2222-2222-2222-222222222222",
			},
		}},
		Settings: DefaultClientSettings(),
	}
	raw, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(storePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	eng := NewSingBoxEngine(state.NewStateService())
	svc := NewCoreService(eng)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// Verify immediate encryption migration on startup
	afterBytes, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !bytes.HasPrefix(afterBytes, []byte("VALTIS_DPAPI_V1:")) {
		t.Fatalf("expected immediate DPAPI migration on AttachStorage, got prefix %q", string(afterBytes[:min(24, len(afterBytes))]))
	}
	if bytes.Contains(afterBytes, []byte("22222222-2222-2222-2222-222222222222")) {
		t.Fatalf("plaintext UUID still on disk after AttachStorage migration")
	}

	// Verify edited VLESS TCP Outbound was NOT overwritten by stale RawURI
	profs := svc.GetProfiles()
	if len(profs) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profs))
	}
	if srv, _ := profs[0].Outbound["server"].(string); srv != "203.0.113.99" {
		t.Fatalf("edited VLESS TCP outbound server was overwritten by RawURI: got %q want 203.0.113.99", srv)
	}

	// Verify AttachStorage on a new empty path resets in-memory profiles instead of leaking previous store
	emptyPath := filepath.Join(t.TempDir(), "fresh.json")
	if err := svc.AttachStorage(emptyPath); err != nil {
		t.Fatalf("AttachStorage(empty) failed: %v", err)
	}
	if got := len(svc.GetProfiles()); got != 0 {
		t.Fatalf("expected 0 profiles after switching AttachStorage to empty path, got %d", got)
	}

	// Verify unreadable directory-as-file triggers storageReadOnlyErr so SaveWindowSize does not wipe
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	badDirPath := filepath.Join(t.TempDir(), "locked_as_dir")
	if err := os.MkdirAll(badDirPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := svc2.AttachStorage(badDirPath); err == nil {
		t.Fatalf("expected ReadFile error when storagePath is a directory")
	}
	svc2.mu.RLock()
	roErr := svc2.storageReadOnlyErr
	svc2.mu.RUnlock()
	if roErr == "" {
		t.Fatalf("expected storageReadOnlyErr set on ReadFile failure to prevent subsequent overwrite")
	}
}
