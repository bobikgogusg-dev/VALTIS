package speedtest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	DefaultDownloadBytes = 10 * 1024 * 1024 // 10 MB
	DefaultUploadBytes   = 5 * 1024 * 1024  // 5 MB
	DefaultPingProbes    = 10
	MaxHistoryEntries    = 5

	DefaultDownloadURL = "https://speed.cloudflare.com/__down?bytes=10485760"
	DefaultUploadURL   = "https://speed.cloudflare.com/__up"
	DefaultPingURL     = "https://speed.cloudflare.com/__down?bytes=1"
)

// Config controls full speed test parameters and Provider Mode endpoint overrides (Invariant #11/#14).
type Config struct {
	DownloadBytes int64  `json:"downloadBytes"`
	UploadBytes   int64  `json:"uploadBytes"`
	PingProbes    int    `json:"pingProbes"`
	DownloadURL   string `json:"downloadUrl"`
	UploadURL     string `json:"uploadUrl"`
	PingURL       string `json:"pingUrl"`
	Locked        bool   `json:"locked,omitempty"`
}

// DefaultConfig returns standard 10 MB download / 5 MB upload / 10 ping probe defaults.
func DefaultConfig() Config {
	return Config{
		DownloadBytes: DefaultDownloadBytes,
		UploadBytes:   DefaultUploadBytes,
		PingProbes:    DefaultPingProbes,
		DownloadURL:   DefaultDownloadURL,
		UploadURL:     DefaultUploadURL,
		PingURL:       DefaultPingURL,
	}
}

// Result holds Download Mbps, Upload Mbps, Ping median/jitter, and comparison deltas vs the previous test.
type Result struct {
	DownloadMbps      float64   `json:"downloadMbps"`
	UploadMbps        float64   `json:"uploadMbps"`
	PingMedianMs      int       `json:"pingMedianMs"`
	PingJitterMs      int       `json:"pingJitterMs"`
	Protocol          string    `json:"protocol"`
	ServerName        string    `json:"serverName"`
	ViaTunnel         bool      `json:"viaTunnel"`
	DeltaDownloadMbps float64   `json:"deltaDownloadMbps"`
	DeltaUploadMbps   float64   `json:"deltaUploadMbps"`
	DeltaPingMs       int       `json:"deltaPingMs"`
	HasPrevious       bool      `json:"hasPrevious"`
	Timestamp         time.Time `json:"timestamp"`
}

// Runner executes full Download/Upload/Ping speed tests and retains the latest 5 results.
type Runner struct {
	mu      sync.Mutex
	cfg     Config
	history []Result
}

// NewRunner constructs a Full Speed Test runner.
func NewRunner(cfg Config) *Runner {
	if cfg.DownloadBytes <= 0 {
		cfg.DownloadBytes = DefaultDownloadBytes
	}
	if cfg.UploadBytes <= 0 {
		cfg.UploadBytes = DefaultUploadBytes
	}
	if cfg.PingProbes <= 0 {
		cfg.PingProbes = DefaultPingProbes
	}
	if strings.TrimSpace(cfg.DownloadURL) == "" {
		cfg.DownloadURL = DefaultDownloadURL
	}
	if strings.TrimSpace(cfg.UploadURL) == "" {
		cfg.UploadURL = DefaultUploadURL
	}
	if strings.TrimSpace(cfg.PingURL) == "" {
		cfg.PingURL = DefaultPingURL
	}
	return &Runner{cfg: cfg}
}

// ApplyProviderEndpoints overrides speed test URLs from Provider Remote Config (Invariant #11/#14).
func (r *Runner) ApplyProviderEndpoints(downloadURL, uploadURL, pingURL string, locked bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.TrimSpace(downloadURL) != "" {
		r.cfg.DownloadURL = strings.TrimSpace(downloadURL)
	}
	if strings.TrimSpace(uploadURL) != "" {
		r.cfg.UploadURL = strings.TrimSpace(uploadURL)
	}
	if strings.TrimSpace(pingURL) != "" {
		r.cfg.PingURL = strings.TrimSpace(pingURL)
	}
	r.cfg.Locked = locked
}

// Config returns the active speed test config.
func (r *Runner) Config() Config {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// History returns the last 5 speed test results (newest first).
func (r *Runner) History() []Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Result(nil), r.history...)
}

