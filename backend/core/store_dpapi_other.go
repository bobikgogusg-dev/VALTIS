//go:build !windows

package core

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
	"strings"
	"sync"
)

const unixStoragePrefix = "VALTIS_LOCAL_V1:"

var (
	storageUTF8BOM = []byte{0xEF, 0xBB, 0xBF}
	localKeyMu     sync.Mutex
)

func isStorageProtected(raw []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, storageUTF8BOM))
	return bytes.HasPrefix(trimmed, []byte(unixStoragePrefix))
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

// loadLocalKey reads .valtis.key safely. NEVER overwrites an existing or unreadable key file;
// only creates a fresh key atomically with O_CREATE|O_EXCL when the file does not exist and createIfMissing is true.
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
			return nil, fmt.Errorf("core store: corrupt local key length (%d bytes); refusing to overwrite", len(b))
		}
		return b, nil
	}
	if !os.IsNotExist(rerr) {
		return nil, fmt.Errorf("core store: cannot read local key: %w", rerr)
	}
	if !createIfMissing {
		return nil, fmt.Errorf("core store: local key missing: %w", rerr)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(kp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			existing, er := os.ReadFile(kp)
			if er != nil {
				return nil, er
			}
			if len(existing) != 32 {
				return nil, fmt.Errorf("core store: concurrent local key invalid length (%d)", len(existing))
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

func protectStorageBytes(plain []byte) ([]byte, error) {
	key, err := loadLocalKey(true)
	if err != nil {
		return nil, fmt.Errorf("storage key init failed: %w", err)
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
	return []byte(unixStoragePrefix + base64.StdEncoding.EncodeToString(sealed)), nil
}

func unprotectStorageBytes(raw []byte) ([]byte, error) {
	s := strings.TrimSpace(string(bytes.TrimPrefix(raw, storageUTF8BOM)))
	if !strings.HasPrefix(s, unixStoragePrefix) {
		if strings.HasPrefix(s, "VALTIS_LOCAL") || strings.HasPrefix(s, "VALTIS_DPAPI") || strings.HasPrefix(s, "VALTIS-DPAPI") {
			return nil, errors.New("core store: unrecognized encrypted header")
		}
		return []byte(s), nil
	}
	enc, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, unixStoragePrefix))
	if err != nil {
		return nil, err
	}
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
		return nil, errors.New("corrupt encrypted storage payload")
	}
	return gcm.Open(nil, enc[:ns], enc[ns:], nil)
}
