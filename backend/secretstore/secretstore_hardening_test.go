package secretstore

import (
	"bytes"
	"runtime"
	"testing"
)

func TestSecretStoreCanonicalPrefixAndCorruptFailClosed(t *testing.T) {
	plain := []byte(`{"secret":"top-secret-token"}`)
	enc, err := Protect(plain)
	if err != nil {
		t.Fatalf("Protect failed: %v", err)
	}
	if runtime.GOOS == "windows" {
		if !bytes.HasPrefix(enc, []byte("VALTIS_DPAPI_V1:")) {
			t.Fatalf("expected canonical VALTIS_DPAPI_V1: prefix on Windows, got %q", string(enc[:min(24, len(enc))]))
		}
	} else {
		if bytes.Equal(enc, plain) {
			t.Fatalf("expected encrypted bytes on %s, got plaintext", runtime.GOOS)
		}
	}
	dec, err := Unprotect(enc)
	if err != nil {
		t.Fatalf("Unprotect failed: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("roundtrip mismatch: got %q want %q", dec, plain)
	}

	// Corrupted envelope with UTF-8 BOM or underscore/hyphen prefix MUST fail closed (never return raw bytes with err==nil)
	badCases := [][]byte{
		[]byte("\xEF\xBB\xBFVALTIS_DPAPI_V1:!!!not-base64!!!"),
		[]byte("VALTIS_DPAPI_V1:!!!not-base64!!!"),
		[]byte("VALTIS-DPAPI-V1:!!!not-base64!!!"),
		[]byte("VALTIS_DPAPI_V1:"),
	}
	for _, bc := range badCases {
		if _, err := Unprotect(bc); err == nil {
			t.Fatalf("expected error on corrupt DPAPI envelope %q, got nil", string(bc))
		}
	}
}
