package diagnostics

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	reUUID      = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	reSecretKV  = regexp.MustCompile(`(?i)("?(?:password|psk|private_key|privateKey|secret|token|uuid|pbk|sid)"?\s*[:=]\s*"?)([^",\s&}]+)`)
	reURIAuth   = regexp.MustCompile(`(?i)(vless|vmess|trojan|ss|hy2|hysteria2|anytls|valtis-aegis|aegis)://([^@\s]+)@`)
	reSubURL    = regexp.MustCompile(`(?i)https?://[^\s"'<>]+/(?:sub|key|link|api)/[^\s"'<>]+`)
)

// ScrubSecrets strips UUIDs, passwords, PSKs, private keys, subscription token URLs, and URI credentials from logs/snapshots.
func ScrubSecrets(in string) string {
	s := reUUID.ReplaceAllString(in, "<REDACTED_UUID>")
	s = reSecretKV.ReplaceAllString(s, `${1}<REDACTED>`)
	s = reURIAuth.ReplaceAllString(s, `${1}://<REDACTED>@`)
	s = reSubURL.ReplaceAllString(s, "<REDACTED_SUB_URL>")
	return s
}

// ExportInput bundles logs and config snapshot to be scrubbed and archived into a ZIP bundle.
type ExportInput struct {
	OutputDir      string
	ClientLogs     []string
	ProbeLogs      []string
	CoreLogs       []string
	ConfigSnapshot map[string]any
	Now            time.Time
}

// ExportLogsZip writes valtis-logs-YYYY-MM-DD-HH-MM.zip with all secrets redacted.
func ExportLogsZip(in ExportInput) (string, error) {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	dir := strings.TrimSpace(in.OutputDir)
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("valtis-logs-%s.zip", now.Format("2006-01-02-15-04"))
	zipPath := filepath.Join(dir, name)

	f, err := os.OpenFile(zipPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)

	writeEntry := func(entryName, content string) error {
		w, err := zw.Create(entryName)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, ScrubSecrets(content))
		return err
	}

	if err := writeEntry("client.log", strings.Join(in.ClientLogs, "\n")); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", err
	}
	if err := writeEntry("probe.log", strings.Join(in.ProbeLogs, "\n")); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", err
	}
	if err := writeEntry("core.log", strings.Join(in.CoreLogs, "\n")); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", err
	}
	cfgBytes, _ := json.MarshalIndent(in.ConfigSnapshot, "", "  ")
	if err := writeEntry("config_snapshot.json", string(cfgBytes)); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", err
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return zipPath, nil
}

