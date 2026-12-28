package core

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

// TUNServiceInfo describes live availability of the ValtisNext LocalSystem TUN service and wintun.dll.
type TUNServiceInfo struct {
	ServiceRunning bool   `json:"serviceRunning"`
	TUNActive      bool   `json:"tunActive"`
	TUNInterface   string `json:"tunInterface"`
	CanUseTUN      bool   `json:"canUseTun"`
	WintunPresent  bool   `json:"wintunPresent"`
	Message        string `json:"message"`
}

// AttachTUNServiceHooks registers platform elevation & service-install callbacks without exposing func args to Wails.
func AttachTUNServiceHooks(s *CoreService, isElevated func() bool, installFn func() error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.isElevatedFn = isElevated
	s.installTUNServiceFn = installFn
	s.mu.Unlock()
}

func checkWintunBesideExe() bool {
	if runtime.GOOS != "windows" {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	// Prefer bundled wintun.dll next to ValtisNext.exe and verify its PE architecture matches GOARCH.
	bundled := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if st, serr := os.Stat(bundled); serr == nil && !st.IsDir() && st.Size() > 0 {
		if VerifyPEArchMatch(bundled) == nil {
			return true
		}
	}
	if sysRoot := strings.TrimSpace(os.Getenv("SystemRoot")); sysRoot != "" {
		sysPath := filepath.Join(sysRoot, "System32", "wintun.dll")
		if st, serr := os.Stat(sysPath); serr == nil && !st.IsDir() && st.Size() > 0 {
			return VerifyPEArchMatch(sysPath) == nil
		}
	}
	return false
}

// GetTUNServiceStatus reports whether TUN is ready (ValtisNext service or elevation on Windows; root/capabilities on Linux/macOS).
func (s *CoreService) GetTUNServiceStatus() TUNServiceInfo {
	svcRunning, tunAct, tunIface := s.engine.QueryRemoteTUNStatus()
	s.mu.RLock()
	elevFn := s.isElevatedFn
	s.mu.RUnlock()
	elevated := elevFn != nil && elevFn()
	if runtime.GOOS != "windows" {
		msg := "Для режима TUN на Linux/macOS требуются права root (sudo / CAP_NET_ADMIN). Без них используйте Mixed или SOCKS5."
		if elevated {
			msg = "Права root активны · TUN-интерфейс доступен напрямую."
		}
		return TUNServiceInfo{
			ServiceRunning: false,
			TUNActive:      tunAct,
			TUNInterface:   tunIface,
			CanUseTUN:      elevated,
			WintunPresent:  true,
			Message:        msg,
		}
	}
	wintunOK := checkWintunBesideExe()
	canTUN := (svcRunning || elevated) && wintunOK

	msg := "Служба ValtisNext не установлена. Нажмите «Установить TUN-службу» (1 раз), чтобы адаптер valtis-tun0 создавался при вкл/выкл без прав администратора (как в Happ)."
	if svcRunning {
		if tunAct && tunIface != "" {
			msg = "Служба ValtisNext запущена · адаптер " + tunIface + " активен (весь трафик в туннеле)."
		} else {
			msg = "Служба ValtisNext запущена · адаптер valtis-tun0 создается автоматически при подключении без UAC."
		}
	} else if elevated {
		msg = "Запущено от администратора · TUN-адаптер valtis-tun0 доступен напрямую."
	}
	if !wintunOK {
		msg = "Файл wintun.dll не найден или не соответствует архитектуре ПК. Переустановите клиент через VALTIS-Setup."
	}

	return TUNServiceInfo{
		ServiceRunning: svcRunning,
		TUNActive:      tunAct,
		TUNInterface:   tunIface,
		CanUseTUN:      canTUN,
		WintunPresent:  wintunOK,
		Message:        msg,
	}
}

// InstallTUNService invokes a single elevated UAC helper (`ValtisNext.exe --install-service`)
// to install and start the LocalSystem ValtisNext TUN service, then switches active mode to TUN.
func (s *CoreService) InstallTUNService() (TUNServiceInfo, error) {
	s.mu.RLock()
	fn := s.installTUNServiceFn
	s.mu.RUnlock()
	if fn == nil {
		return s.GetTUNServiceStatus(), errors.New("установка TUN-службы поддерживается только на Windows")
	}
	if err := fn(); err != nil {
		return s.GetTUNServiceStatus(), err
	}
	// Switch to TUN mode ONLY after confirming the LocalSystem IPC pipe & matching wintun.dll are truly ready.
	st := s.GetTUNServiceStatus()
	if !st.CanUseTUN {
		return st, errors.New("служба ValtisNext установлена, но TUN-адаптер еще не готов (" + st.Message + ")")
	}
	if _, err := s.SetTunnelMode(string(tunnel.ModeTUN)); err != nil {
		return s.GetTUNServiceStatus(), err
	}
	return s.GetTUNServiceStatus(), nil
}

func (s *CoreService) ensureTunnelEngineLocked() {
	if s.tunnelEng == nil {
		dir := ""
		if s.storagePath != "" {
			dir = filepath.Dir(s.storagePath)
		}
		s.tunnelEng = tunnel.NewEngine(dir, nil)
		// Restore persisted ProxyGuard preference on startup (never silently reset to enabled!)
		if s.settings.ProxyGuard != nil {
			s.tunnelEng.SetProxyGuardEnabled(*s.settings.ProxyGuard)
		}
		// Only treat tunnel engine as explicitly configured if tunnel_config.json existed on disk.
		if s.tunnelEng.HasPersistedConfig() {
			s.tunnelConfigured = true
		}
	}
}

// EnableUnprivilegedDesktopDefaults configures the desktop GUI with smart defaults:
//   - If the ValtisNext LocalSystem TUN service is running (or process is elevated) and wintun.dll is present,
//     defaults to full system TUN mode (valtis-tun0 adapter on/off, exactly like Happ!).
//   - Otherwise falls back to zero-Admin Mixed mode (SOCKS5 :20808 + HTTP :20809 + WinINET System Proxy)
//     and migrates busy legacy 10808/10809 ports cleanly.
func (s *CoreService) EnableUnprivilegedDesktopDefaults() {
	svcReady := s.engine.HasRemoteTUNService()
	s.mu.Lock()
	elevated := s.isElevatedFn != nil && s.isElevatedFn()
	canTUN := (svcReady || elevated) && checkWintunBesideExe()

	s.ensureTunnelEngineLocked()
	alreadyPersisted := s.tunnelEng.HasPersistedConfig()
	eng := s.tunnelEng
	cur := eng.Config()

	if !alreadyPersisted {
		def := tunnel.DefaultConfig()
		def.SOCKS5Port = 20808
		def.HTTPPort = 20809
		if canTUN {
			def.Mode = tunnel.ModeTUN
			def.Mixed = tunnel.MixedOptions{
				EnableTUN:         true,
				EnableSOCKS5:      true,
				EnableHTTP:        true,
				EnableSystemProxy: false,
			}
		} else {
			def.Mode = tunnel.ModeMixed
			def.Mixed = tunnel.MixedOptions{
				EnableTUN:         false,
				EnableSOCKS5:      true,
				EnableHTTP:        true,
				EnableSystemProxy: true,
			}
		}
		_, _ = eng.UpdateConfig(def)
		s.tunnelConfigured = true
	} else if cur.Mode == tunnel.ModeMixed && !cur.Mixed.EnableTUN {
		// Respect the user's persisted tunnel mode choice (never silently overwrite Mixed -> TUN on restart);
		// only repair occupied legacy proxy ports cleanly.
		changed := false
		listen := cur.EffectiveListenAddr()
		if cur.Mixed.EnableSOCKS5 && tunnel.CheckPortFree(listen, cur.SOCKS5Port) != nil {
			cur.SOCKS5Port = 20808
			changed = true
		}
		if (cur.Mixed.EnableHTTP || cur.Mixed.EnableSystemProxy) && tunnel.CheckPortFree(listen, cur.HTTPPort) != nil {
			cur.HTTPPort = 20809
			changed = true
		}
		if changed {
			_, _ = eng.UpdateConfig(cur)
		}
	}
	s.mu.Unlock()
}

// GetTunnelStatus returns the complete live status, modes metadata, kill-switch warning,
// port/TUN conflict details, and provider restrictions for React UI (PHASE T1/T2).
func (s *CoreService) GetTunnelStatus() tunnel.TunnelStatus {
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	eng := s.tunnelEng
	s.mu.Unlock()
	return eng.Status()
}

// updateTunnelConfigNoReload persists TunnelConfig without triggering a nested StartProfile reload.
func (s *CoreService) updateTunnelConfigNoReload(cfg tunnel.TunnelConfig) (tunnel.TunnelStatus, error) {
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	eng := s.tunnelEng
	s.mu.Unlock()

	st, err := eng.UpdateConfig(cfg)
	if err != nil {
		return st, err
	}

	s.mu.Lock()
	s.tunnelConfigured = true
	if st.Config.UsesTUN() {
		s.settings.Mode = "tun"
	} else {
		s.settings.Mode = "proxy"
	}
	s.saveToDiskLocked()
	s.mu.Unlock()
	return eng.Status(), nil
}

// UpdateTunnelConfig updates the 6-mode tunnel configuration and hot-reloads sing-box if connected.
// Rolls back tunnel config if active reload fails so broken modes never persist.
func (s *CoreService) UpdateTunnelConfig(cfg tunnel.TunnelConfig) (tunnel.TunnelStatus, error) {
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	prevCfg := s.tunnelEng.Config()
	s.mu.Unlock()

	st, err := s.updateTunnelConfigNoReload(cfg)
	if err != nil {
		return st, err
	}
	// Hot reload active connection safely through serialized reloadActiveProfile (preserves Kill Switch, zero self-port conflict!)
	if s.engine != nil && s.engine.Status().State == state.StateConnected {
		if rerr := s.reloadActiveProfile(); rerr != nil {
			_, _ = s.updateTunnelConfigNoReload(prevCfg)
			return s.GetTunnelStatus(), rerr
		}
	}
	return s.GetTunnelStatus(), nil
}

// SetTunnelMode is a convenience helper for Quick Settings and conflict-resolution buttons.
func (s *CoreService) SetTunnelMode(mode string) (tunnel.TunnelStatus, error) {
	parsed, err := tunnel.ParseMode(mode)
	if err != nil {
		return s.GetTunnelStatus(), err
	}
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	cfg := s.tunnelEng.Config()
	s.mu.Unlock()
	cfg.Mode = parsed
	return s.UpdateTunnelConfig(cfg)
}

// SetProfileTunnelMode assigns a per-profile tunnel mode override (empty string clears override).
func (s *CoreService) SetProfileTunnelMode(profileID, mode string) (tunnel.TunnelStatus, error) {
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	eng := s.tunnelEng
	s.mu.Unlock()
	st, err := eng.SetProfileMode(profileID, tunnel.TunnelMode(mode))
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	s.tunnelConfigured = true
	isRunning := s.runningProfileID == profileID && s.engine != nil && s.engine.Status().State == state.StateConnected
	s.mu.Unlock()
	if isRunning {
		if rerr := s.reloadActiveProfile(); rerr != nil {
			return s.GetTunnelStatus(), rerr
		}
	}
	return st, nil
}

// applySuggestedFreePortNoReload resolves a busy port conflict inline during StartProfile without recursion.
func (s *CoreService) applySuggestedFreePortNoReload() (tunnel.TunnelStatus, error) {
	st := s.GetTunnelStatus()
	if st.SuggestedPort <= 0 {
		return st, nil
	}
	cfg := st.Config
	switch st.ConflictPortLabel {
	case "socks5":
		cfg.SOCKS5Port = st.SuggestedPort
	case "http":
		cfg.HTTPPort = st.SuggestedPort
	case "tproxy":
		cfg.TProxyPort = st.SuggestedPort
	default:
		switch cfg.Mode {
		case tunnel.ModeSOCKS5:
			cfg.SOCKS5Port = st.SuggestedPort
		case tunnel.ModeHTTP, tunnel.ModeSystemProxy:
			cfg.HTTPPort = st.SuggestedPort
		case tunnel.ModeTProxy:
			cfg.TProxyPort = st.SuggestedPort
		case tunnel.ModeMixed:
			if cfg.Mixed.EnableSOCKS5 {
				cfg.SOCKS5Port = st.SuggestedPort
			} else {
				cfg.HTTPPort = st.SuggestedPort
			}
		}
	}
	return s.updateTunnelConfigNoReload(cfg)
}

// ApplySuggestedFreePort applies the free port suggested by a port-conflict error to the EXACT busy inbound.
func (s *CoreService) ApplySuggestedFreePort() (tunnel.TunnelStatus, error) {
	st, err := s.applySuggestedFreePortNoReload()
	if err != nil {
		return st, err
	}
	if s.engine != nil && s.engine.Status().State == state.StateConnected {
		if rerr := s.reloadActiveProfile(); rerr != nil {
			return s.GetTunnelStatus(), rerr
		}
	}
	return s.GetTunnelStatus(), nil
}

// CleanupTunnelOnExit guarantees Windows WinINET System Proxy settings are restored on shutdown.
func (s *CoreService) CleanupTunnelOnExit() {
	s.mu.Lock()
	eng := s.tunnelEng
	s.mu.Unlock()
	if eng != nil {
		_ = eng.Stop()
	}
}

// CleanupTunnelAfterCrash safely cleans up OS System Proxy ONLY if no newer VPN session has already connected.
func (s *CoreService) CleanupTunnelAfterCrash() {
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	if s.engine != nil && s.engine.Status().State != state.StateIdle {
		return
	}
	s.CleanupTunnelOnExit()
}
