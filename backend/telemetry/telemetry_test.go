package telemetry

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivacyFirstCrashReportingScrubbingAndOptIn(t *testing.T) {
	rep := NewReporter("1.0.0")
	// Default MUST be opt-in OFF
	if rep.State().OptInEnabled {
		t.Fatal("telemetry opt-in MUST default to false")
	}

	dirtyStack := `panic: dial failed to vless://550e8400-e29b-41d4-a716-446655440000@198.51.100.42:443
server=eu-node.example.com ipv6=2001:db8::1 user=C:\Projects\VALTIS\main.go:42
url=https://secret.sub.ru/token/abc`

	rec := rep.RecordLocalCrash("valtis-ghost/1.0", dirtyStack)

	// Verify ZERO PII leaked into scrubbed crash report
	for _, forbidden := range []string{
		"550e8400-e29b-41d4-a716-446655440000",
		"198.51.100.42",
		"2001:db8::1",
		"eu-node.example.com",
		"secret.sub.ru",
		"alice",
		"vless://",
	} {
		if strings.Contains(rec.StackTrace, forbidden) {
			t.Fatalf("PII LEAK: scrubbed stack still contains %q: %s", forbidden, rec.StackTrace)
		}
	}

	preview, err := rep.PreviewJSON()
	if err != nil || !strings.Contains(preview, "valtis-ghost/1.0") {
		t.Fatalf("PreviewJSON failed: %q err=%v", preview, err)
	}

	// Refuses to send while OptIn is OFF
	var received string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := rep.SendReport(srv.URL); !errors.Is(err, ErrOptInDisabled) {
		t.Fatalf("expected ErrOptInDisabled when opt-in is OFF, got %v", err)
	}
	if received != "" {
		t.Fatal("network request was sent despite opt-in OFF")
	}

	// Explicitly enable opt-in and trigger manual send
	rep.SetOptIn(true)
	if err := rep.SendReport(srv.URL); err != nil {
		t.Fatalf("manual SendReport failed: %v", err)
	}
	if !strings.Contains(received, "[REDACTED_IP]") || rep.State().PendingReport != nil || rep.State().LastSentAt == "" {
		t.Fatalf("unexpected post-send state: received=%q state=%+v", received, rep.State())
	}
}
