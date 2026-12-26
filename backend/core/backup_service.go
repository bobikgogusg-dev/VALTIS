package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/packet"
	"valtis-next/backend/routing"
	"valtis-next/backend/tunnel"
)

// BackupBundle is a self-contained portable `.valtis-backup` archive containing all client state.
type BackupBundle struct {
	FormatVersion   int                  `json:"formatVersion"`
	AppVersion      string               `json:"appVersion"`
	ExportedAt      int64                `json:"exportedAt"`
	Subscriptions   []Subscription       `json:"subscriptions"`
	Profiles        []Profile            `json:"profiles"`
	ActiveProfileID string               `json:"activeProfileId,omitempty"`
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
	subs := append([]Subscription(nil), s.subscriptions...)
	activeID := s.activeProfileID
	settings := s.settings
	pt := s.packetTuning
	tEng := s.tunnelEng
	s.mu.RUnlock()
	// Use GetProfiles() so subscriptions with owner hide-server-ip=1 never leak RawXrayJSON/RawURI/IPs into backups!
	profs := s.GetProfiles()

	dnsCfg := s.dnsMgr.Config()
	var tunCfg *tunnel.TunnelConfig
	if tEng != nil {
		tc := tEng.Config()
		tunCfg = &tc
	}

	bundle := BackupBundle{
		FormatVersion:   1,
		AppVersion:      "1.1.0",
		ExportedAt:      time.Now().Unix(),
		Subscriptions:   subs,
		Profiles:        profs,
		ActiveProfileID: activeID,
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

	s.mu.Lock()
	if bundle.Subscriptions != nil {
		s.subscriptions = bundle.Subscriptions
	}
	if bundle.Profiles != nil {
		s.profiles = bundle.Profiles
	}
	if bundle.ActiveProfileID != "" {
		s.activeProfileID = bundle.ActiveProfileID
	} else if len(s.profiles) > 0 {
		s.activeProfileID = s.profiles[0].ID
	}
	if bundle.Settings.MixedPort > 0 {
		s.settings = bundle.Settings
	}
	if bundle.PacketTuning != nil {
		s.packetTuning = *bundle.PacketTuning
	}
	tEng := s.tunnelEng
	s.saveToDiskLocked()
	s.mu.Unlock()

	if bundle.UserRules != nil {
		_ = s.routingEng.SetUserRules(bundle.UserRules)
	}
	if bundle.RoutingProfile != "" {
		_ = s.routingEng.SetProfile(bundle.RoutingProfile)
	}
	if bundle.DNSConfig != nil {
		_, _ = s.dnsMgr.Update(*bundle.DNSConfig)
	}
	if bundle.TunnelConfig != nil && tEng != nil {
		_, _ = tEng.UpdateConfig(*bundle.TunnelConfig)
	}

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

func resolveWebDAVTargetURL(cfg WebDAVConfig) (string, error) {
	base := strings.TrimSpace(cfg.URL)
	if base == "" {
		return "", errors.New("укажите URL сервера WebDAV (например, https://webdav.yandex.ru/VALTIS/)")
	}
	low := strings.ToLower(base)
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
		return "", errors.New("WebDAV URL должен начинаться с https:// или http://")
	}
	fname := strings.TrimSpace(cfg.Filename)
	if fname == "" {
		fname = "valtis-backup.json"
	}
	fname = strings.TrimLeft(fname, "/")
	if strings.HasSuffix(base, "/"+fname) || strings.HasSuffix(low, ".json") || strings.HasSuffix(low, ".valtis-backup") {
		return base, nil
	}
	return strings.TrimRight(base, "/") + "/" + fname, nil
}

// WebDAVSyncPush uploads the current VALTIS backup archive to a WebDAV endpoint via HTTP PUT.
func (s *CoreService) WebDAVSyncPush(cfg WebDAVConfig) (string, error) {
	targetURL, err := resolveWebDAVTargetURL(cfg)
	if err != nil {
		return "", err
	}
	payload, err := s.ExportBackupJSON()
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPut, targetURL, bytes.NewBufferString(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "VALTIS/1.1 WebDAV")
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	client := &http.Client{Timeout: 15 * time.Second}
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

// WebDAVSyncPull downloads the VALTIS backup archive from WebDAV via HTTP GET and restores it locally.
func (s *CoreService) WebDAVSyncPull(cfg WebDAVConfig) (BackupImportSummary, error) {
	targetURL, err := resolveWebDAVTargetURL(cfg)
	if err != nil {
		return BackupImportSummary{}, err
	}
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return BackupImportSummary{}, err
	}
	req.Header.Set("User-Agent", "VALTIS/1.1 WebDAV")
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	client := &http.Client{Timeout: 15 * time.Second}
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
