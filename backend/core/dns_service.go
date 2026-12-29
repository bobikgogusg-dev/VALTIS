package core

import (
	"errors"

	"valtis-next/backend/dnsconfig"
)

func (s *CoreService) ensureDNSManager() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dnsMgr == nil {
		cfg := dnsconfig.DefaultConfig()
		if s.loadedDNS != nil {
			cfg = *s.loadedDNS
		} else {
			if s.settings.DNSMode != "" {
				cfg.Mode = dnsconfig.Mode(s.settings.DNSMode)
			}
			if s.settings.CustomDNS != "" {
				cfg.CustomURL = s.settings.CustomDNS
			}
		}
		s.dnsMgr = dnsconfig.NewManager(cfg)
	}
}

// GetDNSConfig returns the active DNS + AdBlock sinkhole configuration.
func (s *CoreService) GetDNSConfig() dnsconfig.Config {
	s.ensureDNSManager()
	return s.dnsMgr.Config()
}

// UpdateDNSConfig validates, saves DNS configuration (enforcing provider lock), and hot-reloads sing-box.
// Serialized under dnsOpMu so concurrent updates from Settings/Presets never race or clobber newer changes.
func (s *CoreService) UpdateDNSConfig(cfg dnsconfig.Config) (dnsconfig.Config, error) {
	s.dnsOpMu.Lock()
	defer s.dnsOpMu.Unlock()

	s.ensureDNSManager()
	s.mu.RLock()
	maxAnon := s.isMaxAnonymityActiveLocked()
	s.mu.RUnlock()
	if maxAnon && (cfg.Mode == dnsconfig.ModeDefault || cfg.RUDirectDNS) {
		return s.dnsMgr.Config(), errors.New("в режиме Максимальной анонимности запрещен системный DNS и обход DNS для РФ; переключите режим в Настройках -> Безопасность")
	}
	prev := s.dnsMgr.Config()
	updated, err := s.dnsMgr.Update(cfg)
	if err != nil {
		return updated, err
	}
	s.mu.Lock()
	prevMode := s.settings.DNSMode
	prevCustom := s.settings.CustomDNS
	s.settings.DNSMode = string(updated.Mode)
	s.settings.CustomDNS = updated.ResolvedEndpoint()
	saveErr := s.saveToDiskLockedErr()
	if saveErr != nil {
		s.settings.DNSMode = prevMode
		s.settings.CustomDNS = prevCustom
		s.mu.Unlock()
		_, _ = s.dnsMgr.Update(prev)
		return prev, saveErr
	}
	s.mu.Unlock()
	if rerr := s.reloadActiveProfile(); rerr != nil {
		_, _ = s.dnsMgr.Update(prev)
		s.mu.Lock()
		s.settings.DNSMode = prevMode
		s.settings.CustomDNS = prevCustom
		s.saveToDiskLocked()
		s.mu.Unlock()
		return prev, rerr
	}
	return updated, nil
}
