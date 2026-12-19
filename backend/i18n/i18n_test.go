package i18n

import (
	"strings"
	"testing"
)

func TestBackendI18nRUAndEN(t *testing.T) {
	if SetLang("en") != LangEN || GetLang() != LangEN {
		t.Fatalf("expected en, got %q", GetLang())
	}
	enMsg := T("err.protocol_blocked", "vless")
	if !strings.Contains(enMsg, "blocked by provider policy") {
		t.Fatalf("unexpected EN message: %q", enMsg)
	}

	if SetLang("ru-RU") != LangRU || GetLang() != LangRU {
		t.Fatalf("expected ru, got %q", GetLang())
	}
	ruMsg := Errorf("err.dns_leak_detected", "8.8.8.8").Error()
	if !strings.Contains(ruMsg, "утечка DNS") || !strings.Contains(ruMsg, "8.8.8.8") {
		t.Fatalf("unexpected RU message: %q", ruMsg)
	}

	if got := Translate("ru", "unknown.key"); got != "unknown.key" {
		t.Fatalf("expected unknown key passthrough, got %q", got)
	}
	if got := Translate("en", "msg.about_title"); !strings.Contains(got, "VALTIS_NEXT") {
		t.Fatalf("unexpected about message: %q", got)
	}
}
