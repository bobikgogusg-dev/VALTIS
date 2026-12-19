package ping

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/ghost"
)

const (
	historyWindow       = 5 * time.Minute
	maxHistorySamples   = 240
	throughputByteLimit = 100 * 1024 // 100 KB probe
	highLatencyP95Ms    = 200.0
)

// Sample is a single recorded latency measurement for the 5-minute sparkline chart.
type Sample struct {
	TimestampUnixMs int64   `json:"timestampUnixMs"`
	Type            string  `json:"type"`
	FallbackFrom    string  `json:"fallbackFrom,omitempty"`
	FallbackNotice  string  `json:"fallbackNotice,omitempty"`
	Target          string  `json:"target"`
	LatencyMs       float64 `json:"latencyMs"`
	ThroughputMbps  float64 `json:"throughputMbps,omitempty"`
	OK              bool    `json:"ok"`
	Error           string  `json:"error,omitempty"`
}

// Stats summarizes the 5-minute latency window for UI sparklines and health checks.
type Stats struct {
	Type               string   `json:"type"`
	Target             string   `json:"target"`
	SampleCount        int      `json:"sampleCount"`
	SuccessRate        float64  `json:"successRate"`
	MedianMs           float64  `json:"medianMs"`
	P95Ms              float64  `json:"p95Ms"`
	P99Ms              float64  `json:"p99Ms"`
	LastMs             float64  `json:"lastMs"`
	LastThroughputMbps float64  `json:"lastThroughputMbps"`
	LastFallbackNotice string   `json:"lastFallbackNotice,omitempty"`
	HighLatencyWarning bool     `json:"highLatencyWarning"`
	Samples            []Sample `json:"samples"`
}

// Engine executes ICMP, TCP, TLS, custom VALTIS protocol, and 100 KB throughput probes
// while maintaining a bounded 5-minute latency history and obeying provider restrictions.
type Engine struct {
	mu      sync.Mutex
	cfg     Config
	rng     *rand.Rand
	history []Sample
	nowFn   func() time.Time
	icmpFn  func(host string, timeout time.Duration) (float64, error)
}

// NewEngine creates a new ping engine with explicit deterministic seed (from cfg.Seed).
func NewEngine(cfg Config) *Engine {
	cfg.Normalize()
	return &Engine{
		cfg:     cfg,
		rng:     rand.New(rand.NewSource(cfg.Seed)),
		history: make([]Sample, 0, 64),
		nowFn:   time.Now,
		icmpFn:  probeICMP,
	}
}

// Config returns a copy of the active ping configuration.
func (e *Engine) Config() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	cp := e.cfg
	cp.AllowedTypes = append([]string(nil), e.cfg.AllowedTypes...)
	return cp
}

// UpdateConfig updates the ping configuration while validating provider restrictions.
func (e *Engine) UpdateConfig(next Config) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Preserve existing provider AllowedTypes and LockedFields if already restricted.
	merged := next
	merged.AllowedTypes = append([]string(nil), e.cfg.AllowedTypes...)
	if len(e.cfg.LockedFields) > 0 {
		merged.LockedFields = make(map[string]bool, len(e.cfg.LockedFields))
		for k, v := range e.cfg.LockedFields {
			merged.LockedFields[k] = v
		}
		if e.cfg.LockedFields["ping_endpoint"] {
			merged.Endpoint = e.cfg.Endpoint
		}
		if e.cfg.LockedFields["ping_type"] {
			merged.Type = e.cfg.Type
		}
		if e.cfg.LockedFields["ping_interval"] {
			merged.IntervalSec = e.cfg.IntervalSec
		}
	}
	merged.Normalize()
	if err := merged.Validate(); err != nil {
		return err
	}
	e.cfg = merged
	return nil
}

// ApplyProviderPolicy sets provider-level ping restrictions (allowed types, endpoint, locks).
func (e *Engine) ApplyProviderPolicy(allowedTypes []string, endpoint string, locked map[string]bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = e.cfg.ApplyProviderPolicy(allowedTypes, endpoint, locked)
}

// NextScheduleInterval returns the next deterministically jittered wait duration.
func (e *Engine) NextScheduleInterval() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.NextInterval(e.rng)
}

