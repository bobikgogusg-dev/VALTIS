//go:build !windows

package secretstore

// Protect returns bytes unchanged on non-Windows OSes (files remain protected by 0600 owner-only permissions).
func Protect(plain []byte) ([]byte, error) {
	return plain, nil
}

// Unprotect returns bytes unchanged on non-Windows OSes.
func Unprotect(raw []byte) ([]byte, error) {
	return raw, nil
}
