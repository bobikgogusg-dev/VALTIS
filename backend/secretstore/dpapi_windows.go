//go:build windows

package secretstore

import (
	"bytes"
	"encoding/base64"
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dpapiPrefix       = []byte("VALTIS_DPAPI_V1:")
	dpapiLegacyPrefix = []byte("VALTIS-DPAPI-V1:")
	utf8BOM           = []byte{0xEF, 0xBB, 0xBF}
)

func stripBOMAndSpace(raw []byte) []byte {
	trimmed := bytes.TrimPrefix(raw, utf8BOM)
	return bytes.TrimSpace(trimmed)
}

// IsProtected reports whether raw already carries a valid VALTIS DPAPI envelope prefix.
func IsProtected(raw []byte) bool {
	trimmed := stripBOMAndSpace(raw)
	return bytes.HasPrefix(trimmed, dpapiPrefix) || bytes.HasPrefix(trimmed, dpapiLegacyPrefix)
}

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
	err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob)
	runtime.KeepAlive(plain)
	runtime.KeepAlive(&inBlob)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	cipher := unsafe.Slice(outBlob.Data, outBlob.Size)
	encoded := make([]byte, len(dpapiPrefix)+base64.StdEncoding.EncodedLen(len(cipher)))
	copy(encoded, dpapiPrefix)
	base64.StdEncoding.Encode(encoded[len(dpapiPrefix):], cipher)
	return encoded, nil
}

// Unprotect decrypts DPAPI-protected storage bytes, accepting canonical VALTIS_DPAPI_V1: and
// legacy VALTIS-DPAPI-V1: envelopes as well as legacy plaintext JSON for transparent migration.
// Corrupted DPAPI envelopes fail closed with an error (never returned as raw bytes).
func Unprotect(raw []byte) ([]byte, error) {
	trimmed := stripBOMAndSpace(raw)
	if len(trimmed) == 0 {
		return trimmed, nil
	}
	var b64 []byte
	switch {
	case bytes.HasPrefix(trimmed, dpapiPrefix):
		b64 = bytes.TrimSpace(trimmed[len(dpapiPrefix):])
	case bytes.HasPrefix(trimmed, dpapiLegacyPrefix):
		b64 = bytes.TrimSpace(trimmed[len(dpapiLegacyPrefix):])
	case bytes.HasPrefix(trimmed, []byte("VALTIS_DPAPI")) || bytes.HasPrefix(trimmed, []byte("VALTIS-DPAPI")):
		return nil, errors.New("secretstore: malformed DPAPI envelope header")
	default:
		// Legacy plaintext JSON (caller should migrate to Protect immediately on load)
		return trimmed, nil
	}
	if len(b64) == 0 {
		return nil, errors.New("secretstore: empty DPAPI payload")
	}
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
	err = windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob)
	runtime.KeepAlive(cipher)
	runtime.KeepAlive(&inBlob)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	plain := make([]byte, outBlob.Size)
	copy(plain, unsafe.Slice(outBlob.Data, outBlob.Size))
	return plain, nil
}