// Run executes 10 ping probes, 10 MB download, and 5 MB upload (optionally via local proxyURL for active VPN tunnel).
func (r *Runner) Run(ctx context.Context, protocol, serverName, proxyURL string) (Result, error) {
	r.mu.Lock()
	cfg := r.cfg
	r.mu.Unlock()

	tr := &http.Transport{}
	viaTunnel := false
	if strings.TrimSpace(proxyURL) != "" {
		pu, err := url.Parse(strings.TrimSpace(proxyURL))
		if err != nil || pu == nil || pu.Host == "" {
			return Result{}, fmt.Errorf("speedtest: invalid proxy URL (direct fallback blocked): %w", err)
		}
		tr.Proxy = http.ProxyURL(pu)
		viaTunnel = true
	}
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	defer tr.CloseIdleConnections()

	// 1. 10 Ping probes (median + jitter)
	pings := make([]int, 0, cfg.PingProbes)
	for i := 0; i < cfg.PingProbes; i++ {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.PingURL, nil)
		if err != nil {
			return Result{}, err
		}
		t0 := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		ms := int(time.Since(t0).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		pings = append(pings, ms)
	}
	if len(pings) == 0 {
		return Result{}, fmt.Errorf("speedtest: all %d ping probes failed", cfg.PingProbes)
	}
	pingMed := median(pings)
	pingJit := stdev(pings)

	// 2. Download 10 MB
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.DownloadURL, nil)
	if err != nil {
		return Result{}, err
	}
	dlStart := time.Now()
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return Result{}, fmt.Errorf("speedtest: download: %w", err)
	}
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		_ = dlResp.Body.Close()
		return Result{}, fmt.Errorf("speedtest: download HTTP %d", dlResp.StatusCode)
	}
	dlBytes, dlErr := io.Copy(io.Discard, io.LimitReader(dlResp.Body, cfg.DownloadBytes))
	_ = dlResp.Body.Close()
	if dlErr != nil {
		return Result{}, fmt.Errorf("speedtest: download read: %w", dlErr)
	}
	dlSec := math.Max(0.001, time.Since(dlStart).Seconds())
	dlMbps := round1(float64(dlBytes) * 8.0 / dlSec / 1_000_000.0)

	// 3. Upload (capped safely to <= 25 MB to prevent OOM DoS)
	ulBytesCap := cfg.UploadBytes
	if ulBytesCap <= 0 {
		ulBytesCap = 5 * 1024 * 1024
	}
	if ulBytesCap > 25*1024*1024 {
		ulBytesCap = 25 * 1024 * 1024
	}
	payload := bytes.Repeat([]byte("V"), int(ulBytesCap))
	ulReq, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.UploadURL, bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	ulReq.Header.Set("Content-Type", "application/octet-stream")
	ulStart := time.Now()
	ulResp, err := client.Do(ulReq)
	if err != nil {
		return Result{}, fmt.Errorf("speedtest: upload: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(ulResp.Body, 4096))
	_ = ulResp.Body.Close()
	if ulResp.StatusCode < 200 || ulResp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("speedtest: upload HTTP %d", ulResp.StatusCode)
	}
	ulSec := math.Max(0.001, time.Since(ulStart).Seconds())
	ulMbps := round1(float64(ulBytesCap) * 8.0 / ulSec / 1_000_000.0)

	res := Result{
		DownloadMbps: dlMbps,
		UploadMbps:   ulMbps,
		PingMedianMs: pingMed,
		PingJitterMs: pingJit,
		Protocol:     protocol,
		ServerName:   serverName,
		ViaTunnel:    viaTunnel,
		Timestamp:    time.Now(),
	}

	r.mu.Lock()
	if len(r.history) > 0 {
		prev := r.history[0]
		res.HasPrevious = true
		res.DeltaDownloadMbps = round1(res.DownloadMbps - prev.DownloadMbps)
		res.DeltaUploadMbps = round1(res.UploadMbps - prev.UploadMbps)
		res.DeltaPingMs = res.PingMedianMs - prev.PingMedianMs
	}
	r.history = append([]Result{res}, r.history...)
	if len(r.history) > MaxHistoryEntries {
		r.history = r.history[:MaxHistoryEntries]
	}
	r.mu.Unlock()
	return res, nil
}

func median(vals []int) int {
	cp := append([]int(nil), vals...)
	slices.Sort(cp)
	m := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[m]
	}
	return (cp[m-1] + cp[m]) / 2
}

func stdev(vals []int) int {
	if len(vals) < 2 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += float64(v)
	}
	mean := sum / float64(len(vals))
	var sq float64
	for _, v := range vals {
		d := float64(v) - mean
		sq += d * d
	}
	return int(math.Round(math.Sqrt(sq / float64(len(vals)))))
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
