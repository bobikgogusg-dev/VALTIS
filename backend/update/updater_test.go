package update

import (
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
)

func TestUpdaterCoreAndErrorPaths(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.New(rand.NewSource(42)))
	payload := []byte("update-bin-v2")
	sum := sha256.Sum256(payload)

	var mBytes []byte
	mux := http.NewServeMux()
	mux.HandleFunc("/bin", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	})
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(mBytes)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	m := Manifest{
		Version:     "2.0.0",
		DownloadURL: srv.URL + "/bin",
		SHA256:      hex.EncodeToString(sum[:]),
	}
	if err := SignManifest(priv, &m); err != nil {
		t.Fatal(err)
	}
	mBytes, _ = json.Marshal(m)

	// Empty channel -> clean no-op
	u := NewUpdater("1.0.0", "", "", 0)
	u.allowLoopbackForTest = true
	u.httpClient = srv.Client()
	if res, err := u.Check(); err != nil || res.UpdateAvailable {
		t.Fatalf("empty channel Check failed: %+v err=%v", res, err)
	}

	u.SetChannel(srv.URL+"/manifest.json", m.PublicKey)
	res, err := u.Check()
	if err != nil || !res.UpdateAvailable || !res.Verified {
		t.Fatalf("Check failed: %+v err=%v", res, err)
	}

	dst := filepath.Join(t.TempDir(), "app.exe")
	_ = os.WriteFile(dst, []byte("v1"), 0o755)
	if err := u.Apply(*res.Manifest, dst); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	// Rollback on post-install verifier failure
	u.SetPostInstallVerifier(func(_ string) error { return errors.New("verify failed") })
	if err := u.Apply(*res.Manifest, dst); !errors.Is(err, ErrInstallFailedRolledBack) {
		t.Fatalf("expected ErrInstallFailedRolledBack, got %v", err)
	}

	// Bad key, bad signature, empty download URL, and SHA-256 mismatch
	if err := SignManifest([]byte("short"), &Manifest{}); err == nil {
		t.Fatal("expected error for short ed25519 key")
	}
	bad := m
	bad.Version = "9.9.9"
	if err := VerifyManifest(bad, m.PublicKey); !errors.Is(err, ErrInvalidManifestSignature) {
		t.Fatalf("expected ErrInvalidManifestSignature, got %v", err)
	}
	mBadHash := Manifest{Version: "2.0.1", DownloadURL: srv.URL + "/bin", SHA256: "0000000000000000000000000000000000000000000000000000000000000000"}
	_ = SignManifest(priv, &mBadHash)
	u.SetPostInstallVerifier(nil)
	if err := u.Apply(mBadHash, dst); !errors.Is(err, ErrHashMismatchRolledBack) {
		t.Fatalf("expected ErrHashMismatchRolledBack, got %v", err)
	}
	mEmpty := Manifest{Version: "2.0.2"}
	_ = SignManifest(priv, &mEmpty)
	if err := u.Apply(mEmpty, dst); err == nil {
		t.Fatal("expected error for empty download_url")
	}
	if d := u.NextCheckInterval(); d < 22*time.Hour || d > 26*time.Hour {
		t.Fatalf("interval out of 24h +/- 2h: %v", d)
	}
}
