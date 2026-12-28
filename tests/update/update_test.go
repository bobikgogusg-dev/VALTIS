package update_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"valtis-next/backend/update"
)

func TestSignedAutoUpdateSuccessForgedSigAndCorruptRollback(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	_, priv, _ := ed25519.GenerateKey(rng)
	_, attackerPriv, _ := ed25519.GenerateKey(rand.New(rand.NewSource(999)))

	goodBinary := []byte("VALTIS_NEXT_V2_CLEAN_BINARY_PAYLOAD")
	goodSum := sha256.Sum256(goodBinary)
	goodHex := hex.EncodeToString(goodSum[:])

	serveCorrupt := false
	var manifestBytes []byte
	mux := http.NewServeMux()
	mux.HandleFunc("/bin", func(w http.ResponseWriter, _ *http.Request) {
		if serveCorrupt {
			_, _ = w.Write([]byte("CORRUPTED_TRUNCATED_BINARY"))
			return
		}
		_, _ = w.Write(goodBinary)
	})
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(manifestBytes)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	manifest := update.Manifest{
		Version:      "2.0.0",
		ReleasedAt:   "2026-12-13T16:00:00Z",
		DownloadURL:  srv.URL + "/bin",
		SHA256:       goodHex,
		SizeBytes:    int64(len(goodBinary)),
		ReleaseNotes: "Security & WFP update",
	}
	if err := update.SignManifest(priv, &manifest); err != nil {
		t.Fatal(err)
	}
	manifestBytes, _ = json.Marshal(manifest)

	// 0. Plaintext HTTP and un-authorized loopback SSRF MUST be rejected by default production Updater
	uStrict := update.NewUpdater("1.0.0", "http://example.com/manifest.json", manifest.PublicKey, 42)
	if _, err := uStrict.Check(); err == nil {
		t.Fatal("expected plaintext http:// manifest URL to be rejected")
	}
	uSSRF := update.NewUpdater("1.0.0", srv.URL+"/manifest.json", manifest.PublicKey, 42)
	if _, err := uSSRF.Check(); err == nil {
		t.Fatal("expected default Updater to reject loopback SSRF URL")
	}

	// 1. Signed manifest check + successful update over HTTPS TLS
	u := update.NewUpdater("1.0.0", srv.URL+"/manifest.json", manifest.PublicKey, 42)
	u.EnableTestLoopbackTLS(srv.Client())
	res, err := u.Check()
	if err != nil || !res.Verified || !res.UpdateAvailable || res.LatestVersion != "2.0.0" {
		t.Fatalf("Check failed: res=%+v err=%v", res, err)
	}

	targetPath := filepath.Join(t.TempDir(), "ValtisNext.exe")
	origBinary := []byte("VALTIS_NEXT_V1_ORIGINAL")
	if err := os.WriteFile(targetPath, origBinary, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(*res.Manifest, targetPath); err != nil {
		t.Fatalf("Apply valid signed update failed: %v", err)
	}
	got, _ := os.ReadFile(targetPath)
	if !bytes.Equal(got, goodBinary) {
		t.Fatalf("binary not updated cleanly: got %q", string(got))
	}

	// 2. Forged signature rejected
	forged := manifest
	_ = update.SignManifest(attackerPriv, &forged)
	forged.PublicKey = manifest.PublicKey
	if err := u.Apply(forged, targetPath); !errors.Is(err, update.ErrInvalidManifestSignature) {
		t.Fatalf("expected ErrInvalidManifestSignature for forged manifest, got %v", err)
	}

	// 3. Corrupted binary download -> SHA-256 mismatch -> original binary preserved untouched
	_ = os.WriteFile(targetPath, origBinary, 0o755)
	serveCorrupt = true
	if err := u.Apply(manifest, targetPath); !errors.Is(err, update.ErrHashMismatchRolledBack) {
		t.Fatalf("expected ErrHashMismatchRolledBack, got %v", err)
	}
	afterCorrupt, _ := os.ReadFile(targetPath)
	if !bytes.Equal(afterCorrupt, origBinary) {
		t.Fatalf("original binary modified despite SHA-256 mismatch: got %q", string(afterCorrupt))
	}

	// 4. Failed post-install health check -> automatic rollback to original binary
	serveCorrupt = false
	u.SetPostInstallVerifier(func(_ string) error {
		return errors.New("simulated boot crash")
	})
	if err := u.Apply(manifest, targetPath); !errors.Is(err, update.ErrInstallFailedRolledBack) {
		t.Fatalf("expected ErrInstallFailedRolledBack, got %v", err)
	}
	afterRollback, _ := os.ReadFile(targetPath)
	if !bytes.Equal(afterRollback, origBinary) {
		t.Fatalf("rollback failed to restore original binary: got %q", string(afterRollback))
	}

	// 5. Background check jitter in [22h..26h], deterministic
	d := u.NextCheckInterval()
	if d < 22*time.Hour || d > 26*time.Hour {
		t.Fatalf("background check interval outside 24h +/- 2h: %v", d)
	}
}
