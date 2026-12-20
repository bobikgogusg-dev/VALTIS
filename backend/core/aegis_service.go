package core

import (
	"errors"
	"strings"

	"valtis-next/backend/protocols/aegis"
)

func (s *CoreService) ensureAegisLocked() {
	if !s.aegisInit {
		cfg := aegis.DefaultConfig()
		if s.loadedAegis != nil {
			cfg = *s.loadedAegis
		}
		if cfg.Server == "" {
			cfg.Server = "198.51.100.10"
		}
		_ = cfg.NormalizeAndValidate()
		s.aegisCfg = cfg
		s.aegisGearbox, _ = aegis.NewGearbox(cfg)
		s.aegisInit = true
	}
}

// GetAegisConfig returns the unified VALTIS-Aegis protocol configuration with ideal defaults and custom features.
func (s *CoreService) GetAegisConfig() aegis.Config {
	s.mu.Lock()
	s.ensureAegisLocked()
	cp := s.aegisCfg
	cp.CustomFeatures = append([]aegis.CustomFeature(nil), s.aegisCfg.CustomFeatures...)
	cp.SNIPool = append([]string(nil), s.aegisCfg.SNIPool...)
	cp.GearOrder = append([]aegis.GearID(nil), s.aegisCfg.GearOrder...)
	cp.PaddingScheme = append([]string(nil), s.aegisCfg.PaddingScheme...)
	s.mu.Unlock()
	return cp
}

// UpdateAegisConfig validates, persists, and live-reloads the unified VALTIS-Aegis configuration.
func (s *CoreService) UpdateAegisConfig(next aegis.Config) (aegis.Config, error) {
	if strings.TrimSpace(next.Server) == "" {
		next.Server = "198.51.100.10"
	}
	if err := next.NormalizeAndValidate(); err != nil {
		return s.GetAegisConfig(), err
	}
	gb, err := aegis.NewGearbox(next)
	if err != nil {
		return s.GetAegisConfig(), err
	}
	s.mu.Lock()
	s.ensureAegisLocked()
	if s.aegisCfg.LockedByProvider {
		s.mu.Unlock()
		return s.GetAegisConfig(), errors.New("aegis: конфигурация протокола заблокирована политикой провайдера")
	}
	s.aegisCfg = next
	s.aegisGearbox = gb
	s.saveToDiskLocked()
	s.mu.Unlock()

	s.hotReloadIfConnected()
	return s.GetAegisConfig(), nil
}

// ResetAegisDefaults restores the battle-tuned out-of-the-box VALTIS-Aegis settings and built-in features.
func (s *CoreService) ResetAegisDefaults() aegis.Config {
	def := aegis.DefaultConfig()
	s.mu.Lock()
	s.ensureAegisLocked()
	if s.aegisCfg.Server != "" {
		def.Server = s.aegisCfg.Server
		def.ServerPort = s.aegisCfg.ServerPort
		def.UUID = s.aegisCfg.UUID
		def.PublicKey = s.aegisCfg.PublicKey
		def.ShortID = s.aegisCfg.ShortID
		def.CDNDomain = s.aegisCfg.CDNDomain
		def.CDNAddress = s.aegisCfg.CDNAddress
		def.BridgeAddress = s.aegisCfg.BridgeAddress
	} else {
		def.Server = "198.51.100.10"
	}
	_ = def.NormalizeAndValidate()
	s.aegisCfg = def
	s.aegisGearbox, _ = aegis.NewGearbox(def)
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return s.GetAegisConfig()
}

// UpsertAegisFeature creates or updates a custom feature module on top of VALTIS-Aegis after safety validation.
func (s *CoreService) UpsertAegisFeature(feat aegis.CustomFeature) (aegis.Config, error) {
	if err := aegis.ValidateFeature(feat); err != nil {
		return s.GetAegisConfig(), err
	}
	cfg := s.GetAegisConfig()
	replaced := false
	for i := range cfg.CustomFeatures {
		if cfg.CustomFeatures[i].ID == feat.ID {
			cfg.CustomFeatures[i] = feat
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.CustomFeatures = append(cfg.CustomFeatures, feat)
	}
	return s.UpdateAegisConfig(cfg)
}

// ToggleAegisFeature enables or disables one built-in or user-created Aegis feature.
func (s *CoreService) ToggleAegisFeature(id string, enabled bool) (aegis.Config, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return s.GetAegisConfig(), errors.New("aegis: empty feature id")
	}
	cfg := s.GetAegisConfig()
	found := false
	for i := range cfg.CustomFeatures {
		if cfg.CustomFeatures[i].ID == target {
			cfg.CustomFeatures[i].Enabled = enabled
			found = true
			break
		}
	}
	if !found {
		return cfg, errors.New("aegis: feature not found")
	}
	return s.UpdateAegisConfig(cfg)
}

// DeleteAegisFeature deletes a user-created feature (built-in safety features can be disabled instead).
func (s *CoreService) DeleteAegisFeature(id string) (aegis.Config, error) {
	target := strings.TrimSpace(id)
	cfg := s.GetAegisConfig()
	next := make([]aegis.CustomFeature, 0, len(cfg.CustomFeatures))
	deleted := false
	for _, f := range cfg.CustomFeatures {
		if f.ID == target {
			if f.BuiltIn {
				return cfg, errors.New("aegis: встроенную защиту можно отключить, но нельзя удалить")
			}
			deleted = true
			continue
		}
		next = append(next, f)
	}
	if !deleted {
		return cfg, errors.New("aegis: feature not found")
	}
	cfg.CustomFeatures = next
	return s.UpdateAegisConfig(cfg)
}

// ExportAegisCompatBundle produces the single adaptive valtis-aegis:// URI, standard vless:// + anytls://
// URIs for Happ/v2rayN/Hiddify/V2RayTun/Shadowrocket, exact compat matrix, and VPS server JSON configs.
func (s *CoreService) ExportAegisCompatBundle(cfg aegis.Config) (aegis.CompatExportBundle, error) {
	if strings.TrimSpace(cfg.Server) == "" {
		cfg = s.GetAegisConfig()
	}
	return aegis.ExportCompatBundle(cfg)
}

// ObserveAegisWave evaluates a live or simulated TSPU/GFW censorship wave sample and returns the gearbox shift decision.
func (s *CoreService) ObserveAegisWave(sample aegis.TelemetrySample) aegis.ShiftDecision {
	s.mu.Lock()
	s.ensureAegisLocked()
	gb := s.aegisGearbox
	if gb.State() == aegis.StateIdle {
		gb.Start(true)
	}
	dec := gb.Observe(sample)
	if dec.State == aegis.StateShifting {
		dec = gb.CommitShift(true, sample.NetworkType)
		s.aegisCfg.ActiveGear = gb.ActiveGear()
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	return dec
}

// CreateAegisProfile builds a VALTIS-Aegis profile from cfg, imports it into the server list, and persists to disk.
func (s *CoreService) CreateAegisProfile(cfg aegis.Config) ([]Profile, error) {
	uri, err := aegis.EncodeURI(cfg)
	if err != nil {
		return s.GetProfiles(), err
	}
	return s.ImportProfiles(uri)
}
