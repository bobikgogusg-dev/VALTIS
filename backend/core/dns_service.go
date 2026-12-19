package core

import "valtis-next/backend/dnsconfig"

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
func (s *CoreService) UpdateDNSConfig(cfg dnsconfig.Config) (dnsconfig.Config, error) {
	s.ensureDNSManager()
	updated, err := s.dnsMgr.Update(cfg)
	if err != nil {
		return updated, err
	}
	s.mu.Lock()
	s.settings.DNSMode = string(updated.Mode)
	s.settings.CustomDNS = updated.ResolvedEndpoint()
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return updated, nil
}
