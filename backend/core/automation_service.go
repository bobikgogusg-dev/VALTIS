package core

import (
	"fmt"
	"os"

	"valtis-next/backend/automation"
)

func (s *CoreService) buildAutostartCmd(cfg automation.Config) string {
	cfg.Normalize()
	exe, _ := os.Executable()
	if exe == "" {
		return ""
	}
	args := ""
	if cfg.AutoConnect == automation.AutoConnectOnLaunch || cfg.AutoConnect == automation.AutoConnectOnOSStart {
		args += " --auto-connect"
	}
	if cfg.StartMinimized {
		args += " --minimized"
	}
	return fmt.Sprintf(`"%s"%s`, exe, args)
}

func (s *CoreService) ensureAutomation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoMgr == nil {
		cfg := automation.DefaultConfig()
		if s.loadedAutomation != nil {
			cfg = *s.loadedAutomation
		}
		cfg.Seed = s.settings.Seed
		s.autoMgr = automation.NewManager(cfg, s.buildAutostartCmd(cfg), nil)
	}
}

// GetAutomationConfig returns Auto-Connect, Subscription Auto-Update, Startup Auto-Tasks, and Notification preferences.
func (s *CoreService) GetAutomationConfig() automation.Config {
	s.ensureAutomation()
	return s.autoMgr.Config()
}

// UpdateAutomationConfig saves automation settings and updates OS startup registration atomically.
func (s *CoreService) UpdateAutomationConfig(cfg automation.Config) (automation.Config, error) {
	s.ensureAutomation()
	updated, err := s.autoMgr.UpdateWithCmd(cfg, s.buildAutostartCmd(cfg))
	if err == nil {
		s.mu.Lock()
		s.saveToDiskLocked()
		s.mu.Unlock()
		s.NotifyBackgroundSubRefreshConfigChanged()
	}
	return updated, err
}
