//go:build !windows

package secretstore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var (
	unixPrefix = []byte("VALTIS_LOCAL_V1:")
	utf8BOM    = []byte{0xEF, 0xBB, 0xBF}
	localKeyMu sync.Mutex
)

func stripBOMAndSpace(raw []byte) []byte {
	return bytes.TrimSpace(bytes.TrimPrefix(raw, utf8BOM))
}

// IsProtected reports whether raw carries a VALTIS_LOCAL_V1 AES-GCM envelope.
func IsProtected(raw []byte) bool {
	return bytes.HasPrefix(stripBOMAndSpace(raw), unixPrefix)
}

func localKeyFilePath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", herr
		}
		base = filepath.Join(home, ".config")
	}
	dir := filepath.Join(base, "VALTIS_NEXT")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, ".valtis.key"), nil
}

// loadLocalKey reads the 32-byte AES-GCM key. Never overwrites an existing or temporarily unreadable key file.
func loadLocalKey(createIfMissing bool) ([]byte, error) {
	localKeyMu.Lock()
	defer localKeyMu.Unlock()

	kp, err := localKeyFilePath()
	if err != nil {
		return nil, err
	}
	b, rerr := os.ReadFile(kp)
	if rerr == nil {
		if len(b) != 32 {
			return nil, fmt.Errorf("secretstore: corrupt local key length (%d bytes); refusing to overwrite", len(b))
		}
		return b, nil
	}
	if !os.IsNotExist(rerr) {
		return nil, fmt.Errorf("secretstore: failed reading local key: %w", rerr)
	}
	if !createIfMissing {
		return nil, fmt.Errorf("secretstore: local key missing: %w", rerr)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(kp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			// Another process won the first-run race; use its persisted key.
			existing, er := os.ReadFile(kp)
			if er != nil {
				return nil, er
			}
			if len(existing) != 32 {
				return nil, fmt.Errorf("secretstore: concurrent local key invalid length (%d)", len(existing))
			}
			return existing, nil
		}
		return nil, err
	}
	if _, werr := f.Write(key); werr != nil {
		_ = f.Close()
		_ = os.Remove(kp)
		return nil, werr
	}
	if serr := f.Sync(); serr != nil {
		_ = f.Close()
		_ = os.Remove(kp)
		return nil, serr
	}
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(kp)
		return nil, cerr
	}
	return key, nil
}

// Protect encrypts sensitive storage bytes on Linux/macOS/BSD via AES-256-GCM with an owner-only 0600 local key.
func Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	key, err := loadLocalKey(true)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	encoded := make([]byte, len(unixPrefix)+base64.StdEncoding.EncodedLen(len(sealed)))
	copy(encoded, unixPrefix)
	base64.StdEncoding.Encode(encoded[len(unixPrefix):], sealed)
	return encoded, nil
}

// Unprotect decrypts AES-256-GCM encrypted bytes, accepting legacy plaintext JSON for migration.
func Unprotect(raw []byte) ([]byte, error) {
	trimmed := stripBOMAndSpace(raw)
	if len(trimmed) == 0 {
		return trimmed, nil
	}
	if !bytes.HasPrefix(trimmed, unixPrefix) {
		if bytes.HasPrefix(trimmed, []byte("VALTIS_LOCAL")) || bytes.HasPrefix(trimmed, []byte("VALTIS_DPAPI")) || bytes.HasPrefix(trimmed, []byte("VALTIS-DPAPI")) {
			return nil, errors.New("secretstore: unrecognized or corrupt encrypted envelope")
		}
		return trimmed, nil
	}
	b64 := bytes.TrimSpace(trimmed[len(unixPrefix):])
	enc := make([]byte, base64.StdEncoding.DecodedLen(len(b64)))
	n, err := base64.StdEncoding.Decode(enc, b64)
	if err != nil || n == 0 {
		return nil, errors.New("secretstore: corrupt encrypted payload")
	}
	enc = enc[:n]
	key, err := loadLocalKey(false)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(enc) < ns {
		return nil, errors.New("secretstore: truncated encrypted payload")
	}
	return gcm.Open(nil, enc[:ns], enc[ns:], nil)
}
