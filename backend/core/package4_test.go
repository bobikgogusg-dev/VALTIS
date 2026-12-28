package core

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"valtis-next/backend/routing"
)

func TestPackage4BackupWebDAVLANShareAndRawJSON(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	svc := NewCoreService(nil)

	sampleURI := "vless://11111111-2222-3333-4444-555555555555@198.51.100.77:443?encryption=none&security=tls&sni=raw.example.com#Poland%20Raw"
	if _, err := svc.ImportProfiles(sampleURI); err != nil {
		t.Fatalf("ImportProfiles failed: %v", err)
	}
	profs := svc.GetProfiles()
	if len(profs) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profs))
	}
	pid := profs[0].ID

	// 1. Raw JSON Editor: get, preview, validate invalid reject, save valid edit
	outJSON, err := svc.GetProfileOutboundJSON(pid)
	if err != nil || !strings.Contains(outJSON, "198.51.100.77") {
		t.Fatalf("GetProfileOutboundJSON failed: %v %s", err, outJSON)
	}
	fullJSON, err := svc.PreviewProfileFullSingBoxJSON(pid)
	if err != nil || !strings.Contains(fullJSON, `"outbounds"`) {
		t.Fatalf("PreviewProfileFullSingBoxJSON failed: %v", err)
	}
	if _, err := svc.SaveProfileOutboundJSON(pid, `{"type":"nonexistent_proto","server":"1.2.3.4"}`); err == nil {
		t.Fatalf("expected sing-box 1.14 validation error for unknown outbound type")
	}
	editedJSON := strings.ReplaceAll(outJSON, "198.51.100.77", "198.51.100.88")
	updatedProf, err := svc.SaveProfileOutboundJSON(pid, editedJSON)
	if err != nil || updatedProf.Address != "198.51.100.88" {
		t.Fatalf("SaveProfileOutboundJSON valid edit failed: %+v err=%v", updatedProf, err)
	}

	// 2. Full Backup / Restore roundtrip + WebDAV Push & Pull
	_, _ = svc.SaveUserRoutingRules([]routing.Rule{
		{ID: "u1", Type: routing.RuleDomainSuffix, Value: "corp.internal", Action: routing.ActionDirect},
	})
	rawBackup, err := svc.ExportBackupJSON()
	if err != nil || !strings.Contains(rawBackup, "198.51.100.88") || !strings.Contains(rawBackup, "corp.internal") {
		t.Fatalf("ExportBackupJSON missing data: %v", err)
	}

	// Mock WebDAV server with Basic Auth
	var mu sync.Mutex
	stored := map[string][]byte{}
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "valtis" || p != "secret-app-pass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			stored[r.URL.Path] = b
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			b, exists := stored[r.URL.Path]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davSrv.Close()
	allowLoopbackWebDAVForTest = true
	defer func() { allowLoopbackWebDAVForTest = false }()

	badCfg := WebDAVConfig{URL: davSrv.URL + "/valtis/", Username: "valtis", Password: "wrong"}
	if _, err := svc.WebDAVSyncPush(badCfg); err == nil {
		t.Fatalf("expected 401 error with bad WebDAV password")
	}
	goodCfg := WebDAVConfig{URL: davSrv.URL + "/valtis/", Username: "valtis", Password: "secret-app-pass", Filename: "my-backup.json"}
	if msg, err := svc.WebDAVSyncPush(goodCfg); err != nil || msg == "" {
		t.Fatalf("WebDAVSyncPush failed: %v", err)
	}

	// Restore into a fresh CoreService via WebDAVSyncPull
	svc2 := NewCoreService(nil)
	sum, err := svc2.WebDAVSyncPull(goodCfg)
	if err != nil || sum.Profiles != 1 || sum.UserRules != 1 {
		t.Fatalf("WebDAVSyncPull failed: sum=%+v err=%v", sum, err)
	}
	if svc2.GetProfiles()[0].Address != "198.51.100.88" {
		t.Fatalf("restored profile address mismatch: %+v", svc2.GetProfiles()[0])
	}

	// 3. LAN Sharing Wizard
	info, err := svc.SetAllowLANSharing(true)
	if err != nil || !info.AllowLAN || !strings.HasPrefix(info.QRDataURL, "data:image/png;base64,") {
		t.Fatalf("SetAllowLANSharing failed: %+v err=%v", info, err)
	}
	if info.HTTPPort <= 0 || info.SOCKS5Port <= 0 {
		t.Fatalf("invalid LAN ports: %+v", info)
	}
}
