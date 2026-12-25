package dnsconfig

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
)

// Mode selects how DNS queries are resolved.
type Mode string

const (
	ModeDefault Mode = "default"
	ModeDoH     Mode = "doh"
	ModeFakeDNS Mode = "fakedns"
	ModeCustom  Mode = "custom"
)

// DoHPreset selects a well-known DNS-over-HTTPS provider or custom endpoint.
type DoHPreset string

const (
	DoHCloudflare DoHPreset = "cloudflare"
	DoHGoogle     DoHPreset = "google"
	DoHQuad9      DoHPreset = "quad9"
	DoHCustom     DoHPreset = "custom"
)

// Config holds full DNS & AdBlock sinkhole configuration (obeys Invariant #11/#14).
type Config struct {
	Mode           Mode      `json:"mode"`           // default | doh | fakedns | custom
	DoHPreset      DoHPreset `json:"dohPreset"`      // cloudflare | google | quad9 | custom
	CustomURL      string    `json:"customUrl"`      // DoH URL or UDP/TCP IP
	LocalDirectDNS string    `json:"localDirectDns"` // default 77.88.8.8 for RU direct domains
	RUDirectDNS    bool      `json:"ruDirectDns"`    // RU domains -> local DNS, rest -> tunnel
	BlockAds       bool      `json:"blockAds"`       // DNS sinkhole for ad/tracker domains
	FakeIPv4Range  string    `json:"fakeIpv4Range"`  // default 198.18.0.0/15
	FakeIPv6Range  string    `json:"fakeIpv6Range"`  // default fc00::/18
	Locked         bool      `json:"locked,omitempty"`
}

// DefaultConfig returns safe anti-leak DoH + RU split DNS + AdBlock defaults.
func DefaultConfig() Config {
	return Config{
		Mode:           ModeDoH,
		DoHPreset:      DoHCloudflare,
		CustomURL:      "https://1.1.1.1/dns-query",
		LocalDirectDNS: "77.88.8.8",
		RUDirectDNS:    true,
		BlockAds:       true,
		FakeIPv4Range:  "198.18.0.0/15",
		FakeIPv6Range:  "fc00::/18",
	}
}

// Normalize clamps fields to safe defaults.
func (c *Config) Normalize() {
	switch c.Mode {
	case ModeDefault, ModeDoH, ModeFakeDNS, ModeCustom:
	default:
		c.Mode = ModeDoH
	}
	switch c.DoHPreset {
	case DoHCloudflare, DoHGoogle, DoHQuad9, DoHCustom:
	default:
		c.DoHPreset = DoHCloudflare
	}
	c.CustomURL = strings.TrimSpace(c.CustomURL)
	c.LocalDirectDNS = strings.TrimSpace(c.LocalDirectDNS)
	if c.LocalDirectDNS == "" {
		c.LocalDirectDNS = "77.88.8.8"
	}
	if strings.TrimSpace(c.FakeIPv4Range) == "" {
		c.FakeIPv4Range = "198.18.0.0/15"
	}
	if strings.TrimSpace(c.FakeIPv6Range) == "" {
		c.FakeIPv6Range = "fc00::/18"
	}
}

// ResolvedEndpoint returns the effective upstream DNS address/URL for the active preset/mode.
func (c Config) ResolvedEndpoint() string {
	if c.Mode == ModeCustom && c.CustomURL != "" {
		return c.CustomURL
	}
	switch c.DoHPreset {
	case DoHGoogle:
		return "https://8.8.8.8/dns-query"
	case DoHQuad9:
		return "https://9.9.9.9/dns-query"
	case DoHCustom:
		if c.CustomURL != "" {
			return c.CustomURL
		}
		return "https://1.1.1.1/dns-query"
	default:
		return "https://1.1.1.1/dns-query"
	}
}

var adBlockDomains = []string{
	// Ad networks & cross-site trackers
	"doubleclick.net", "googlesyndication.com", "googleadservices.com",
	"adservice.google.com", "pagead2.googlesyndication.com",
	"an.yandex.ru", "mc.yandex.ru", "ads.vk.com", "adfox.ru",
	"taboola.com", "outbrain.com", "criteo.com", "scorecardresearch.com",
	// Anti-spyware, OS telemetry & mobile/browser fingerprinting beacons
	"telemetry.microsoft.com", "vortex.data.microsoft.com", "watson.telemetry.microsoft.com",
	"settings-win.data.microsoft.com", "events.data.microsoft.com",
	"metrics.icloud.com", "app-measurement.com", "firebaselogging.googleapis.com",
	"top-fwz1.mail.ru", "counter.yadro.ru", "pixel.vk.com",
	"appsflyer.com", "adjust.com", "branch.io", "mixpanel.com", "amplitude.com",
	"hotjar.com", "fullstory.com", "clarity.ms", "omtrdc.net",
}

var ruDirectDomains = []string{
	"ru", "xn--p1ai", "sberbank.ru", "tbank.ru", "tinkoff.ru",
	"gosuslugi.ru", "ozon.ru", "wildberries.ru", "wb.ru", "yandex.ru", "vk.com",
}

