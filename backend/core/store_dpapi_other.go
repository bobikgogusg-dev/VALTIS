//go:build !windows

package core

func protectStorageBytes(plain []byte) ([]byte, error) {
	return plain, nil
}

func unprotectStorageBytes(raw []byte) ([]byte, error) {
	return raw, nil
}
