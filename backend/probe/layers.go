package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// LayerName identifies one of the 5 independent probe layers.
type LayerName string

const (
	LayerICMP     LayerName = "ICMP"
	LayerTCP      LayerName = "TCP"
	LayerTLS      LayerName = "TLS"
	LayerProtocol LayerName = "Protocol"
	LayerData     LayerName = "Data"
)

// LayerResult is the structured output of a single independent probe layer.
type LayerResult struct {
	Layer          LayerName `json:"layer"`
	Success        bool      `json:"success"`
	LatencyMs      int       `json:"latencyMs"`
	JitterMs       int       `json:"jitterMs"`
	LossPct        float64   `json:"lossPct"`
	ThroughputMbps float64   `json:"throughputMbps,omitempty"`
	BytesRead      int64     `json:"bytesRead,omitempty"`
	Detail         string    `json:"detail,omitempty"`
	ErrorCode      string    `json:"errorCode,omitempty"`
	ErrorMsg       string    `json:"errorMsg,omitempty"`
	Probes         []int     `json:"probes,omitempty"`
	Skipped        bool      `json:"skipped"`
	FromCache      bool      `json:"fromCache,omitempty"`
}

// LayerRunnerHooks allows dependency injection in deterministic unit tests while production uses real OS/network calls.
type LayerRunnerHooks struct {
	ICMPEcho func(host string, timeout time.Duration) (ms int, skipped bool, errCode string, err error)
	TCPDial  func(ctx context.Context, addr string) (ms int, err error)
	TLSDial  func(ctx context.Context, addr, sni string) (ms int, err error)
	ProtoRun func(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) LayerResult
	DataGet  func(ctx context.Context, url string, maxBytes int64) (ms int, bytesRead int64, err error)
}

func defaultHooks() LayerRunnerHooks {
	return LayerRunnerHooks{
		ICMPEcho: rawICMPEcho,
		TCPDial:  realTCPDial,
		TLSDial:  realTLSDial,
		ProtoRun: runProtocolHandshakeLayer,
		DataGet:  realDataProbe,
	}
}

// RunICMPLayer executes Layer 1 (ICMP echo, 3-5 probes) cleanly skipping when OS denies unprivileged ICMP.
func RunICMPLayer(host string, count int, timeout time.Duration, hook func(string, time.Duration) (int, bool, string, error)) LayerResult {
	if hook == nil {
		hook = rawICMPEcho
	}
	if count < 1 {
		count = DefaultProbes
	}
	res := LayerResult{Layer: LayerICMP}
	if strings.TrimSpace(host) == "" {
		res.ErrorCode = "invalid_target"
		res.ErrorMsg = "empty host"
		return res
	}

	okSamples := make([]int, 0, count)
	var lastCode, lastMsg string
	for i := 0; i < count; i++ {
		ms, skipped, code, err := hook(host, timeout)
		if skipped {
			res.Skipped = true
			res.LatencyMs = -1 // Skipped ICMP NEVER contributes 0ms to latency/median
			res.ErrorCode = code
			if err != nil {
				res.ErrorMsg = err.Error()
			} else {
				res.ErrorMsg = "skipped (no admin)"
			}
			res.Detail = "skipped (no admin)"
			return res
		}
		if err != nil {
			lastCode = code
			lastMsg = err.Error()
			continue
		}
		okSamples = append(okSamples, ms)
	}

	res.Probes = okSamples
	res.LossPct = round2(float64(count-len(okSamples)) / float64(count) * 100.0)
	if len(okSamples) == 0 {
		res.Success = false
		res.ErrorCode = firstNonEmpty(lastCode, "icmp_failed")
		res.ErrorMsg = lastMsg
		return res
	}
	res.Success = true
	res.LatencyMs = medianInt(okSamples)
	res.JitterMs = stdevInt(okSamples)
	res.Detail = fmt.Sprintf("loss %.0f%%", res.LossPct)
	return res
}

