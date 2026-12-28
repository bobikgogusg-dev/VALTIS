package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultGeositeURL = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat"
	DefaultGeoIPURL   = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"
)

// GeoDatabase resolves curated RF/ads/blocked geosite categories and geoip CIDR sets offline
// while supporting optional Loyalsoldier geosite.dat / geoip.dat cache sync.
type GeoDatabase struct {
	mu           sync.RWMutex
	geosites     map[string][]string       // category -> domain suffixes
	geoips       map[string][]netip.Prefix // country -> IP CIDRs
	geositePath  string
	geoipPath    string
	lastSyncedAt time.Time
}

// NewGeoDatabase builds the curated offline Russian / Ads / Blocked geo database.
func NewGeoDatabase() *GeoDatabase {
	db := &GeoDatabase{
		geosites: map[string][]string{
			"category-gov-ru": {
				"gosuslugi.ru", "gov.ru", "nalog.gov.ru", "mos.ru", "kremlin.ru",
				"cbr.ru", "pfr.gov.ru", "sfr.gov.ru", "fssp.gov.ru", "pochta.ru",
			},
			"category-ru": {
				"ru", "su", "xn--p1ai",
				"sberbank.ru", "online.sberbank.ru", "sber.ru",
				"tbank.ru", "tinkoff.ru", "vtb.ru", "alfabank.ru", "raiffeisen.ru", "gazprombank.ru", "sovcombank.ru",
				"ozon.ru", "wildberries.ru", "wb.ru", "yandex.ru", "ya.ru", "vk.com", "vk.ru",
				"ok.ru", "mail.ru", "avito.ru", "kinopoisk.ru", "2gis.ru", "rzd.ru", "aeroflot.ru",
				"gosuslugi.ru", "mos.ru", "nalog.gov.ru", "rutube.ru", "dzen.ru",
			},
			"geosite-ru": {
				"ru", "su", "xn--p1ai",
				"sberbank.ru", "tbank.ru", "tinkoff.ru", "vtb.ru", "alfabank.ru",
				"ozon.ru", "wildberries.ru", "wb.ru", "yandex.ru", "vk.com", "avito.ru", "gosuslugi.ru",
			},
			"category-ads-all": {
				"doubleclick.net", "googlesyndication.com", "googleadservices.com",
				"adservice.google.com", "pagead2.googlesyndication.com",
				"an.yandex.ru", "mc.yandex.ru", "ads.vk.com", "adfox.ru",
				"taboola.com", "outbrain.com", "criteo.com", "scorecardresearch.com",
			},
			"blocked-ru": {
				"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com",
				"instagram.com", "cdninstagram.com", "facebook.com", "fbcdn.net",
				"x.com", "twitter.com", "twimg.com", "discord.com", "discordapp.com",
				"medium.com", "linkedin.com", "openai.com", "chatgpt.com",
			},
		},
		geoips: map[string][]netip.Prefix{
			"ru": parsePrefixes(
				"5.8.0.0/16", "5.143.0.0/16", "37.9.64.0/18", "77.88.0.0/18",
				"87.250.224.0/19", "95.108.128.0/17",
				"178.154.128.0/17", "185.71.76.0/22", "194.87.0.0/16", "213.180.192.0/19",
			),
			"geoip-ru": parsePrefixes(
				"5.8.0.0/16", "5.143.0.0/16", "37.9.64.0/18", "77.88.0.0/18",
				"87.250.224.0/19", "95.108.128.0/17", "178.154.128.0/17", "213.180.192.0/19",
			),
		},
	}
	return db
}

func parsePrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		if p, err := netip.ParsePrefix(c); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// LookupGeosites returns all matching geosite categories for a domain.
func (g *GeoDatabase) LookupGeosites(domain string) []string {
	dom := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if dom == "" {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	var matched []string
	for cat, suffixes := range g.geosites {
		for _, sfx := range suffixes {
			if dom == sfx || strings.HasSuffix(dom, "."+sfx) {
				matched = append(matched, cat)
				break
			}
		}
	}
	return matched
}

// LookupGeoIPs returns all matching geoip tags for an IP string.
func (g *GeoDatabase) LookupGeoIPs(ipStr string) []string {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	var matched []string
	for tag, prefixes := range g.geoips {
		for _, pfx := range prefixes {
			if pfx.Contains(addr) {
				matched = append(matched, tag)
				break
			}
		}
	}
	return matched
}

// CategoryDomains returns a copy of domain suffixes for a geosite category (for offline sing-box export).
func (g *GeoDatabase) CategoryDomains(cat string) []string {
	key := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(cat), "geosite:"))
	g.mu.RLock()
	defer g.mu.RUnlock()
	list := g.geosites[key]
	return append([]string(nil), list...)
}

// CategoryCIDRs returns string CIDRs for a geoip tag (for offline sing-box export).
func (g *GeoDatabase) CategoryCIDRs(tag string) []string {
	key := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(tag), "geoip:"))
	g.mu.RLock()
	defer g.mu.RUnlock()
	pfxs := g.geoips[key]
	out := make([]string, 0, len(pfxs))
	for _, p := range pfxs {
		out = append(out, p.String())
	}
	return out
}

// SyncDatFiles downloads and caches geosite.dat and geoip.dat into cacheDir (or reads existing cache).
func (g *GeoDatabase) SyncDatFiles(ctx context.Context, cacheDir, geositeURL, geoipURL string) error {
	return g.SyncDatFilesWithProxy(ctx, cacheDir, geositeURL, geoipURL, "")
}

// SyncDatFilesWithProxy downloads and caches geosite.dat and geoip.dat, routing through proxyURL when active.
func (g *GeoDatabase) SyncDatFilesWithProxy(ctx context.Context, cacheDir, geositeURL, geoipURL, proxyURL string) error {
	if strings.TrimSpace(cacheDir) == "" {
		return fmt.Errorf("geo: empty cacheDir")
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return err
	}
	if geositeURL == "" {
		geositeURL = DefaultGeositeURL
	}
	if geoipURL == "" {
		geoipURL = DefaultGeoIPURL
	}
	gsPath := filepath.Join(cacheDir, "geosite.dat")
	giPath := filepath.Join(cacheDir, "geoip.dat")

	if err := downloadFileWithProxy(ctx, geositeURL, gsPath, proxyURL); err != nil {
		return fmt.Errorf("geo: download geosite.dat: %w", err)
	}
	if err := downloadFileWithProxy(ctx, geoipURL, giPath, proxyURL); err != nil {
		return fmt.Errorf("geo: download geoip.dat: %w", err)
	}

	g.mu.Lock()
	g.geositePath = gsPath
	g.geoipPath = giPath
	g.lastSyncedAt = time.Now()
	g.mu.Unlock()
	return nil
}

// LoadCustomJSON overlays extra geosite/geoip mappings from a local JSON file if present.
func (g *GeoDatabase) LoadCustomJSON(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var payload struct {
		Geosites map[string][]string `json:"geosites"`
		GeoIPs   map[string][]string `json:"geoips"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, v := range payload.Geosites {
		g.geosites[strings.ToLower(strings.TrimSpace(k))] = v
	}
	for k, v := range payload.GeoIPs {
		g.geoips[strings.ToLower(strings.TrimSpace(k))] = parsePrefixes(v...)
	}
	return nil
}

// Status reports cached file paths and last sync time.
func (g *GeoDatabase) Status() (geositePath, geoipPath string, syncedAt time.Time) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.geositePath, g.geoipPath, g.lastSyncedAt
}

func downloadFileWithProxy(ctx context.Context, urlStr, dst, proxyURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return err
	}
	tr := &http.Transport{}
	if p := strings.TrimSpace(proxyURL); p != "" {
		if pu, err := url.Parse(p); err == nil && pu != nil && pu.Host != "" {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	client := &http.Client{Timeout: 25 * time.Second, Transport: tr}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 32*1024*1024)); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
