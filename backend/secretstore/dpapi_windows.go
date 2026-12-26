//go:build windows

package secretstore

import (
	"bytes"
	"encoding/base64"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var dpapiPrefix = []byte("VALTIS-DPAPI-V1:")

// Protect encrypts sensitive storage bytes with Windows DPAPI (CurrentUser scope, fail-closed).
func Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(plain)),
		Data: &plain[0],
	}
	var outBlob windows.DataBlob
	if err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	cipher := unsafe.Slice(outBlob.Data, outBlob.Size)
	encoded := make([]byte, len(dpapiPrefix)+base64.StdEncoding.EncodedLen(len(cipher)))
	copy(encoded, dpapiPrefix)
	base64.StdEncoding.Encode(encoded[len(dpapiPrefix):], cipher)
	return encoded, nil
}

// Unprotect decrypts DPAPI-protected storage bytes, transparently accepting legacy plaintext JSON for migration.
func Unprotect(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return trimmed, nil
	}
	if !bytes.HasPrefix(trimmed, dpapiPrefix) {
		return raw, nil
	}
	b64 := bytes.TrimSpace(trimmed[len(dpapiPrefix):])
	cipher := make([]byte, base64.StdEncoding.DecodedLen(len(b64)))
	n, err := base64.StdEncoding.Decode(cipher, b64)
	if err != nil {
		return nil, errors.New("secretstore: corrupt DPAPI payload")
	}
	cipher = cipher[:n]
	if len(cipher) == 0 {
		return nil, errors.New("secretstore: empty DPAPI payload")
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(cipher)),
		Data: &cipher[0],
	}
	var outBlob windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	plain := make([]byte, outBlob.Size)
	copy(plain, unsafe.Slice(outBlob.Data, outBlob.Size))
	return plain, nil
}