// Probe executes cfg.Probes measurements of probeType against target, computes the median RTT,
// appends the result to the 5-minute history, and returns the Sample.
func (e *Engine) Probe(probeType, target, sni string) (Sample, error) {
	e.mu.Lock()
	cfg := e.cfg
	now := e.nowFn()
	e.mu.Unlock()

	pt := strings.ToLower(strings.TrimSpace(probeType))
	if pt == "" {
		pt = cfg.Type
	}
	if !cfg.IsTypeAllowed(pt) {
		return Sample{}, fmt.Errorf("%w: %s", ErrPingTypeBlockedByProvider, pt)
	}
	if target == "" {
		target = cfg.Endpoint
	}
	if target == "" && pt != TypeThroughput {
		return Sample{}, errors.New("ping: target is required")
	}
	if sni == "" {
		sni = cfg.SNIDonor
	}
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond

	if pt == TypeThroughput {
		urlTarget := target
		if urlTarget == "" {
			urlTarget = cfg.ThroughputURL
		}
		ms, mbps, err := probeThroughput(urlTarget, timeout)
		s := Sample{
			TimestampUnixMs: now.UnixMilli(),
			Type:            pt,
			Target:          urlTarget,
			LatencyMs:       round2(ms),
			ThroughputMbps:  round2(mbps),
			OK:              err == nil,
		}
		if err != nil {
			s.Error = err.Error()
		}
		e.record(s)
		return s, err
	}

	rtts := make([]float64, 0, cfg.Probes)
	var lastErr error
	effectiveType := pt
	fallbackFrom := ""
	fallbackNotice := ""
	for i := 0; i < cfg.Probes; i++ {
		var rtt float64
		var err error
		switch effectiveType {
		case TypeICMP:
			fn := e.icmpFn
			if fn == nil {
				fn = probeICMP
			}
			rtt, err = fn(target, timeout)
			if err != nil && isICMPPermissionError(err) && cfg.IsTypeAllowed(TypeTCP) {
				// Automatic Windows non-admin fallback: ICMP Access denied -> TCP-handshake (port 443)
				effectiveType = TypeTCP
				fallbackFrom = TypeICMP
				fallbackNotice = "ICMP требует прав администратора: выполнено автоматическое переключение на TCP-handshake (порт 443)"
				rtt, err = probeTCP(target, timeout)
			}
		case TypeTCP:
			rtt, err = probeTCP(target, timeout)
		case TypeTLS:
			rtt, err = probeTLS(target, sni, timeout)
		case TypeProtocol:
			rtt, err = probeCustomProtocol(target, timeout, cfg.Seed+int64(i))
		default:
			return Sample{}, fmt.Errorf("ping: unsupported type %q", pt)
		}
		if err != nil {
			lastErr = err
			continue
		}
		rtts = append(rtts, rtt)
	}

	s := Sample{
		TimestampUnixMs: now.UnixMilli(),
		Type:            effectiveType,
		FallbackFrom:    fallbackFrom,
		FallbackNotice:  fallbackNotice,
		Target:          target,
		OK:              len(rtts) > 0,
	}
	if len(rtts) == 0 {
		if lastErr != nil {
			s.Error = lastErr.Error()
		} else {
			s.Error = "all probes failed"
		}
		e.record(s)
		return s, errors.New(s.Error)
	}
	s.LatencyMs = round2(percentile(rtts, 50))
	e.record(s)
	return s, nil
}

func (e *Engine) record(s Sample) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cutoff := e.nowFn().Add(-historyWindow).UnixMilli()
	pruned := e.history[:0]
	for _, item := range e.history {
		if item.TimestampUnixMs >= cutoff {
			pruned = append(pruned, item)
		}
	}
	pruned = append(pruned, s)
	if len(pruned) > maxHistorySamples {
		pruned = pruned[len(pruned)-maxHistorySamples:]
	}
	e.history = pruned
}

// Stats returns median / p95 / p99 metrics and raw samples over the last 5 minutes.
func (e *Engine) Stats() Stats {
	e.mu.Lock()
	defer e.mu.Unlock()
	cutoff := e.nowFn().Add(-historyWindow).UnixMilli()
	samples := make([]Sample, 0, len(e.history))
	okLatencies := make([]float64, 0, len(e.history))
	var lastMs, lastMbps float64
	var lastTarget, lastType, lastFallback string

	for _, s := range e.history {
		if s.TimestampUnixMs < cutoff {
			continue
		}
		samples = append(samples, s)
		lastTarget = s.Target
		lastType = s.Type
		if s.FallbackNotice != "" {
			lastFallback = s.FallbackNotice
		}
		if s.OK {
			okLatencies = append(okLatencies, s.LatencyMs)
			lastMs = s.LatencyMs
			if s.ThroughputMbps > 0 {
				lastMbps = s.ThroughputMbps
			}
		}
	}

	st := Stats{
		Type:               lastType,
		Target:             lastTarget,
		SampleCount:        len(samples),
		LastMs:             round2(lastMs),
		LastThroughputMbps: round2(lastMbps),
		LastFallbackNotice: lastFallback,
		Samples:            samples,
	}
	if st.Type == "" {
		st.Type = e.cfg.Type
	}
	if len(samples) > 0 {
		st.SuccessRate = round2(float64(len(okLatencies)) / float64(len(samples)))
	}
	if len(okLatencies) > 0 {
		st.MedianMs = round2(percentile(okLatencies, 50))
		st.P95Ms = round2(percentile(okLatencies, 95))
		st.P99Ms = round2(percentile(okLatencies, 99))
		st.HighLatencyWarning = st.P95Ms > highLatencyP95Ms
	}
	return st
}

func probeTCP(target string, timeout time.Duration) (float64, error) {
	addr := ensurePort(target, "443")
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return 0, fmt.Errorf("tcp ping %s: %w", addr, err)
	}
	_ = conn.Close()
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}

