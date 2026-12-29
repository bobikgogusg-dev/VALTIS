package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"valtis-next/backend/autoswitch"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/packet"
	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
	"valtis-next/backend/tunnel"
)

// BackupBundle is a self-contained portable `.valtis-backup` archive containing all client state.
type BackupBundle struct {
	FormatVersion         int                  `json:"formatVersion"`
	AppVersion            string               `json:"appVersion"`
	ExportedAt            int64                `json:"exportedAt"`
	Subscriptions         []Subscription       `json:"subscriptions"`
	ExcludedProtectedSubs []string             `json:"excludedProtectedSubs,omitempty"`
	Profiles              []Profile            `json:"profiles"`
	ActiveProfileID       string               `json:"activeProfileId,omitempty"`
	Settings        ClientSettings       `json:"settings"`
	PacketTuning    *packet.TuningConfig `json:"packetTuning,omitempty"`
	UserRules       []routing.Rule       `json:"userRules,omitempty"`
	RoutingProfile  routing.ProfileID    `json:"routingProfile,omitempty"`
	DNSConfig       *dnsconfig.Config    `json:"dnsConfig,omitempty"`
	TunnelConfig    *tunnel.TunnelConfig `json:"tunnelConfig,omitempty"`
}

// BackupImportSummary reports what was restored from a `.valtis-backup` or WebDAV cloud sync.
type BackupImportSummary struct {
	Subscriptions int    `json:"subscriptions"`
	Profiles      int    `json:"profiles"`
	UserRules     int    `json:"userRules"`
	Message       string `json:"message"`
}

// WebDAVConfig defines credentials for optional WebDAV cloud backup/sync (Yandex Disk, Nextcloud, OwnCloud).
type WebDAVConfig struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	Filename string `json:"filename"`
}