// RunTCPLayer executes Layer 2 (TCP handshake to host:port, 3-5 probes).
func RunTCPLayer(ctx context.Context, host string, port int, count int, timeout time.Duration, hook func(context.Context, string) (int, error)) LayerResult {
	if hook == nil {
		hook = realTCPDial
	}
	if count < 1 {
		count = DefaultProbes
	}
	if port <= 0 {
		port = 443
	}
	res := LayerResult{Layer: LayerTCP}
	if strings.TrimSpace(host) == "" {
		res.ErrorCode = "invalid_target"
		res.ErrorMsg = "empty host"
		return res
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	okSamples := make([]int, 0, count)
	var lastErr error
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		pctx, cancel := context.WithTimeout(ctx, timeout)
		ms, err := hook(pctx, addr)
		cancel()
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		okSamples = append(okSamples, ms)
	}
	res.Probes = okSamples
	res.LossPct = round2(float64(count-len(okSamples)) / float64(count) * 100.0)
	if len(okSamples) == 0 {
		res.Success = false
		res.ErrorCode = classifyNetErr(lastErr)
		if lastErr != nil {
			res.ErrorMsg = lastErr.Error()
		}
		return res
	}
	res.Success = true
	res.LatencyMs = medianInt(okSamples)
	res.JitterMs = stdevInt(okSamples)
	res.Detail = fmt.Sprintf("port %d open", port)
	return res
}

// RunTLSLayer executes Layer 3 (TLS handshake with profile SNI, 3-5 probes).
func RunTLSLayer(ctx context.Context, host string, port int, sni string, count int, timeout time.Duration, hook func(context.Context, string, string) (int, error)) LayerResult {
	if hook == nil {
		hook = realTLSDial
	}
	if count < 1 {
		count = DefaultProbes
	}
	if port <= 0 {
		port = 443
	}
	res := LayerResult{Layer: LayerTLS}
	if strings.TrimSpace(host) == "" {
		res.ErrorCode = "invalid_target"
		res.ErrorMsg = "empty host"
		return res
	}
	serverName := strings.TrimSpace(sni)
	if serverName == "" {
		serverName = host
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	okSamples := make([]int, 0, count)
	var lastErr error
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		pctx, cancel := context.WithTimeout(ctx, timeout)
		ms, err := hook(pctx, addr, serverName)
		cancel()
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		okSamples = append(okSamples, ms)
	}
	res.Probes = okSamples
	res.LossPct = round2(float64(count-len(okSamples)) / float64(count) * 100.0)
	if len(okSamples) == 0 {
		res.Success = false
		res.ErrorCode = classifyNetErr(lastErr)
		if lastErr != nil {
			res.ErrorMsg = lastErr.Error()
		}
		return res
	}
	res.Success = true
	res.LatencyMs = medianInt(okSamples)
	res.JitterMs = stdevInt(okSamples)
	res.Detail = fmt.Sprintf("SNI ok (%s)", serverName)
	return res
}

// RunDataLayer executes Layer 5 (short download probe, default 100 KB, to measure real throughput).
func RunDataLayer(ctx context.Context, urlStr string, maxKB int, timeout time.Duration, hook func(context.Context, string, int64) (int, int64, error)) LayerResult {
	if hook == nil {
		hook = realDataProbe
	}
	res := LayerResult{Layer: LayerData}
	if strings.TrimSpace(urlStr) == "" {
		res.Skipped = true
		res.ErrorCode = "no_data_endpoint"
		res.ErrorMsg = "skipped (no data probe endpoint configured)"
		res.Detail = "skipped (no endpoint)"
		return res
	}
	if maxKB <= 0 {
		maxKB = DefaultDataProbeKB
	}
	maxBytes := int64(maxKB) * 1024
	pctx, cancel := context.WithTimeout(ctx, timeout)
	ms, n, err := hook(pctx, urlStr, maxBytes)
	cancel()
	if err != nil {
		res.Success = false
		res.ErrorCode = classifyNetErr(err)
		res.ErrorMsg = err.Error()
		return res
	}
	if n <= 0 {
		res.Success = false
		res.BytesRead = 0
		res.ErrorCode = "empty_response"
		res.ErrorMsg = "endpoint returned 0 bytes (use a download test endpoint, not /204)"
		res.Detail = "0 B (empty body)"
		return res
	}
	if ms < 1 {
		ms = 1
	}
	mbps := (float64(n) * 8.0) / (float64(ms) / 1000.0) / 1_000_000.0
	res.Success = true
	res.LatencyMs = ms
	res.BytesRead = n
	res.ThroughputMbps = round2(mbps)
	res.Probes = []int{ms}
	res.Detail = fmt.Sprintf("%dKB in %dms (%.1f Mbps)", n/1024, ms, res.ThroughputMbps)
	return res
}

