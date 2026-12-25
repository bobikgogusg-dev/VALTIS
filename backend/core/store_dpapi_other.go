//go:build !windows

package core

import (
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
)

const unixStoragePrefix = "VALTIS_LOCAL_V1:"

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

func loadOrCreateLocalKey() ([]byte, error) {
	kp, err := localKeyFilePath()
	if err != nil {
		return nil, err
	}
	if b, rerr := os.ReadFile(kp); rerr == nil && len(b) == 32 {
		return b, nil
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := WriteFileAtomic(kp, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func protectStorageBytes(plain []byte) ([]byte, error) {
	key, err := loadOrCreateLocalKey()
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
	s := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(s, unixStoragePrefix) {
		return raw, nil
	}
	enc, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, unixStoragePrefix))
	if err != nil {
		return nil, err
	}
	key, err := loadOrCreateLocalKey()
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