// ExportBackupJSON serializes all VALTIS subscriptions, profiles, routing rules, DNS, tunnel, and settings.
func (s *CoreService) ExportBackupJSON() (string, error) {
	s.ensureRoutingEngine()
	s.ensureDNSManager()

	s.mu.RLock()
	protectedSubIDs := make(map[string]bool)
	subs := make([]Subscription, 0, len(s.subscriptions))
	var excludedProtected []string
	for _, sub := range s.subscriptions {
		if sub.HideServerIP || (sub.OwnerPolicy != nil && sub.OwnerPolicy.LockExport) {
			protectedSubIDs[sub.ID] = true
			excludedProtected = append(excludedProtected, sub.Name)
			continue
		}
		subs = append(subs, sub)
	}
	activeID := s.activeProfileID
	settings := s.settings
	pt := s.packetTuning
	tEng := s.tunnelEng
	s.mu.RUnlock()
	// Exclude profiles belonging to hide-server-ip / lock-export subscriptions so secret URLs/configs never leak
	// and backup restore never imports unusable redacted profiles.
	allProfs := s.GetProfiles()
	profs := make([]Profile, 0, len(allProfs))
	for _, p := range allProfs {
		if p.SubID != "" && protectedSubIDs[p.SubID] {
			if p.ID == activeID {
				activeID = ""
			}
			continue
		}
		profs = append(profs, p)
	}

	dnsCfg := s.dnsMgr.Config()
	var tunCfg *tunnel.TunnelConfig
	if tEng != nil {
		tc := tEng.Config()
		tunCfg = &tc
	}

	bundle := BackupBundle{
		FormatVersion:         1,
		AppVersion:            "1.5.1",
		ExportedAt:            time.Now().Unix(),
		Subscriptions:         subs,
		ExcludedProtectedSubs: excludedProtected,
		Profiles:              profs,
		ActiveProfileID:       activeID,
		Settings:        settings,
		PacketTuning:    &pt,
		UserRules:       s.routingEng.UserRules(),
		RoutingProfile:  s.routingEng.ActiveProfileID(),
		DNSConfig:       &dnsCfg,
		TunnelConfig:    tunCfg,
	}
	b, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ImportBackupJSON validates and restores a `.valtis-backup` JSON bundle into the running CoreService.
func (s *CoreService) ImportBackupJSON(raw string) (BackupImportSummary, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return BackupImportSummary{}, errors.New("пустой файл резервной копии")
	}
	var bundle BackupBundle
	if err := json.Unmarshal([]byte(trimmed), &bundle); err != nil {
		return BackupImportSummary{}, fmt.Errorf("некорректный JSON резервной копии: %w", err)
	}
	if bundle.FormatVersion <= 0 {
		return BackupImportSummary{}, errors.New("неподдерживаемый формат файла .valtis-backup")
	}

	s.ensureRoutingEngine()
	s.ensureDNSManager()

	// Validate & sanitize untrusted backup payload before committing (10m4):
	// enforce mandatory HWID, sanitize SVG/custom icons, sanitize sing-box outbounds, and never auto-select LTE!
	if bundle.Subscriptions != nil {
		for i := range bundle.Subscriptions {
			if cleanIcon, err := ValidateCustomIcon(bundle.Subscriptions[i].CustomIcon); err == nil {
				bundle.Subscriptions[i].CustomIcon = cleanIcon
			} else {
				bundle.Subscriptions[i].CustomIcon = ""
			}
			if cleanOwnerIcon, err := ValidateCustomIcon(bundle.Subscriptions[i].OwnerIcon); err == nil {
				bundle.Subscriptions[i].OwnerIcon = cleanOwnerIcon
			} else {
				bundle.Subscriptions[i].OwnerIcon = ""
			}
		}
	}
	if bundle.Profiles != nil {
		for i := range bundle.Profiles {
			if cleanIcon, err := ValidateCustomIcon(bundle.Profiles[i].CustomIcon); err == nil {
				bundle.Profiles[i].CustomIcon = cleanIcon
			} else {
				bundle.Profiles[i].CustomIcon = ""
			}
			if bundle.Profiles[i].Outbound != nil {
				sanitizeSingBoxOutboundMap(bundle.Profiles[i].Outbound)
			}
		}
	}

	// Apply Routing, DNS, and Tunnel BEFORE saving to disk so persistence captures the new state cleanly (10m13)!
	if bundle.UserRules != nil {
		_ = s.routingEng.SetUserRules(bundle.UserRules)
	}
	if bundle.RoutingProfile != "" {
		_ = s.routingEng.SetProfile(bundle.RoutingProfile)
	}
	if bundle.DNSConfig != nil {
		_, _ = s.dnsMgr.Update(*bundle.DNSConfig)
	}

	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	tEng := s.tunnelEng
	if bundle.Subscriptions != nil {
		s.subscriptions = bundle.Subscriptions
	}
	if bundle.Profiles != nil {
		s.profiles = bundle.Profiles
	}
	chosenActive := strings.TrimSpace(bundle.ActiveProfileID)
	if chosenActive != "" {
		validActive := false
		for _, p := range s.profiles {
			if p.ID == chosenActive {
				// Never silently activate an LTE node on backup restore
				if !autoswitch.IsLTELocationName(p.Name) {
					validActive = true
				}
				break
			}
		}
		if !validActive {
			chosenActive = ""
		}
	}
	if chosenActive != "" {
		s.activeProfileID = chosenActive
	} else if len(s.profiles) > 0 {
		s.activeProfileID = pickFirstNonLTEProfileID(s.profiles)
	}
	if bundle.Settings.MixedPort > 0 {
		st := bundle.Settings
		st.SendHWID = true // Mandatory HWID binding: never disabled via backup import
		s.settings = st
	}
	if bundle.PacketTuning != nil {
		pt := *bundle.PacketTuning
		pt.Normalize()
		s.packetTuning = pt
	}
	s.ruleSet = s.routingEng.ActiveRuleSet()
	s.saveToDiskLocked()
	s.mu.Unlock()

	if bundle.TunnelConfig != nil && tEng != nil {
		_, _ = tEng.UpdateConfig(*bundle.TunnelConfig)
	}
	s.hotReloadIfConnected()

	summary := BackupImportSummary{
		Subscriptions: len(bundle.Subscriptions),
		Profiles:      len(bundle.Profiles),
		UserRules:     len(bundle.UserRules),
		Message:       fmt.Sprintf("Восстановлено: подписок %d, серверов %d, правил %d", len(bundle.Subscriptions), len(bundle.Profiles), len(bundle.UserRules)),
	}
	s.engine.AppendLog("INFO", "[BACKUP] "+summary.Message)
	s.NotifyUser("success", "Резервная копия восстановлена", summary.Message)
	return summary, nil
}

var allowLoopbackWebDAVForTest bool

