//go:build windows

package core

import (
	"bytes"
	"encoding/base64"
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dpapiHeader       = []byte("VALTIS_DPAPI_V1:")
	dpapiLegacyHeader = []byte("VALTIS-DPAPI-V1:")
	storageUTF8BOM    = []byte{0xEF, 0xBB, 0xBF}
	crypt32DLL        = windows.NewLazySystemDLL("crypt32.dll")
	procProtect       = crypt32DLL.NewProc("CryptProtectData")
	procUnprot        = crypt32DLL.NewProc("CryptUnprotectData")
)

const cryptProtectUIForbidden = 0x1

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func isStorageProtected(raw []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, storageUTF8BOM))
	return bytes.HasPrefix(trimmed, dpapiHeader) || bytes.HasPrefix(trimmed, dpapiLegacyHeader)
}

func protectStorageBytes(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return plain, nil
	}
	inBlob := dataBlob{cbData: uint32(len(plain)), pbData: &plain[0]}
	var outBlob dataBlob
	r1, _, err := procProtect.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		0,
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&outBlob)),
	)
	runtime.KeepAlive(plain)
	runtime.KeepAlive(&inBlob)
	runtime.KeepAlive(&outBlob)
	if r1 == 0 {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.pbData)))
	enc := unsafe.Slice(outBlob.pbData, outBlob.cbData)
	out := make([]byte, len(dpapiHeader)+base64.StdEncoding.EncodedLen(len(enc)))
	copy(out, dpapiHeader)
	base64.StdEncoding.Encode(out[len(dpapiHeader):], enc)
	return out, nil
}

func unprotectStorageBytes(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, storageUTF8BOM))
	var b64 []byte
	switch {
	case bytes.HasPrefix(trimmed, dpapiHeader):
		b64 = bytes.TrimSpace(trimmed[len(dpapiHeader):])
	case bytes.HasPrefix(trimmed, dpapiLegacyHeader):
		b64 = bytes.TrimSpace(trimmed[len(dpapiLegacyHeader):])
	case bytes.HasPrefix(trimmed, []byte("VALTIS_DPAPI")) || bytes.HasPrefix(trimmed, []byte("VALTIS-DPAPI")):
		return nil, errors.New("core store: malformed DPAPI header")
	default:
		// Backward-compatible transparent migration for existing plaintext JSON stores
		return trimmed, nil
	}
	if len(b64) == 0 {
		return nil, errors.New("core store: empty DPAPI payload")
	}
	enc := make([]byte, base64.StdEncoding.DecodedLen(len(b64)))
	n, err := base64.StdEncoding.Decode(enc, b64)
	if err != nil || n == 0 {
		return nil, errors.New("core store: corrupted DPAPI payload")
	}
	enc = enc[:n]
	inBlob := dataBlob{cbData: uint32(len(enc)), pbData: &enc[0]}
	var outBlob dataBlob
	r1, _, uerr := procUnprot.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		0,
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&outBlob)),
	)
	runtime.KeepAlive(enc)
	runtime.KeepAlive(&inBlob)
	runtime.KeepAlive(&outBlob)
	if r1 == 0 {
		return nil, uerr
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.pbData)))
	plain := make([]byte, outBlob.cbData)
	copy(plain, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return plain, nil
}