// DiagStep records one step of the connection diagnostic report.
type DiagStep struct {
	Name   string `json:"name"` // DNS | TCP | TLS | Protocol | Speed | ExternalIP
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// DiagReport is the complete connection diagnostic result.
type DiagReport struct {
	Healthy    bool       `json:"healthy"`
	DNSLeak    bool       `json:"dnsLeak"`
	ExternalIP string     `json:"externalIp"`
	Summary    string     `json:"summary"`
	Steps      []DiagStep `json:"steps"`
	Timestamp  time.Time  `json:"timestamp"`
}

// DiagHooks allows deterministic injection of DNS/TCP/TLS/Protocol/Speed/IP checks.
type DiagHooks struct {
	CheckDNS      func(ctx context.Context) (ok bool, leak bool, detail string)
	CheckTCP      func(ctx context.Context) (ok bool, detail string)
	CheckTLS      func(ctx context.Context) (ok bool, detail string)
	CheckProtocol func(ctx context.Context) (ok bool, label string, detail string)
	CheckSpeed    func(ctx context.Context) (ok bool, mbps float64, detail string)
	FetchIP       func(ctx context.Context) (ip string, err error)
}

// RunDiagnostics executes DNS, TCP, TLS, Protocol, 100KB Speed, and External IP checks.
func RunDiagnostics(ctx context.Context, hooks DiagHooks) DiagReport {
	rep := DiagReport{
		Healthy:   true,
		Timestamp: time.Now(),
		Steps:     make([]DiagStep, 0, 6),
	}
	parts := make([]string, 0, 6)

	// 1. DNS + Leak check
	if hooks.CheckDNS != nil {
		ok, leak, detail := hooks.CheckDNS(ctx)
		rep.DNSLeak = leak
		if !ok || leak {
			rep.Healthy = false
		}
		rep.Steps = append(rep.Steps, DiagStep{Name: "DNS", OK: ok && !leak, Detail: detail})
		if leak {
			parts = append(parts, "DNS: LEAK ("+detail+")")
		} else if ok {
			parts = append(parts, "DNS: OK ("+detail+")")
		} else {
			parts = append(parts, "DNS: FAIL ("+detail+")")
		}
	}

	// 2. TCP
	if hooks.CheckTCP != nil {
		ok, detail := hooks.CheckTCP(ctx)
		if !ok {
			rep.Healthy = false
		}
		rep.Steps = append(rep.Steps, DiagStep{Name: "TCP", OK: ok, Detail: detail})
		parts = append(parts, fmt.Sprintf("TCP: %s (%s)", statusWord(ok), detail))
	}

	// 3. TLS
	if hooks.CheckTLS != nil {
		ok, detail := hooks.CheckTLS(ctx)
		if !ok {
			rep.Healthy = false
		}
		rep.Steps = append(rep.Steps, DiagStep{Name: "TLS", OK: ok, Detail: detail})
		parts = append(parts, fmt.Sprintf("TLS: %s (%s)", statusWord(ok), detail))
	}

	// 4. Protocol
	if hooks.CheckProtocol != nil {
		ok, label, detail := hooks.CheckProtocol(ctx)
		if !ok {
			rep.Healthy = false
		}
		if label == "" {
			label = "Protocol"
		}
		rep.Steps = append(rep.Steps, DiagStep{Name: label, OK: ok, Detail: detail})
		parts = append(parts, fmt.Sprintf("%s: %s", label, statusWord(ok)))
	}

	// 5. Speed (100 KB)
	if hooks.CheckSpeed != nil {
		ok, mbps, detail := hooks.CheckSpeed(ctx)
		rep.Steps = append(rep.Steps, DiagStep{Name: "Speed", OK: ok, Detail: detail})
		if ok {
			parts = append(parts, fmt.Sprintf("Speed: %.1f Mbps", mbps))
		} else {
			parts = append(parts, "Speed: FAIL")
		}
	}

	// 6. External IP
	fetchIP := hooks.FetchIP
	if fetchIP == nil {
		fetchIP = defaultFetchExternalIP
	}
	if ip, err := fetchIP(ctx); err == nil && strings.TrimSpace(ip) != "" {
		rep.ExternalIP = strings.TrimSpace(ip)
		rep.Steps = append(rep.Steps, DiagStep{Name: "ExternalIP", OK: true, Detail: rep.ExternalIP})
		parts = append(parts, "внешний IP: "+rep.ExternalIP)
	} else {
		rep.Steps = append(rep.Steps, DiagStep{Name: "ExternalIP", OK: false, Detail: "unavailable"})
	}

	rep.Summary = strings.Join(parts, ", ")
	return rep
}

func statusWord(ok bool) string {
	if ok {
		return "OK"
	}
	return "FAIL"
}

var externalIPURL = "https://api.ipify.org"

func defaultFetchExternalIP(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, externalIPURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}

// LatencyPoint24h stores one timestamped 24-hour Health Dashboard latency observation.
type LatencyPoint24h struct {
	TimestampUnixMs int64 `json:"timestampUnixMs"`
	LatencyMs       int   `json:"latencyMs"`
	OK              bool  `json:"ok"`
}

// DashboardSnapshot powers the Advanced -> Статистика 24-hour Health Dashboard.
type DashboardSnapshot struct {
	UptimePct     float64           `json:"uptimePct"`
	AvgLatencyMs  int               `json:"avgLatencyMs"`
	AvgSpeedMbps  float64           `json:"avgSpeedMbps"`
	SwitchCount   int               `json:"switchCount"`
	TotalSamples  int               `json:"totalSamples"`
	History24h    []LatencyPoint24h `json:"history24h"`
}

// StatsTracker accumulates 24-hour latency, uptime %, and speed averages in memory.
type StatsTracker struct {
	mu       sync.Mutex
	samples  []LatencyPoint24h
	speeds   []float64
	nowFn    func() time.Time
}

// NewStatsTracker creates a 24-hour Health Dashboard tracker.
func NewStatsTracker() *StatsTracker {
	return &StatsTracker{nowFn: time.Now}
}

// RecordLatency adds a latency/health sample and prunes entries older than 24h.
func (t *StatsTracker) RecordLatency(latencyMs int, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.nowFn()
	cutoff := now.Add(-24 * time.Hour).UnixMilli()
	pruned := t.samples[:0]
	for _, s := range t.samples {
		if s.TimestampUnixMs >= cutoff {
			pruned = append(pruned, s)
		}
	}
	pruned = append(pruned, LatencyPoint24h{
		TimestampUnixMs: now.UnixMilli(),
		LatencyMs:       latencyMs,
		OK:              ok,
	})
	if len(pruned) > 500 {
		pruned = pruned[len(pruned)-500:]
	}
	t.samples = pruned
}

// RecordSpeed adds a throughput Mbps observation for average speed reporting.
func (t *StatsTracker) RecordSpeed(mbps float64) {
	if mbps <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.speeds = append(t.speeds, mbps)
	if len(t.speeds) > 50 {
		t.speeds = t.speeds[len(t.speeds)-50:]
	}
}

// Snapshot returns aggregated 24h metrics combined with active failover switchCount.
func (t *StatsTracker) Snapshot(switchCount int) DashboardSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.nowFn()
	cutoff := now.Add(-24 * time.Hour).UnixMilli()
	out := make([]LatencyPoint24h, 0, len(t.samples))
	okCnt := 0
	latSum := 0
	latCnt := 0
	for _, s := range t.samples {
		if s.TimestampUnixMs < cutoff {
			continue
		}
		out = append(out, s)
		if s.OK {
			okCnt++
			if s.LatencyMs > 0 {
				latSum += s.LatencyMs
				latCnt++
			}
		}
	}
	uptime := 100.0
	if len(out) > 0 {
		uptime = float64(okCnt) / float64(len(out)) * 100.0
	}
	avgLat := 0
	if latCnt > 0 {
		avgLat = latSum / latCnt
	}
	avgSpeed := 0.0
	if len(t.speeds) > 0 {
		sum := 0.0
		for _, v := range t.speeds {
			sum += v
		}
		avgSpeed = float64(int((sum/float64(len(t.speeds)))*10)) / 10.0
	}
	return DashboardSnapshot{
		UptimePct:    float64(int(uptime*10)) / 10.0,
		AvgLatencyMs: avgLat,
		AvgSpeedMbps: avgSpeed,
		SwitchCount:  switchCount,
		TotalSamples: len(out),
		History24h:   out,
	}
}