// BuildSingBoxDNS creates a sing-box 1.14 typed DNS configuration object (defaults to bypass split mode).
func BuildSingBoxDNS(cfg Config, splitProcesses []string) map[string]any {
	return BuildSingBoxDNSWithMode(cfg, "bypass", splitProcesses, nil)
}

// BuildSingBoxDNSWithMode creates a sing-box 1.14 DNS config honoring SplitMode ("off"|"bypass"|"on"),
// IPv4-only strategy (blocks AAAA IPv6 leaks), and separate Xray sidecar bootstrap resolution.
func BuildSingBoxDNSWithMode(cfg Config, splitMode string, splitProcesses, xrayProcs []string) map[string]any {
	cfg.Normalize()

	directSrv := map[string]any{"tag": "dns-direct", "type": "udp", "server": cfg.LocalDirectDNS}
	if cfg.Mode == ModeDefault {
		directSrv = map[string]any{"tag": "dns-direct", "type": "local"}
	}

	proxySrv := buildUpstreamServer("dns-proxy", cfg)
	servers := []map[string]any{directSrv, proxySrv}
	finalServer := "dns-proxy"

	if cfg.Mode == ModeFakeDNS {
		servers = append(servers, map[string]any{
			"tag":         "dns-fakeip",
			"type":        "fakeip",
			"inet4_range": cfg.FakeIPv4Range,
			"inet6_range": cfg.FakeIPv6Range,
		})
		finalServer = "dns-fakeip"
	}

	rules := make([]map[string]any, 0, 5)
	if cfg.BlockAds {
		rules = append(rules, map[string]any{
			"domain_suffix": adBlockDomains,
			"action":        "reject",
		})
	}
	if len(xrayProcs) > 0 {
		rules = append(rules, map[string]any{
			"process_name": xrayProcs,
			"server":       "dns-direct",
		})
	}
	modeLow := strings.ToLower(strings.TrimSpace(splitMode))
	if modeLow == "on" && len(splitProcesses) > 0 {
		// SplitMode "on": ONLY listed apps use VPN DNS; all other apps stay on direct DNS (fixes inverted DNS leak!)
		rules = append(rules, map[string]any{
			"process_name": splitProcesses,
			"server":       finalServer,
		})
		finalServer = "dns-direct"
	} else {
		if cfg.RUDirectDNS {
			rules = append(rules, map[string]any{
				"domain_suffix": ruDirectDomains,
				"server":        "dns-direct",
			})
		}
		if modeLow == "bypass" && len(splitProcesses) > 0 {
			rules = append(rules, map[string]any{
				"process_name": splitProcesses,
				"server":       "dns-direct",
			})
		}
	}

	return map[string]any{
		"servers":           servers,
		"rules":             rules,
		"final":             finalServer,
		"strategy":          "ipv4_only",
		"independent_cache": true,
	}
}

func buildUpstreamServer(tag string, cfg Config) map[string]any {
	if cfg.Mode == ModeDefault {
		return map[string]any{"tag": tag, "type": "local"}
	}
	ep := cfg.ResolvedEndpoint()
	if strings.HasPrefix(strings.ToLower(ep), "https://") {
		if u, err := url.Parse(ep); err == nil && u.Hostname() != "" {
			path := u.Path
			if path == "" {
				path = "/dns-query"
			}
			return map[string]any{
				"tag":    tag,
				"type":   "https",
				"server": u.Hostname(),
				"path":   path,
				"detour": "proxy",
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(ep), "tls://") {
		if u, err := url.Parse(ep); err == nil && u.Hostname() != "" {
			return map[string]any{
				"tag":    tag,
				"type":   "tls",
				"server": u.Hostname(),
				"detour": "proxy",
			}
		}
	}
	host := ep
	if h, _, err := net.SplitHostPort(ep); err == nil && h != "" {
		host = h
	}
	if host == "" {
		host = "1.1.1.1"
	}
	return map[string]any{
		"tag":    tag,
		"type":   "udp",
		"server": host,
		"detour": "proxy",
	}
}

// Manager holds active DNS configuration with thread-safe Provider override enforcement.
type Manager struct {
	mu  sync.RWMutex
	cfg Config
}

// NewManager creates a DNS Manager with safe defaults.
func NewManager(cfg Config) *Manager {
	cfg.Normalize()
	return &Manager{cfg: cfg}
}

// Config returns the active DNS Config.
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// Update validates and saves DNS Config unless locked by Provider Mode.
func (m *Manager) Update(next Config) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Locked {
		return m.cfg, errors.New("dns: locked by provider policy")
	}
	next.Normalize()
	next.Locked = m.cfg.Locked
	m.cfg = next
	return m.cfg, nil
}

// ApplyProviderPolicy sets provider DNS policy and optional lock (Invariant #11/#14).
func (m *Manager) ApplyProviderPolicy(cfg Config, locked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg.Normalize()
	cfg.Locked = locked
	m.cfg = cfg
}
