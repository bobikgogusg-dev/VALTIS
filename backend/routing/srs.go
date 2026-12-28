package routing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ServiceRoutingToggles controls 1-click service routing rules backed by sing-box binary .srs rule-sets
// (with automatic offline domain-suffix fallback before .srs files are synced).
type ServiceRoutingToggles struct {
	RUDirect      bool `json:"ruDirect"`
	YouTubeProxy  bool `json:"youtubeProxy"`
	DiscordProxy  bool `json:"discordProxy"`
	AIProxy       bool `json:"aiProxy"`
	TelegramProxy bool `json:"telegramProxy"`
	BlockAds      bool `json:"blockAds"`
	BlockSpyware  bool `json:"blockSpyware"`
}

// DefaultServiceRoutingToggles returns safe Russian/CIS smart-routing defaults.
func DefaultServiceRoutingToggles() ServiceRoutingToggles {
	return ServiceRoutingToggles{
		RUDirect:      true,
		YouTubeProxy:  true,
		DiscordProxy:  true,
		AIProxy:       true,
		TelegramProxy: true,
		BlockAds:      true,
		BlockSpyware:  true,
	}
}

// SRSEntry describes one official sing-box binary rule-set (.srs) managed locally.
type SRSEntry struct {
	Tag        string `json:"tag"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Path       string `json:"path"`
	Downloaded bool   `json:"downloaded"`
	SizeBytes  int64  `json:"sizeBytes"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// SRSCatalog returns the curated official SagerNet sing-geosite / sing-geoip binary .srs rule-sets.
func SRSCatalog() []SRSEntry {
	return []SRSEntry{
		{
			Tag:   "geosite-ru",
			Title: "GeoSite РФ (банки, госуслуги, RU-сервисы)",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-category-ru.srs",
		},
		{
			Tag:   "geoip-ru",
			Title: "GeoIP РФ (российские подсети)",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/geoip-ru.srs",
		},
		{
			Tag:   "geosite-youtube",
			Title: "YouTube",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-youtube.srs",
		},
		{
			Tag:   "geosite-discord",
			Title: "Discord",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-discord.srs",
		},
		{
			Tag:   "geosite-telegram",
			Title: "Telegram",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-telegram.srs",
		},
		{
			Tag:   "geosite-openai",
			Title: "ChatGPT / OpenAI",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-openai.srs",
		},
		{
			Tag:   "geosite-category-ads-all",
			Title: "Блокировка рекламы и трекеров",
			URL:   "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-category-ads-all.srs",
		},
	}
}

// HasValidSRSMagic verifies that path exists and begins with the sing-box binary SRS header ("SRS").
func HasValidSRSMagic(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	var hdr [3]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return false
	}
	return hdr[0] == 'S' && hdr[1] == 'R' && hdr[2] == 'S'
}

// InspectRuleSets checks the local rulesets directory and returns status for every catalog .srs file.
func InspectRuleSets(cacheDir string) []SRSEntry {
	cat := SRSCatalog()
	for i := range cat {
		if cacheDir == "" {
			continue
		}
		p := filepath.Join(cacheDir, cat[i].Tag+".srs")
		cat[i].Path = p
		if st, err := os.Stat(p); err == nil && !st.IsDir() && HasValidSRSMagic(p) {
			cat[i].Downloaded = true
			cat[i].SizeBytes = st.Size()
			cat[i].UpdatedAt = st.ModTime().Unix()
		}
	}
	return cat
}

// SyncRuleSets downloads and atomically verifies all catalog sing-box .srs files in parallel.
// Optional urlOverrides allows tests or providers to supply custom mirror URLs per tag.
func SyncRuleSets(ctx context.Context, cacheDir string, urlOverrides map[string]string) ([]SRSEntry, error) {
	return SyncRuleSetsWithProxy(ctx, cacheDir, urlOverrides, "")
}

// SyncRuleSetsWithProxy downloads and atomically verifies all catalog sing-box .srs files,
// routing through the active local VPN proxy when proxyURL is provided (critical in regions blocking GitHub).
func SyncRuleSetsWithProxy(ctx context.Context, cacheDir string, urlOverrides map[string]string, proxyURL string) ([]SRSEntry, error) {
	if strings.TrimSpace(cacheDir) == "" {
		return nil, errors.New("srs: empty cache directory")
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, fmt.Errorf("srs: mkdir %s: %w", cacheDir, err)
	}
	cat := SRSCatalog()
	tr := &http.Transport{}
	if p := strings.TrimSpace(proxyURL); p != "" {
		if pu, err := url.Parse(p); err == nil && pu != nil && pu.Host != "" {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	client := &http.Client{Timeout: 25 * time.Second, Transport: tr}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	okCount := 0

	for _, item := range cat {
		targetURL := item.URL
		if urlOverrides != nil {
			if ov, ok := urlOverrides[item.Tag]; ok && strings.TrimSpace(ov) != "" {
				targetURL = strings.TrimSpace(ov)
			}
		}
		destPath := filepath.Join(cacheDir, item.Tag+".srs")
		wg.Add(1)
		go func(tag, u, dest string) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			req.Header.Set("User-Agent", "VALTIS/1.1 sing-box")
			resp, err := client.Do(req)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", tag, err)
				}
				mu.Unlock()
				return
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: HTTP %d", tag, resp.StatusCode)
				}
				mu.Unlock()
				return
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
			if err != nil || len(body) < 4 || body[0] != 'S' || body[1] != 'R' || body[2] != 'S' {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: invalid SRS binary payload", tag)
				}
				mu.Unlock()
				return
			}
			tmp := dest + ".tmp"
			if err := os.WriteFile(tmp, body, 0o600); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			if err := os.Rename(tmp, dest); err != nil {
				_ = os.Remove(tmp)
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			okCount++
			mu.Unlock()
		}(item.Tag, targetURL, destPath)
	}
	wg.Wait()

	entries := InspectRuleSets(cacheDir)
	if okCount == 0 && firstErr != nil {
		return entries, firstErr
	}
	return entries, firstErr
}

