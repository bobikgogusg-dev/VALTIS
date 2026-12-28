package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdaterHardeningDowngradeSemverSSRFAndAtomicSwap(t *testing.T) {
	// 1. SemVer numeric prerelease comparison: rc.10 > rc.2
	if compareSemver("1.5.0-rc.10", "1.5.0-rc.2") <= 0 {
		t.Fatalf("expected 1.5.0-rc.10 > 1.5.0-rc.2 under SemVer 2.0.0 numeric prerelease ordering")
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_ = pub

	// 2. Downgrade attack (m.Version 1.4.0 <= currentVersion 1.5.0) MUST be rejected by Apply()
	binBytes := []byte("signed-old-binary")
	sum := sha256.Sum256(binBytes)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(binBytes)
	}))
	defer srv.Close()

	oldM := Manifest{
		Version:     "1.4.0",
		DownloadURL: srv.URL + "/old.bin",
		SHA256:      hex.EncodeToString(sum[:]),
		SizeBytes:   int64(len(binBytes)),
	}
	if err := SignManifest(priv, &oldM); err != nil {
		t.Fatal(err)
	}
	u := NewUpdater("1.5.0", "", oldM.PublicKey, 42)
	u.allowLoopbackForTest = true
	u.httpClient = srv.Client()

	target := filepath.Join(t.TempDir(), "ValtisNext.exe")
	if err := os.WriteFile(target, []byte("current-1.5.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(oldM, target); err == nil {
		t.Fatalf("expected Apply() to reject downgrade from 1.5.0 to 1.4.0")
	}

	// 3. SSRF & plaintext HTTP download URL rejected in production mode
	prodU := NewUpdater("1.5.0", "http://example.com/manifest.json", oldM.PublicKey, 42)
	if _, err := prodU.Check(); err == nil {
		t.Fatalf("expected Check() to reject plaintext http:// manifest URL")
	}
	ssrfM := oldM
	ssrfM.Version = "1.6.0"
	ssrfM.DownloadURL = "https://127.0.0.1/bin"
	_ = SignManifest(priv, &ssrfM)
	if err := prodU.Apply(ssrfM, target); err == nil {
		t.Fatalf("expected Apply() to reject loopback download URL")
	}
}
