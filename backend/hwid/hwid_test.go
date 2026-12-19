package hwid

import "testing"

func TestGetDeviceInfoAndHelpers(t *testing.T) {
	info := Get()
	if len(info.HWID) != 32 {
		t.Fatalf("expected 32-char hex HWID, got %q (len=%d)", info.HWID, len(info.HWID))
	}
	if info.DeviceOS == "" {
		t.Fatal("expected non-empty DeviceOS")
	}
	if hashHWID("abc") != hashHWID("abc") {
		t.Fatal("hashHWID must be deterministic")
	}
	if !isPlaceholderModel("To be filled by O.E.M.") || !isPlaceholderModel("") {
		t.Fatal("expected placeholder model detected")
	}
	if isPlaceholderModel("MACHENIKE L17") {
		t.Fatal("real model incorrectly flagged as placeholder")
	}
}
