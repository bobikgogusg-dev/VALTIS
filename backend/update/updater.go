package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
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
	mu                   sync.Mutex
	currentVersion       string
	channelURL           string
	pinnedPubKey         string
	httpClient           *http.Client
	rng                  *rand.Rand
	verifyBinaryFn       func(path string) error
	allowLoopbackForTest bool
}

const maxUpdateBinaryBytes = 256 << 20 // 256 MiB hard cap

func isDisallowedUpdateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func validateUpdateURL(raw string, allowLoopback bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return errors.New("update: invalid URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("update: only https:// URLs are permitted")
	}
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if !allowLoopback {
		if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
			return errors.New("update: disallowed local host")
		}
		if ip := net.ParseIP(h); ip != nil && isDisallowedUpdateIP(ip) {
			return errors.New("update: disallowed private or loopback IP")
		}
	}
	return nil
}

func newSafeUpdateHTTPClient(timeout time.Duration, allowLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !allowLoopback {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil || len(ips) == 0 {
					return nil, fmt.Errorf("update: dns lookup failed: %w", err)
				}
				for _, ip := range ips {
					if isDisallowedUpdateIP(ip.IP) {
						return nil, errors.New("update: blocked private/loopback resolved IP")
					}
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("update: too many redirects")
			}
			return validateUpdateURL(req.URL.String(), allowLoopback)
		},
	}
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
		httpClient:     newSafeUpdateHTTPClient(15*time.Second, false),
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

// EnableTestLoopbackTLS permits https://127.0.0.1 with a custom test TLS client strictly inside `go test` binaries.
func (u *Updater) EnableTestLoopbackTLS(client *http.Client) {
	if !testing.Testing() || client == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.allowLoopbackForTest = true
	u.httpClient = client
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
	allowLoop := u.allowLoopbackForTest
	u.mu.Unlock()

	if ch == "" {
		return CheckResult{CurrentVersion: cur, Message: "Канал обновлений не задан"}, nil
	}
	if err := validateUpdateURL(ch, allowLoop); err != nil {
		return CheckResult{CurrentVersion: cur}, err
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
	// SemVer 2.0.0: a prerelease version has lower precedence than a normal version (1.5.0-rc.1 < 1.5.0),
	// and dot-separated numeric identifiers compare numerically (rc.10 > rc.2).
	switch {
	case preA == "" && preB == "":
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	}
	idsA := strings.Split(preA, ".")
	idsB := strings.Split(preB, ".")
	for i := 0; i < len(idsA) && i < len(idsB); i++ {
		na, errA := strconv.Atoi(idsA[i])
		nb, errB := strconv.Atoi(idsB[i])
		switch {
		case errA == nil && errB == nil:
			if na > nb {
				return 1
			}
			if na < nb {
				return -1
			}
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			if idsA[i] > idsB[i] {
				return 1
			}
			if idsA[i] < idsB[i] {
				return -1
			}
		}
	}
	if len(idsA) > len(idsB) {
		return 1
	}
	if len(idsA) < len(idsB) {
		return -1
	}
	return 0
}

// Apply downloads the binary referenced in manifest, verifies Ed25519 signature + downgrade guard + SHA-256 hash,
// stages with fsync, swaps atomically via rename (safe on running Windows/Linux binaries), and rolls back on failure.
func (u *Updater) Apply(m Manifest, targetBinaryPath string) error {
	u.mu.Lock()
	pub := u.pinnedPubKey
	cur := u.currentVersion
	client := u.httpClient
	verifyFn := u.verifyBinaryFn
	allowLoop := u.allowLoopbackForTest
	u.mu.Unlock()

	if err := VerifyManifest(m, pub); err != nil {
		return err
	}
	if cur != "" && compareSemver(m.Version, cur) <= 0 {
		return fmt.Errorf("update: downgrade/replay rejected (manifest=%s <= current=%s)", m.Version, cur)
	}
	if strings.TrimSpace(m.DownloadURL) == "" || strings.TrimSpace(targetBinaryPath) == "" {
		return errors.New("update: download_url and target path required")
	}
	if err := validateUpdateURL(m.DownloadURL, allowLoop); err != nil {
		return err
	}

	dlClient := client
	if !allowLoop {
		dlClient = newSafeUpdateHTTPClient(180*time.Second, false)
	}
	resp, err := dlClient.Get(m.DownloadURL)
	if err != nil {
		return fmt.Errorf("update: download binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("update: binary HTTP %d", resp.StatusCode)
	}

	limit := int64(maxUpdateBinaryBytes)
	if m.SizeBytes > 0 && m.SizeBytes < limit {
		limit = m.SizeBytes
	}

	dir := filepath.Dir(targetBinaryPath)
	stagedFile, err := os.CreateTemp(dir, ".valtis-update-staged-*")
	if err != nil {
		return err
	}
	stagedPath := stagedFile.Name()
	h := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(stagedFile, h), io.LimitReader(resp.Body, limit+1))
	syncErr := stagedFile.Sync()
	closeErr := stagedFile.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(stagedPath)
		return fmt.Errorf("update: write staged binary failed: %v / %v / %v", copyErr, syncErr, closeErr)
	}
	if written > limit || (m.SizeBytes > 0 && written != m.SizeBytes) {
		_ = os.Remove(stagedPath)
		return fmt.Errorf("%w: binary size mismatch or limit exceeded (got=%d limit=%d)", ErrHashMismatchRolledBack, written, limit)
	}
	_ = os.Chmod(stagedPath, 0o755)

	actualHash := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actualHash, strings.TrimSpace(m.SHA256)) {
		_ = os.Remove(stagedPath)
		return fmt.Errorf("%w: got=%s want=%s", ErrHashMismatchRolledBack, actualHash, m.SHA256)
	}

	// Pre-swap verification on staged file if verifier supports inspecting staged path, otherwise post-swap with rollback.
	backupPath := targetBinaryPath + ".old"
	_ = os.Remove(backupPath)
	hadOrig := false
	if _, statErr := os.Stat(targetBinaryPath); statErr == nil {
		// Atomic rename of running binary to .old works on Windows (unlike overwriting) AND Linux (no ETXTBSY)!
		if err := os.Rename(targetBinaryPath, backupPath); err != nil {
			_ = os.Remove(stagedPath)
			return fmt.Errorf("update: move old binary aside: %w", err)
		}
		hadOrig = true
	}

	if err := os.Rename(stagedPath, targetBinaryPath); err != nil {
		_ = os.Remove(stagedPath)
		if hadOrig {
			_ = os.Rename(backupPath, targetBinaryPath)
		}
		return fmt.Errorf("update: atomic swap failed: %w", err)
	}

	if verifyFn != nil {
		if err := verifyFn(targetBinaryPath); err != nil {
			_ = os.Remove(targetBinaryPath)
			if hadOrig {
				_ = os.Rename(backupPath, targetBinaryPath)
			}
			return fmt.Errorf("%w: %v", ErrInstallFailedRolledBack, err)
		}
	}
	_ = os.Remove(backupPath)
	return nil
}
