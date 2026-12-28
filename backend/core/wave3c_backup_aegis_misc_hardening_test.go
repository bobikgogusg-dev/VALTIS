package core

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/protocols/aegis"
)

func TestWebDAVAndImportBackupHardening(t *testing.T) {
	// 10m3: WebDAV must reject plaintext HTTP, SSRF private/loopback, and path traversal filenames
	for _, bad := range []WebDAVConfig{
		{URL: "http://webdav.example.com/VALTIS/", Filename: "backup.json"},
		{URL: "https://127.0.0.1/VALTIS/", Filename: "backup.json"},
		{URL: "https://169.254.169.254/latest/", Filename: "backup.json"},
		{URL: "https://webdav.example.com/VALTIS/", Filename: "../../etc/passwd"},
	} {
		if _, err := resolveWebDAVTargetURL(bad); err == nil {
			t.Fatalf("10m3: resolveWebDAVTargetURL allowed unsafe config %+v", bad)
		}
	}

	// 10m4: ImportBackupJSON MUST force SendHWID=true, strip unsafe SVG icons, avoid auto-LTE activeProfileID,
	// and persist RoutingProfile across disk reload!
	dir := t.TempDir()
	storePath := filepath.Join(dir, "backup_test.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	evilSVG := "img:data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg onload="alert(1)"><script>evil()</script></svg>`))
	bundle := BackupBundle{
		FormatVersion: 1,
		AppVersion:    "1.5.0",
		Profiles: []Profile{
			{ID: "p-lte", Name: "LTE-AUTO Mobile", Protocol: "vless", Address: "198.51.100.1", Port: 443, CustomIcon: evilSVG},
			{ID: "p-eu", Name: "Germany Direct", Protocol: "vless", Address: "198.51.100.2", Port: 443},
		},
		ActiveProfileID: "",
		Settings: ClientSettings{
			MixedPort: 2080,
			Mode:      "proxy",
			SendHWID:  false,
		},
		RoutingProfile: "global",
	}
	raw, _ := json.Marshal(bundle)
	if _, err := svc.ImportBackupJSON(string(raw)); err != nil {
		t.Fatalf("ImportBackupJSON failed: %v", err)
	}
	if !svc.GetSettings().SendHWID {
		t.Fatalf("10m4: ImportBackupJSON allowed disabling mandatory SendHWID")
	}
	if svc.GetActiveProfileID() == "p-lte" {
		t.Fatalf("10m4: ImportBackupJSON auto-selected LTE profile as activeProfileID")
	}
	for _, p := range svc.GetProfiles() {
		if p.ID == "p-lte" && p.CustomIcon != "" {
			t.Fatalf("10m4: ImportBackupJSON kept unsafe SVG CustomIcon: %q", p.CustomIcon)
		}
	}
	// Reload from disk and verify RoutingProfile persisted (10m13)
	svc2 := NewCoreService(nil)
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload AttachStorage: %v", err)
	}
	if got := string(svc2.GetRoutingState().ActiveProfile); got != "global" {
		t.Fatalf("10m13: ImportBackupJSON lost RoutingProfile after reload, got %q", got)
	}
}

func TestAegisLockedIPDoesNotOverwriteGlobalConfigAndQRBounds(t *testing.T) {
	dir := t.TempDir()
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(filepath.Join(dir, "aegis_test.json")); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	// 10m1: Connecting/starting autopilot on a hide-server-ip=1 valtis-aegis:// profile
	// MUST NOT overwrite global s.aegisCfg with the secret server IP!
	cfg := aegis.DefaultConfig()
	cfg.Server = "198.51.100.99"
	cfg.UUID = "11111111-1111-1111-1111-111111111111"
	cfg.PublicKey = "test-public-key-1234567890"
	uri, err := aegis.EncodeURI(cfg)
	if err != nil {
		t.Fatalf("EncodeURI: %v", err)
	}
	svc.mu.Lock()
	svc.subscriptions = []Subscription{{ID: "sub-locked", Name: "Secret Sub", HideServerIP: true}}
	svc.profiles = []Profile{{ID: "p-aegis", SubID: "sub-locked", Name: "Secret Aegis", Protocol: "valtis-aegis", Address: "198.51.100.99", Port: 443, RawURI: uri}}
	svc.activeProfileID = "p-aegis"
	svc.runningProfileID = "p-aegis"
	svc.mu.Unlock()

	svc.startAegisAutopilot(svc.profiles[0], aegisProxyTransport{})
	svc.stopAegisAutopilot()

	if gotSrv := svc.GetAegisConfig().Server; strings.Contains(gotSrv, "198.51.100.99") {
		t.Fatalf("10m1: hide-server-ip=1 valtis-aegis profile leaked Server IP into global GetAegisConfig(): %q", gotSrv)
	}

	// 12m4: ScanQRFromBase64Image MUST reject oversized (>12 MB) base64 payload before decoding
	hugeB64 := strings.Repeat("A", 18*1024*1024)
	if _, err := svc.ScanQRFromBase64Image(hugeB64); err == nil || !strings.Contains(strings.ToLower(err.Error()), "размер") {
		t.Fatalf("12m4: expected size limit error for oversized QR base64 input, got %v", err)
	}
}
