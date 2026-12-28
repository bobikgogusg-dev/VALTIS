package telemetry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	// ErrOptInDisabled blocks report transmission when user has not explicitly opted in.
	ErrOptInDisabled = errors.New("telemetry: crash reporting is disabled (opt-in default OFF)")
	ErrNoPendingCrash = errors.New("telemetry: no crash report recorded")

	reIPv4   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b`)
	reIPv6   = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}\b`)
	reUUID   = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reURI     = regexp.MustCompile(`(?i)\b(?:https?|vless|vmess|trojan|ss|hy2|hysteria2|tuic|socks5?|valtis(?:-[a-z0-9-]+)?|aegis|anytls|wireguard|wg|vpn|[a-z0-9-]+-vpn)://[^\s"'<>]+`)
	reHost    = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+(?:com|net|org|ru|eu|io|ci|dev|app|xyz|me|pl|de|nl|us|uk|local|example)\b(?::\d{1,5})?`)
	reWinUsr  = regexp.MustCompile(`(?i)[A-Z]:\\Users\\[^\\\s]+`)
	reUnixUsr = regexp.MustCompile(`/(?:home|Users)/[^/\s"']+`)
)

// CrashReport contains ONLY non-identifying technical diagnostics shown to the user before manual send.
// Strictly excludes IP addresses, UUIDs, hostnames, server addresses, and URLs.
type CrashReport struct {
	TimestampUTC    string `json:"timestampUtc"`
	OSVersion       string `json:"osVersion"`
	ClientVersion   string `json:"clientVersion"`
	ProtocolVersion string `json:"protocolVersion"`
	StackTrace      string `json:"stackTrace"`
}

// State is exposed to React Advanced UI so the user controls opt-in and inspects the exact payload.
type State struct {
	OptInEnabled  bool         `json:"optInEnabled"`
	PendingReport *CrashReport `json:"pendingReport,omitempty"`
	LastSentAt    string       `json:"lastSentAt,omitempty"`
}

// Scrub removes every IP address, UUID, URL, hostname, and Windows user profile path from stack traces.
func Scrub(raw string) string {
	s := reURI.ReplaceAllString(raw, "[REDACTED_URI]")
	s = reUUID.ReplaceAllString(s, "[REDACTED_UUID]")
	s = reIPv4.ReplaceAllString(s, "[REDACTED_IP]")
	s = reIPv6.ReplaceAllString(s, "[REDACTED_IP]")
	s = reHost.ReplaceAllString(s, "[REDACTED_HOST]")
	s = reWinUsr.ReplaceAllString(s, `C:\Users\[REDACTED_USER]`)
	s = reUnixUsr.ReplaceAllString(s, `/home/[REDACTED_USER]`)
	return strings.TrimSpace(s)
}

// Reporter manages privacy-first, opt-in, manual-send-only crash reporting.
type Reporter struct {
	mu            sync.RWMutex
	optIn         bool // Strictly OFF by default!
	clientVersion string
	osVersion     string
	pending       *CrashReport
	lastSentAt    string
	httpClient    *http.Client
}

// NewReporter creates a privacy-first Reporter with opt-in disabled by default.
func NewReporter(clientVersion string) *Reporter {
	return &Reporter{
		optIn:         false,
		clientVersion: clientVersion,
		osVersion:     runtime.GOOS + "/" + runtime.GOARCH,
		httpClient:    &http.Client{Timeout: 5 * time.Second},
	}
}

// SetOptIn explicitly toggles crash reporting opt-in.
func (r *Reporter) SetOptIn(enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.optIn = enabled
}

// IsOptIn reports whether crash report opt-in is enabled.
func (r *Reporter) IsOptIn() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.optIn
}

// State returns opt-in status and the exact scrubbed report preview ready for user review.
func (r *Reporter) State() State {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var cp *CrashReport
	if r.pending != nil {
		v := *r.pending
		cp = &v
	}
	return State{
		OptInEnabled:  r.optIn,
		PendingReport: cp,
		LastSentAt:    r.lastSentAt,
	}
}

// RecordLocalCrash stores a scrubbed crash report locally without transmitting anything over the network.
func (r *Reporter) RecordLocalCrash(protocolVersion, rawStack string) CrashReport {
	rep := CrashReport{
		TimestampUTC:    time.Now().UTC().Format(time.RFC3339),
		OSVersion:       r.osVersion,
		ClientVersion:   r.clientVersion,
		ProtocolVersion: Scrub(protocolVersion),
		StackTrace:      Scrub(rawStack),
	}
	r.mu.Lock()
	r.pending = &rep
	r.mu.Unlock()
	return rep
}

// PreviewJSON returns the exact formatted JSON string that will be transmitted if the user clicks "Send report".
func (r *Reporter) PreviewJSON() (string, error) {
	r.mu.RLock()
	p := r.pending
	r.mu.RUnlock()
	if p == nil {
		return "", ErrNoPendingCrash
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SendReport transmits the previewed, scrubbed report ONLY when opt-in is enabled and the user clicks "Send report".
func (r *Reporter) SendReport(endpointURL string) error {
	r.mu.RLock()
	optIn := r.optIn
	p := r.pending
	client := r.httpClient
	r.mu.RUnlock()

	if !optIn {
		return ErrOptInDisabled
	}
	if p == nil {
		return ErrNoPendingCrash
	}
	trimmedURL := strings.TrimSpace(endpointURL)
	if trimmedURL == "" {
		return errors.New("telemetry: crash report endpoint URL is empty")
	}
	u, perr := url.Parse(trimmedURL)
	if perr != nil || u.Hostname() == "" {
		return errors.New("telemetry: invalid crash report endpoint URL")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if scheme != "https" {
		if !(scheme == "http" && (host == "127.0.0.1" || host == "::1" || host == "localhost")) {
			return errors.New("telemetry: crash report endpoint must use https://")
		}
	}
	if ip := net.ParseIP(host); ip != nil && scheme == "https" {
		if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return errors.New("telemetry: crash report endpoint targets disallowed private IP")
		}
	}

	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	resp, err := client.Post(endpointURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telemetry: send report: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telemetry: endpoint returned HTTP %d", resp.StatusCode)
	}

	r.mu.Lock()
	r.lastSentAt = time.Now().UTC().Format(time.RFC3339)
	r.pending = nil
	r.mu.Unlock()
	return nil
}
