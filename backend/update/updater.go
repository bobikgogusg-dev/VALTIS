package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidManifestSignature = errors.New("update: invalid Ed25519 manifest signature")
	ErrHashMismatchRolledBack   = errors.New("update: binary SHA-256 mismatch (rolled back)")
	ErrInstallFailedRolledBack  = errors.New("update: post-install verification failed (rolled back)")
)

// Manifest describes a signed provider/VALTIS release update.
type Manifest struct {
	Version      string `json:"version"`
	ReleasedAt   string `json:"released_at"`
	DownloadURL  string `json:"download_url"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
	ReleaseNotes string `json:"release_notes,omitempty"`
	PublicKey    string `json:"public_key,omitempty"`
	Signature    string `json:"signature,omitempty"`
}

// CheckResult summarizes an update check against update_channel.
type CheckResult struct {
	CurrentVersion  string    `json:"currentVersion"`
	LatestVersion   string    `json:"latestVersion"`
	UpdateAvailable bool      `json:"updateAvailable"`
	Verified        bool      `json:"verified"`
	Manifest        *Manifest `json:"manifest,omitempty"`
	Message         string    `json:"message"`
}

func canonicalManifestBytes(m Manifest) ([]byte, error) {
	cp := m
	cp.Signature = ""
	return json.Marshal(cp)
}

// SignManifest signs m with the provider's Ed25519 private key.
func SignManifest(priv ed25519.PrivateKey, m *Manifest) error {
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("update: invalid ed25519 private key")
	}
	pub := priv.Public().(ed25519.PublicKey)
	m.PublicKey = base64.StdEncoding.EncodeToString(pub)
	payload, err := canonicalManifestBytes(*m)
	if err != nil {
		return err
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload))
	return nil
}

// VerifyManifest validates the Ed25519 signature of m strictly against pinnedPubKey
// (NEVER accepts untrusted self-signed m.PublicKey when pinnedPubKey is empty!).
func VerifyManifest(m Manifest, pinnedPubKey string) error {
	pubStr := strings.TrimSpace(pinnedPubKey)
	if pubStr == "" {
		return ErrInvalidManifestSignature
	}
	pubBytes, err := base64.StdEncoding.DecodeString(pubStr)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return ErrInvalidManifestSignature
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return ErrInvalidManifestSignature
	}
	payload, err := canonicalManifestBytes(m)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), payload, sigBytes) {
		return ErrInvalidManifestSignature
	}
	return nil
}

// Updater checks signed manifests, downloads binaries, verifies SHA-256, installs atomically,
// and rolls back automatically on hash mismatch or verification failure.
type Updater struct {
	mu             sync.Mutex
	currentVersion string
	channelURL     string
	pinnedPubKey   string
	httpClient     *http.Client
	rng            *rand.Rand
	verifyBinaryFn func(path string) error
}

// NewUpdater creates an Updater with deterministic 24h +/- 2h background check jitter.
func NewUpdater(currentVersion, channelURL, pinnedPubKey string, seed int64) *Updater {
	if seed == 0 {
		seed = 42
	}
	return &Updater{
		currentVersion: currentVersion,
		channelURL:     strings.TrimSpace(channelURL),
		pinnedPubKey:   strings.TrimSpace(pinnedPubKey),
		httpClient:     &http.Client{Timeout: 15 * time.Second},
		rng:            rand.New(rand.NewSource(seed)),
	}
}

// SetChannel updates the manifest URL and pinned Ed25519 public key (from Provider Config).
func (u *Updater) SetChannel(channelURL, pinnedPubKey string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.channelURL = strings.TrimSpace(channelURL)
	u.pinnedPubKey = strings.TrimSpace(pinnedPubKey)
}

// SetPostInstallVerifier injects a health-check callback run before finalizing the swap.
func (u *Updater) SetPostInstallVerifier(fn func(path string) error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.verifyBinaryFn = fn
}

// NextCheckInterval returns a deterministic jittered 24h +/- 2h background check delay (Invariant #1 and #4).
func (u *Updater) NextCheckInterval() time.Duration {
	u.mu.Lock()
	defer u.mu.Unlock()
	jitterSec := u.rng.Int63n(4*3600) - 2*3600
	return time.Duration(24*3600+jitterSec) * time.Second
}

// Check downloads and verifies the signed update manifest from update_channel.
func (u *Updater) Check() (CheckResult, error) {
	u.mu.Lock()
	ch := u.channelURL
	pub := u.pinnedPubKey
	cur := u.currentVersion
	client := u.httpClient
	u.mu.Unlock()

	if ch == "" {
		return CheckResult{CurrentVersion: cur, Message: "Канал обновлений не задан"}, nil
	}
	resp, err := client.Get(ch)
	if err != nil {
		return CheckResult{CurrentVersion: cur}, fmt.Errorf("update: fetch manifest: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckResult{CurrentVersion: cur}, fmt.Errorf("update: manifest HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return CheckResult{CurrentVersion: cur}, err
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return CheckResult{CurrentVersion: cur}, fmt.Errorf("update: invalid manifest json: %w", err)
	}
	if err := VerifyManifest(m, pub); err != nil {
		return CheckResult{CurrentVersion: cur, Verified: false, Message: err.Error()}, err
	}
	avail := compareSemver(m.Version, cur) > 0
	msg := "Установлена актуальная версия"
	if avail {
		msg = fmt.Sprintf("Доступно подписанное обновление %s", m.Version)
	}
	return CheckResult{
		CurrentVersion:  cur,
		LatestVersion:   m.Version,
		UpdateAvailable: avail,
		Verified:        true,
		Manifest:        &m,
		Message:         msg,
	}, nil
}

func compareSemver(a, b string) int {
	parse := func(v string) ([4]int, string) {
		v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
		if idx := strings.IndexByte(v, '+'); idx >= 0 {
			v = v[:idx]
		}
		pre := ""
		if idx := strings.IndexByte(v, '-'); idx >= 0 {
			pre = v[idx+1:]
			v = v[:idx]
		}
		var parts [4]int
		for i, seg := range strings.Split(v, ".") {
			if i >= 4 {
				break
			}
			n, _ := strconv.Atoi(strings.TrimSpace(seg))
			parts[i] = n
		}
		return parts, pre
	}
	pa, preA := parse(a)
	pb, preB := parse(b)
	for i := 0; i < 4; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	// SemVer 2.0.0: a prerelease version has lower precedence than a normal version (1.5.0-rc.1 < 1.5.0).
	switch {
	case preA == "" && preB == "":
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	case preA > preB:
		return 1
	case preA < preB:
		return -1
	default:
		return 0
	}
}

// Apply downloads the binary referenced in manifest, verifies Ed25519 signature + SHA-256 hash,
// backs up targetBinaryPath, swaps atomically, and rolls back cleanly on any verification failure.
func (u *Updater) Apply(m Manifest, targetBinaryPath string) error {
	u.mu.Lock()
	pub := u.pinnedPubKey
	client := u.httpClient
	verifyFn := u.verifyBinaryFn
	u.mu.Unlock()

	if err := VerifyManifest(m, pub); err != nil {
		return err
	}
	if strings.TrimSpace(m.DownloadURL) == "" || strings.TrimSpace(targetBinaryPath) == "" {
		return errors.New("update: download_url and target path required")
	}

	resp, err := client.Get(m.DownloadURL)
	if err != nil {
		return fmt.Errorf("update: download binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("update: binary HTTP %d", resp.StatusCode)
	}

	stagedPath := targetBinaryPath + ".staged"
	backupPath := targetBinaryPath + ".bak"
	f, err := os.OpenFile(stagedPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), resp.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(stagedPath)
		return fmt.Errorf("update: write staged binary failed: %v / %v", copyErr, closeErr)
	}

	actualHash := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actualHash, strings.TrimSpace(m.SHA256)) {
		_ = os.Remove(stagedPath)
		return fmt.Errorf("%w: got=%s want=%s", ErrHashMismatchRolledBack, actualHash, m.SHA256)
	}

	// Backup existing binary so any failure rolls back cleanly
	origBytes, origErr := os.ReadFile(targetBinaryPath)
	if origErr == nil {
		if err := os.WriteFile(backupPath, origBytes, 0o755); err != nil {
			_ = os.Remove(stagedPath)
			return err
		}
	}

	stagedBytes, err := os.ReadFile(stagedPath)
	if err != nil {
		_ = os.Remove(stagedPath)
		return err
	}
	if err := os.WriteFile(targetBinaryPath, stagedBytes, 0o755); err != nil {
		_ = os.Remove(stagedPath)
		if origErr == nil {
			_ = os.WriteFile(targetBinaryPath, origBytes, 0o755)
		}
		return err
	}
	_ = os.Remove(stagedPath)

	// Optional post-install health check: if it fails, roll back immediately!
	if verifyFn != nil {
		if err := verifyFn(targetBinaryPath); err != nil {
			if origErr == nil {
				_ = os.WriteFile(targetBinaryPath, origBytes, 0o755)
			}
			_ = os.Remove(backupPath)
			return fmt.Errorf("%w: %v", ErrInstallFailedRolledBack, err)
		}
	}
	_ = os.Remove(backupPath)
	return nil
}
