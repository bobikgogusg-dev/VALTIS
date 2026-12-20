//go:build windows

package core

import (
	"bytes"
	"encoding/base64"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dpapiHeader = []byte("VALTIS_DPAPI_V1:")
	crypt32DLL  = windows.NewLazySystemDLL("crypt32.dll")
	procProtect = crypt32DLL.NewProc("CryptProtectData")
	procUnprot  = crypt32DLL.NewProc("CryptUnprotectData")
)

const cryptProtectUIForbidden = 0x1

type dataBlob struct {
	cbData uint32
	pbData *byte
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
	trimmed := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(trimmed, dpapiHeader) {
		// Backward-compatible transparent migration for existing plaintext JSON stores
		return raw, nil
	}
	b64 := trimmed[len(dpapiHeader):]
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
	if r1 == 0 {
		return nil, uerr
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.pbData)))
	plain := make([]byte, outBlob.cbData)
	copy(plain, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return plain, nil
}
