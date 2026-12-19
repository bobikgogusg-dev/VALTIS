package diagnostics

import (
	"archive/zip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestExportLogsZipRedactsAllSecrets(t *testing.T) {
	dir := t.TempDir()
	path, err := ExportLogsZip(ExportInput{
		OutputDir: dir,
		ClientLogs: []string{
			"Connecting to vless://12345678-1234-1234-1234-123456789abc@198.51.100.10:443?pbk=SECRET_PBK",
			"password=SuperSecretPass123 psk=MY_TOP_SECRET_PSK",
		},
		ProbeLogs: []string{"[quick] loc=Warsaw median=48ms"},
		CoreLogs:  []string{"private_key: ABCD1234567890"},
		ConfigSnapshot: map[string]any{
			"mode":        "tun",
			"uuid":        "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
			"private_key": "SHOULD_NOT_APPEAR",
		},
		Now: time.Date(2026, 12, 13, 21, 20, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("ExportLogsZip failed: %v", err)
	}
	if !strings.HasSuffix(path, "valtis-logs-2026-12-13-21-20.zip") {
		t.Fatalf("unexpected zip filename: %s", path)
	}

	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()
	if len(zr.File) != 4 {
		t.Fatalf("expected 4 files inside zip, got %d", len(zr.File))
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		raw, _ := io.ReadAll(rc)
		_ = rc.Close()
		text := string(raw)
		for _, forbidden := range []string{
			"12345678-1234-1234-1234-123456789abc",
			"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
			"SuperSecretPass123",
			"MY_TOP_SECRET_PSK",
			"SHOULD_NOT_APPEAR",
			"SECRET_PBK",
		} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("secret %q leaked into %s!", forbidden, f.Name)
			}
		}
	}
}

func TestRunDiagnosticsHealthyAndDNSLeakDetection(t *testing.T) {
	ctx := context.Background()
	okRep := RunDiagnostics(ctx, DiagHooks{
		CheckDNS:      func(context.Context) (bool, bool, string) { return true, false, "DoH" },
		CheckTCP:      func(context.Context) (bool, string) { return true, "48ms" },
		CheckTLS:      func(context.Context) (bool, string) { return true, "54ms" },
		CheckProtocol: func(context.Context) (bool, string, string) { return true, "GHOST", "token OK" },
		CheckSpeed:    func(context.Context) (bool, float64, string) { return true, 42.5, "100KB in 18ms" },
		FetchIP:       func(context.Context) (string, error) { return "1.2.3.4", nil },
	})
	if !okRep.Healthy || okRep.DNSLeak || okRep.ExternalIP != "1.2.3.4" || !strings.Contains(okRep.Summary, "DNS: OK (DoH)") {
		t.Fatalf("unexpected healthy diagnostic report: %+v", okRep)
	}

	leakRep := RunDiagnostics(ctx, DiagHooks{
		CheckDNS:      func(context.Context) (bool, bool, string) { return false, true, "ISP DNS bypass" },
		CheckTCP:      func(context.Context) (bool, string) { return false, "timeout" },
		CheckTLS:      func(context.Context) (bool, string) { return false, "tls_fail" },
		CheckProtocol: func(context.Context) (bool, string, string) { return false, "", "fail" },
		CheckSpeed:    func(context.Context) (bool, float64, string) { return false, 0, "fail" },
		FetchIP:       func(context.Context) (string, error) { return "", io.EOF },
	})
	if leakRep.Healthy || !leakRep.DNSLeak || !strings.Contains(leakRep.Summary, "DNS: LEAK") {
		t.Fatalf("expected DNS leak detected, got %+v", leakRep)
	}
}

func TestHealthDashboard24hTrackingAndPruning(t *testing.T) {
	tr := NewStatsTracker()
	now := time.Unix(1_700_000_000, 0)
	tr.nowFn = func() time.Time { return now }

	tr.RecordLatency(100, false) // will be pruned after 25h
	now = now.Add(25 * time.Hour)
	tr.RecordLatency(40, true)
	tr.RecordLatency(60, true)
	tr.RecordLatency(0, false)
	tr.RecordSpeed(50.0)
	tr.RecordSpeed(70.0)

	snap := tr.Snapshot(3)
	if snap.TotalSamples != 3 || snap.AvgLatencyMs != 50 || snap.AvgSpeedMbps != 60.0 || snap.SwitchCount != 3 {
		t.Fatalf("unexpected 24h snapshot: %+v", snap)
	}
	if snap.UptimePct < 66.0 || snap.UptimePct > 67.0 {
		t.Fatalf("expected ~66.6%% uptime, got %.1f%%", snap.UptimePct)
	}
	// Exercise empty speed & default external IP fetcher + non-leak DNS fail + default temp dir export
	tr.RecordSpeed(0)
	ipSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("203.0.113.9\n"))
	}))
	defer ipSrv.Close()
	prevURL := externalIPURL
	externalIPURL = ipSrv.URL
	defer func() { externalIPURL = prevURL }()

	rep := RunDiagnostics(context.Background(), DiagHooks{
		CheckDNS: func(context.Context) (bool, bool, string) { return false, false, "timeout" },
	})
	if rep.Healthy || rep.DNSLeak || rep.ExternalIP != "203.0.113.9" {
		t.Fatalf("unexpected default IP + non-leak fail report: %+v", rep)
	}
	tmpZip, err := ExportLogsZip(ExportInput{})
	if err != nil {
		t.Fatalf("default temp dir ExportLogsZip: %v", err)
	}
	_ = os.Remove(tmpZip)
}