// BuildSingBoxSRSSection produces validated sing-box 1.14 `route.rule_set` definitions and
// matching `route.rules` for enabled ServiceRoutingToggles, preferring verified local `.srs` files
// and falling back cleanly to curated domain lists when `.srs` files have not yet been downloaded.
func BuildSingBoxSRSSection(cacheDir string, toggles ServiceRoutingToggles, activeProfile ProfileID) ([]map[string]any, []map[string]any) {
	if activeProfile == ProfileDirect || activeProfile == ProfileGlobal || activeProfile == ProfileCustom {
		return nil, nil
	}

	available := make(map[string]string)
	for _, e := range InspectRuleSets(cacheDir) {
		if e.Downloaded {
			available[e.Tag] = e.Path
		}
	}

	usedTags := make(map[string]bool)
	ruleSets := make([]map[string]any, 0, len(available))
	rules := make([]map[string]any, 0, 8)

	useSRS := func(tag string) bool {
		p, ok := available[tag]
		if !ok {
			return false
		}
		if !usedTags[tag] {
			usedTags[tag] = true
			ruleSets = append(ruleSets, map[string]any{
				"type":   "local",
				"tag":    tag,
				"format": "binary",
				"path":   p,
			})
		}
		return true
	}

	if toggles.BlockAds {
		if useSRS("geosite-category-ads-all") {
			rules = append(rules, map[string]any{
				"rule_set": []string{"geosite-category-ads-all"},
				"action":   "reject",
			})
		} else {
			rules = append(rules, map[string]any{
				"domain_suffix": []string{
					"doubleclick.net", "googlesyndication.com", "googleadservices.com",
					"an.yandex.ru", "mc.yandex.ru", "ads.vk.com", "adfox.ru",
					"taboola.com", "outbrain.com", "criteo.com",
				},
				"action": "reject",
			})
		}
	}
	if toggles.BlockSpyware {
		rules = append(rules, map[string]any{
			"domain_suffix": []string{
				"telemetry.microsoft.com", "vortex.data.microsoft.com", "watson.telemetry.microsoft.com",
				"settings-win.data.microsoft.com", "events.data.microsoft.com",
				"metrics.icloud.com", "app-measurement.com", "firebaselogging.googleapis.com",
				"top-fwz1.mail.ru", "counter.yadro.ru", "pixel.vk.com",
				"appsflyer.com", "adjust.com", "branch.io", "mixpanel.com", "amplitude.com",
				"hotjar.com", "fullstory.com", "clarity.ms", "scorecardresearch.com",
			},
			"action": "reject",
		})
	}
	if toggles.YouTubeProxy {
		if useSRS("geosite-youtube") {
			rules = append(rules, map[string]any{
				"rule_set": []string{"geosite-youtube"},
				"outbound": "proxy",
			})
		} else {
			rules = append(rules, map[string]any{
				"domain_suffix": []string{"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com", "ggpht.com"},
				"outbound":      "proxy",
			})
		}
	}
	if toggles.DiscordProxy {
		if useSRS("geosite-discord") {
			rules = append(rules, map[string]any{
				"rule_set": []string{"geosite-discord"},
				"outbound": "proxy",
			})
		} else {
			rules = append(rules, map[string]any{
				"domain_suffix": []string{"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media"},
				"outbound":      "proxy",
			})
		}
	}
	if toggles.AIProxy {
		if useSRS("geosite-openai") {
			rules = append(rules, map[string]any{
				"rule_set": []string{"geosite-openai"},
				"outbound": "proxy",
			})
		} else {
			rules = append(rules, map[string]any{
				"domain_suffix": []string{"openai.com", "chatgpt.com", "oaiusercontent.com", "oaistatic.com", "claude.ai", "anthropic.com", "gemini.google.com", "perplexity.ai"},
				"outbound":      "proxy",
			})
		}
	}
	if toggles.TelegramProxy {
		if useSRS("geosite-telegram") {
			rules = append(rules, map[string]any{
				"rule_set": []string{"geosite-telegram"},
				"outbound": "proxy",
			})
		} else {
			rules = append(rules, map[string]any{
				"domain_suffix": []string{"telegram.org", "t.me", "telegra.ph", "tdesktop.com"},
				"outbound":      "proxy",
			})
		}
		// Official Telegram AS62041 MTProto DC CIDRs so raw-IP Telegram connections never leak outside VPN
		rules = append(rules, map[string]any{
			"ip_cidr":  []string{"91.108.0.0/16", "149.154.160.0/20", "91.105.192.0/23", "185.76.151.0/24"},
			"outbound": "proxy",
		})
	}
	if toggles.RUDirect && activeProfile != ProfileGlobal {
		var ruTags []string
		if useSRS("geosite-ru") {
			ruTags = append(ruTags, "geosite-ru")
		}
		if useSRS("geoip-ru") {
			ruTags = append(ruTags, "geoip-ru")
		}
		if len(ruTags) > 0 {
			rules = append(rules, map[string]any{
				"rule_set": ruTags,
				"outbound": "direct",
			})
		}
	}

	return ruleSets, rules
}