func probeTLS(target, sni string, timeout time.Duration) (float64, error) {
	addr := ensurePort(target, "443")
	host, _, _ := net.SplitHostPort(addr)
	serverName := sni
	if serverName == "" {
		serverName = host
	}
	dialer := &net.Dialer{Timeout: timeout}
	start := time.Now()
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName:         serverName,
		InsecureSkipVerify: true, // Handshake latency probe only; never transfers user secrets
		MinVersion:         tls.VersionTLS12,
	})
	if err != nil {
		return 0, fmt.Errorf("tls ping %s (sni=%s): %w", addr, serverName, err)
	}
	_ = conn.Close()
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}

// probeCustomProtocol performs a real VALTIS protocol handshake probe over TCP/UDP for
// vltis-ghost://, vltis-anchor://, or vltis-apex:// URIs.
func probeCustomProtocol(uri string, timeout time.Duration, seed int64) (float64, error) {
	u, err := url.Parse(strings.TrimSpace(uri))
	if err != nil || u.Host == "" {
		return 0, fmt.Errorf("protocol ping: invalid URI %q", uri)
	}
	scheme := strings.ToLower(u.Scheme)
	addr := ensurePort(u.Host, "443")
	q := u.Query()
	psk := decodeKeyOrDefault(q.Get("psk"), "0123456789abcdef0123456789abcdef")

	start := time.Now()
	nowSec := start.Unix()
	rng := rand.New(rand.NewSource(seed))
	switch scheme {
	case "vltis-ghost", "vltis-apex":
		conn, err := net.DialTimeout("tcp", addr, timeout)
		if err != nil {
			return 0, fmt.Errorf("protocol ping (%s) dial %s: %w", scheme, addr, err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(timeout))
		_, wire, err := ghost.BuildClientHello(rng, psk, "www.microsoft.com", nowSec)
		if err != nil {
			return 0, fmt.Errorf("protocol ping (%s) build hello: %w", scheme, err)
		}
		if _, err := conn.Write(wire); err != nil {
			return 0, fmt.Errorf("protocol ping (%s) write: %w", scheme, err)
		}
		var buf [64]byte
		_, _ = conn.Read(buf[:])
		return float64(time.Since(start).Microseconds()) / 1000.0, nil
	case "vltis-anchor":
		conn, err := net.DialTimeout("tcp", addr, timeout)
		if err != nil {
			return 0, fmt.Errorf("protocol ping (anchor) dial %s: %w", addr, err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(timeout))
		pub := decodeKeyOrDefault(u.User.Username(), "0123456789abcdef0123456789abcdef")
		_, msg, err := anchor.BuildClientMsg1(rng, seed, pub, nowSec, false)
		if err != nil {
			return 0, fmt.Errorf("protocol ping (anchor) build init: %w", err)
		}
		if _, err := conn.Write(msg); err != nil {
			return 0, fmt.Errorf("protocol ping (anchor) write: %w", err)
		}
		var buf [64]byte
		_, _ = conn.Read(buf[:])
		return float64(time.Since(start).Microseconds()) / 1000.0, nil
	default:
		return probeTCP(addr, timeout)
	}
}

// probeThroughput downloads up to 100 KB from endpointURL and computes elapsed ms and Mbps.
func probeThroughput(endpointURL string, timeout time.Duration) (float64, float64, error) {
	if strings.TrimSpace(endpointURL) == "" {
		return 0, 0, errors.New("throughput probe: endpoint url is required")
	}
	client := &http.Client{Timeout: timeout}
	start := time.Now()
	resp, err := client.Get(endpointURL)
	if err != nil {
		return 0, 0, fmt.Errorf("throughput probe: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, 0, fmt.Errorf("throughput probe: HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, throughputByteLimit))
	if err != nil {
		return 0, 0, fmt.Errorf("throughput probe read: %w", err)
	}
	elapsed := time.Since(start)
	if elapsed <= 0 {
		elapsed = time.Microsecond
	}
	ms := float64(elapsed.Microseconds()) / 1000.0
	mbps := (float64(n) * 8.0) / elapsed.Seconds() / 1_000_000.0
	return ms, mbps, nil
}

func decodeKeyOrDefault(raw, fallback string) []byte {
	if raw != "" {
		if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(b) == 32 {
			return b
		}
		if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
			return b
		}
	}
	return []byte(fallback)
}

func ensurePort(target, defaultPort string) string {
	if _, _, err := net.SplitHostPort(target); err == nil {
		return target
	}
	return net.JoinHostPort(target, defaultPort)
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	slices.Sort(cp)
	if len(cp) == 1 {
		return cp[0]
	}
	rank := (p / 100.0) * float64(len(cp)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return cp[lo]
	}
	frac := rank - float64(lo)
	return cp[lo]*(1-frac) + cp[hi]*frac
}

func isICMPPermissionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "access is denied") ||
		strings.Contains(msg, "permission denied") ||
		strings.Contains(msg, "operation not permitted") ||
		strings.Contains(msg, "icmpsendecho failed")
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