func realTCPDial(ctx context.Context, addr string) (int, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		d := &net.Dialer{}
		start := time.Now()
		c, dialErr := d.DialContext(ctx, "tcp", addr)
		if dialErr != nil {
			return -1, dialErr
		}
		_ = c.Close()
		ms := int(time.Since(start).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		return ms, nil
	}
	port := 443
	_, _ = fmt.Sscanf(portStr, "%d", &port)
	out := directTCPProbe(ctx, host, port, "")
	if out.Err != nil {
		return -1, out.Err
	}
	if out.LatencyMs < 1 && !out.SubMs {
		return 1, nil
	}
	return out.LatencyMs, nil
}

func realTLSDial(ctx context.Context, addr, sni string) (int, error) {
	d := &tls.Dialer{
		Config: &tls.Config{
			ServerName:         sni,
			InsecureSkipVerify: true, // Latency/SNI handshake reachability probe only
			MinVersion:         tls.VersionTLS12,
		},
	}
	start := time.Now()
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, err
	}
	_ = c.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

func realDataProbe(ctx context.Context, urlStr string, maxBytes int64) (int, int64, error) {
	return RealDataProbeWithClient(ctx, urlStr, maxBytes, nil)
}

// RealDataProbeWithClient performs an SSRF-safe bounded HTTP download probe using the provided
// http.Client (e.g. routed through active VPN proxy) or a hardened default client with DNS IP-pinning.
func RealDataProbeWithClient(ctx context.Context, urlStr string, maxBytes int64, client *http.Client) (int, int64, error) {
	allowLB := IsLoopbackProbeURLAllowedForTest()
	if _, err := ValidateProbeURL(urlStr, false, allowLB); err != nil {
		return 0, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return 0, 0, err
	}
	safeRedirect := func(r *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		if _, verr := ValidateProbeURL(r.URL.String(), false, allowLB); verr != nil {
			return verr
		}
		return nil
	}
	var useClient *http.Client
	if client == nil {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		tr := &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
				host, port, herr := net.SplitHostPort(addr)
				if herr != nil {
					return nil, herr
				}
				if ip := net.ParseIP(host); ip != nil {
					if IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
						return nil, errors.New("ssrf_target_blocked")
					}
					return dialer.DialContext(c, network, addr)
				}
				ips, lerr := net.DefaultResolver.LookupIP(c, "ip", host)
				if lerr != nil || len(ips) == 0 {
					return nil, fmt.Errorf("dns_fail: %w", lerr)
				}
				for _, ip := range ips {
					if IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
						return nil, errors.New("ssrf_dns_rebinding_blocked")
					}
				}
				return dialer.DialContext(c, network, net.JoinHostPort(ips[0].String(), port))
			},
		}
		defer tr.CloseIdleConnections()
		useClient = &http.Client{
			Transport:     tr,
			CheckRedirect: safeRedirect,
		}
	} else {
		// Shallow-copy caller's client so we ALWAYS enforce SSRF redirect validation without mutating shared state.
		cp := *client
		prevRedirect := cp.CheckRedirect
		cp.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			if err := safeRedirect(r, via); err != nil {
				return err
			}
			if prevRedirect != nil {
				return prevRedirect(r, via)
			}
			return nil
		}
		useClient = &cp
	}
	start := time.Now()
	resp, err := useClient.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return 0, n, err
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, n, nil
}

func classifyNetErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	l := strings.ToLower(err.Error())
	switch {
	case strings.Contains(l, "refused"):
		return "connection_refused"
	case strings.Contains(l, "reset"):
		return "connection_reset"
	case strings.Contains(l, "no such host"):
		return "dns_error"
	case strings.Contains(l, "timeout") || strings.Contains(l, "deadline"):
		return "timeout"
	case strings.Contains(l, "tls") || strings.Contains(l, "handshake") || strings.Contains(l, "certificate"):
		return "tls_fail"
	default:
		return "network_error"
	}
}

// MedianInt returns the median of a slice of integer millisecond samples.
func MedianInt(vals []int) int {
	return medianInt(vals)
}

// StdevInt returns the population standard deviation (jitter) of integer millisecond samples.
func StdevInt(vals []int) int {
	return stdevInt(vals)
}

func medianInt(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int(nil), vals...)
	slices.Sort(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func stdevInt(vals []int) int {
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

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
