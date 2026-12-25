package core

import (
	"fmt"
	"os"

	"valtis-next/backend/automation"
)

func (s *CoreService) ensureAutomation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoMgr == nil {
		exe, _ := os.Executable()
		cmd := ""
		if exe != "" {
			cmd = fmt.Sprintf(`"%s" --auto-connect`, exe)
		}
		cfg := automation.DefaultConfig()
		if s.loadedAutomation != nil {
			cfg = *s.loadedAutomation
		}
		cfg.Seed = s.settings.Seed
		s.autoMgr = automation.NewManager(cfg, cmd, nil)
	}
}

// GetAutomationConfig returns Auto-Connect, Subscription Auto-Update, and Notification preferences.
func (s *CoreService) GetAutomationConfig() automation.Config {
	s.ensureAutomation()
	return s.autoMgr.Config()
}

// UpdateAutomationConfig saves automation settings and updates Windows HKCU Run entry when on_os_start is chosen.
func (s *CoreService) UpdateAutomationConfig(cfg automation.Config) (automation.Config, error) {
	s.ensureAutomation()
	updated, err := s.autoMgr.Update(cfg)
	if err == nil {
		s.mu.Lock()
		s.saveToDiskLocked()
		s.mu.Unlock()
		s.NotifyBackgroundSubRefreshConfigChanged()
	}
	return updated, err
}
