package speedtest

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFullSpeedTestDownloadUploadPingHistoryAndProviderOverride(t *testing.T) {
	dlChunk := bytes.Repeat([]byte("D"), 128*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping":
			_, _ = w.Write([]byte("1"))
		case "/down":
			for i := 0; i < 8; i++ {
				_, _ = w.Write(dlChunk)
			}
		case "/up":
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.DownloadBytes = 1024 * 1024 // 1 MB fast unit test payload
	cfg.UploadBytes = 512 * 1024    // 512 KB fast unit test payload
	cfg.PingProbes = 10
	runner := NewRunner(cfg)
	runner.ApplyProviderEndpoints(srv.URL+"/down", srv.URL+"/up", srv.URL+"/ping", true)
	if !runner.Config().Locked || runner.Config().DownloadURL != srv.URL+"/down" {
		t.Fatalf("provider speed endpoint override failed: %+v", runner.Config())
	}

	// Run 6 tests to verify 5-entry history cap + previous delta comparison
	for i := 0; i < 6; i++ {
		res, err := runner.Run(context.Background(), "valtis-ghost", "Warsaw #1", "")
		if err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
		if res.DownloadMbps <= 0 || res.UploadMbps <= 0 || res.PingMedianMs < 1 {
			t.Fatalf("invalid speedtest result: %+v", res)
		}
		if i > 0 && !res.HasPrevious {
			t.Fatalf("expected HasPrevious=true on run %d", i)
		}
	}
	hist := runner.History()
	if len(hist) != MaxHistoryEntries {
		t.Fatalf("expected %d history entries, got %d", MaxHistoryEntries, len(hist))
	}

	// Verify context cancellation aborts cleanly
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runner.Run(cctx, "valtis-anchor", "EU", ""); err == nil {
		t.Fatalf("expected cancellation error")
	}

	// Verify NewRunner zero-value defaults
	def := NewRunner(Config{})
	if def.Config().DownloadBytes != DefaultDownloadBytes || def.Config().UploadBytes != DefaultUploadBytes || def.Config().PingProbes != DefaultPingProbes {
		t.Fatalf("zero-value defaults mismatch: %+v", def.Config())
	}
}