func validateWebDAVHost(u *url.URL) error {
	if u == nil || u.Host == "" {
		return errors.New("некорректный URL сервера WebDAV")
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if allowLoopbackWebDAVForTest && (host == "127.0.0.1" || host == "::1" || host == "localhost") &&
		(strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) {
		return nil
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("WebDAV требует защищенный https:// (открытый http:// запрещен во избежание утечки пароля и ключей)")
	}
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".lan") || strings.HasSuffix(host, ".home.arpa") {
		return errors.New("локальные и внутренние домены запрещены для WebDAV (защита от SSRF)")
	}
	if ip := net.ParseIP(host); ip != nil && probe.IsPrivateOrRestrictedIP(ip) {
		return errors.New("приватные и локальные IP запрещены для WebDAV (защита от SSRF)")
	}
	return nil
}

func resolveWebDAVTargetURL(cfg WebDAVConfig) (string, error) {
	base := strings.TrimSpace(cfg.URL)
	if base == "" {
		return "", errors.New("укажите URL сервера WebDAV (например, https://webdav.yandex.ru/VALTIS/)")
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("некорректный WebDAV URL: %w", err)
	}
	if err := validateWebDAVHost(u); err != nil {
		return "", err
	}
	fname := strings.TrimSpace(cfg.Filename)
	if fname == "" {
		fname = "valtis-backup.json"
	}
	// Block path traversal in filename (`../`, `\`, subdirectories)
	if strings.Contains(fname, "..") || strings.ContainsAny(fname, `/\`) || filepath.Base(fname) != fname {
		return "", errors.New("имя файла WebDAV не должно содержать пути или '..'")
	}
	low := strings.ToLower(base)
	if strings.HasSuffix(base, "/"+fname) || strings.HasSuffix(low, ".json") || strings.HasSuffix(low, ".valtis-backup") {
		return base, nil
	}
	return strings.TrimRight(base, "/") + "/" + fname, nil
}

func (s *CoreService) buildWebDAVHTTPClient(origHost string) *http.Client {
	tr := &http.Transport{DisableKeepAlives: true}
	if p := s.activeLocalSubscriptionProxyURL(); p != "" {
		if pu, err := url.Parse(p); err == nil && pu != nil && pu.Host != "" {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many WebDAV redirects")
			}
			if err := validateWebDAVHost(req.URL); err != nil {
				return err
			}
			// Strip Basic Auth credentials on any cross-host redirect!
			if !strings.EqualFold(req.URL.Host, origHost) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

// WebDAVSyncPush uploads the current VALTIS backup archive to a WebDAV endpoint via HTTPS PUT.
func (s *CoreService) WebDAVSyncPush(cfg WebDAVConfig) (string, error) {
	targetURL, err := resolveWebDAVTargetURL(cfg)
	if err != nil {
		return "", err
	}
	payload, err := s.ExportBackupJSON()
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(targetURL)
	req, err := http.NewRequest(http.MethodPut, targetURL, bytes.NewBufferString(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "VALTIS/1.5 WebDAV")
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	client := s.buildWebDAVHTTPClient(u.Host)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("WebDAV PUT failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("WebDAV сервер вернул HTTP %d (проверьте логин, пароль приложения и папку)", resp.StatusCode)
	}
	msg := fmt.Sprintf("Резервная копия отправлена в WebDAV (%d КБ)", (len(payload)+1023)/1024)
	s.engine.AppendLog("INFO", "[WEBDAV] "+msg)
	return msg, nil
}

// WebDAVSyncPull downloads the VALTIS backup archive from WebDAV via HTTPS GET and restores it locally.
func (s *CoreService) WebDAVSyncPull(cfg WebDAVConfig) (BackupImportSummary, error) {
	targetURL, err := resolveWebDAVTargetURL(cfg)
	if err != nil {
		return BackupImportSummary{}, err
	}
	u, _ := url.Parse(targetURL)
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return BackupImportSummary{}, err
	}
	req.Header.Set("User-Agent", "VALTIS/1.5 WebDAV")
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	client := s.buildWebDAVHTTPClient(u.Host)
	resp, err := client.Do(req)
	if err != nil {
		return BackupImportSummary{}, fmt.Errorf("WebDAV GET failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return BackupImportSummary{}, fmt.Errorf("WebDAV сервер вернул HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return BackupImportSummary{}, err
	}
	return s.ImportBackupJSON(string(body))
}
