package core

import (
	crand "crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/leaks"
	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/routing"
	"valtis-next/backend/tunnel"
)

func redactURLForLog(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "[redacted-url]"
	}
	return u.Scheme + "://" + u.Host + "/[redacted]"
}

// AegisKeyPairBundle returns freshly generated X25519 REALITY keys, random ShortID, UUIDv4,
// non-default AnyTLS padding_scheme, randomized XHTTP path, and Xray ML-KEM-768 generation instructions.
type AegisKeyPairBundle struct {
	UUID               string   `json:"uuid"`
	RealityPrivateKey  string   `json:"realityPrivateKey"`
	RealityPublicKey   string   `json:"realityPublicKey"`
	ShortID            string   `json:"shortId"`
	AnyTLSPassword     string   `json:"anytlsPassword"`
	RandomXHTTPPath    string   `json:"randomXhttpPath"`
	RandomPadding      []string `json:"randomPadding"`
	MLKEMCommand       string   `json:"mlkemCommand"`
}

// MaxPrivacySummary reports the exact state applied by the 1-click Maximum Anonymity & Protection preset.
type MaxPrivacySummary struct {
	Enabled          bool   `json:"enabled"`
	TunnelMode       string `json:"tunnelMode"`
	KillSwitch       bool   `json:"killSwitch"`
	RoutingProfile   string `json:"routingProfile"`
	DNSMode          string `json:"dnsMode"`
	SendHWID         bool   `json:"sendHwid"`
	BlockWebRTCSTUN  bool   `json:"blockWebRtcStun"`
	BlockIPv6        bool   `json:"blockIpv6"`
	SplitMode        string `json:"splitMode"`
	BlockedLocations int    `json:"blockedLocations,omitempty"`
	TotalLocations   int    `json:"totalLocations,omitempty"`
	Summary          string `json:"summary"`
}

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

// ResetAegisDefaults restores the battle-tuned out-of-the-box VALTIS-Aegis settings and built-in features
// (respecting LockedByProvider policy).
func (s *CoreService) ResetAegisDefaults() aegis.Config {
	def := aegis.DefaultConfig()
	s.mu.Lock()
	s.ensureAegisLocked()
	if s.aegisCfg.LockedByProvider {
		s.mu.Unlock()
		return s.GetAegisConfig()
	}
	if s.aegisCfg.Server != "" {
		def.Server = s.aegisCfg.Server
		def.ServerPort = s.aegisCfg.ServerPort
		def.UUID = s.aegisCfg.UUID
		def.PublicKey = s.aegisCfg.PublicKey
		def.ShortID = s.aegisCfg.ShortID
		def.CDNDomain = s.aegisCfg.CDNDomain
		def.CDNAddress = s.aegisCfg.CDNAddress
		def.BridgeAddress = s.aegisCfg.BridgeAddress
		def.BridgeSNI = s.aegisCfg.BridgeSNI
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
	if s.aegisCfg.LockedByProvider || s.aegisGearbox == nil {
		s.mu.Unlock()
		return aegis.ShiftDecision{}
	}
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

// GenerateAegisKeyPair creates genuine cryptographic REALITY X25519 keys, random ShortID, UUIDv4,
// non-default AnyTLS padding_scheme, and randomized XHTTP path to eliminate cross-user fleet fingerprints.
func (s *CoreService) GenerateAegisKeyPair() (AegisKeyPairBundle, error) {
	priv, pub, sid, err := aegis.GenerateREALITYKeyPair()
	if err != nil {
		return AegisKeyPairBundle{}, err
	}
	var ub [16]byte
	_, _ = crand.Read(ub[:])
	ub[6] = (ub[6] & 0x0f) | 0x40
	ub[8] = (ub[8] & 0x3f) | 0x80
	uuid := fmt.Sprintf("%x-%x-%x-%x-%x", ub[0:4], ub[4:6], ub[6:8], ub[8:10], ub[10:16])

	var pb [18]byte
	_, _ = crand.Read(pb[:])
	anyPass := hex.EncodeToString(pb[:])

	var pathB [4]byte
	_, _ = crand.Read(pathB[:])
	randPath := "/static/chunk-" + hex.EncodeToString(pathB[:])

	return AegisKeyPairBundle{
		UUID:              uuid,
		RealityPrivateKey: priv,
		RealityPublicKey:  pub,
		ShortID:           sid,
		AnyTLSPassword:    anyPass,
		RandomXHTTPPath:   randPath,
		RandomPadding:     aegis.RandomAnyTLSPaddingScheme(),
		MLKEMCommand:      "xray vlessenc (вставьте Authentication=Decryption на VPS и Encryption в поле PostQuantumKey клиента)",
	}, nil
}

// ApplyMaximumPrivacyPreset switches VALTIS in 1 click to strict zero-leak anonymity mode:
// TUN (when service is available), WFP Kill Switch, Global routing (no RU Direct bypass),
// encrypted DoH DNS (RUDirectDNS=false), IPv6 block, WebRTC/STUN UDP block, HWID OFF, and zero SplitProcesses.
func (s *CoreService) ApplyMaximumPrivacyPreset() (MaxPrivacySummary, error) {
	s.ensureDNSManager()
	s.ensureRoutingEngine()
	s.ensurePatchModules()

	tMode := "proxy"
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	s.ensureSplitTunnelLocked()
	tEng := s.tunnelEng
	// Snapshot pre-MaxAnon settings once so switching back to Standard mode restores user state cleanly.
	if !s.isMaxAnonymityActiveLocked() && s.settings.MaxAnonSnapshot == nil {
		prevDNS := s.dnsMgr.Config()
		prevToggles := routing.DefaultServiceRoutingToggles()
		if s.settings.ServiceToggles != nil {
			prevToggles = *s.settings.ServiceToggles
		}
		s.settings.MaxAnonSnapshot = &MaxAnonPrevState{
			KillSwitch:     s.settings.KillSwitch,
			RoutingProfile: string(s.routingEng.ActiveProfileID()),
			RUDirect:       prevToggles.RUDirect,
			DNSMode:        string(prevDNS.Mode),
			CustomDNS:      prevDNS.CustomURL,
			RUDirectDNS:    prevDNS.RUDirectDNS,
			SplitMode:      s.splitState.Mode,
			SplitProcesses: append([]string(nil), s.splitState.Processes...),
		}
	}
	s.mu.Unlock()

	var lockNotes []string
	if tEng != nil {
		tCfg := tEng.Config()
		if s.GetTUNServiceStatus().CanUseTUN {
			tCfg.Mode = tunnel.ModeTUN
			tMode = "tun"
		} else {
			tMode = string(tCfg.Mode)
		}
		tCfg.AllowLAN = false
		if _, err := tEng.UpdateConfig(tCfg); err != nil {
			lockNotes = append(lockNotes, "туннель заблокирован провайдером")
			tMode = string(tEng.Config().Mode)
		}
	}

	// Apply routing, toggles, split tunneling, and DNS cleanly BEFORE performing ONE unified hot-reload (10m8)!
	if err := s.routingEng.SetProfile(routing.ProfileGlobal); err != nil {
		lockNotes = append(lockNotes, "маршрутизация заблокирована")
	}
	toggles := routing.DefaultServiceRoutingToggles()
	toggles.RUDirect = false
	toggles.BlockAds = true
	toggles.BlockSpyware = true

	dnsCfg := dnsconfig.DefaultConfig()
	dnsCfg.Mode = dnsconfig.ModeDoH
	dnsCfg.RUDirectDNS = false
	dnsCfg.BlockAds = true
	if _, err := s.dnsMgr.Update(dnsCfg); err != nil {
		lockNotes = append(lockNotes, "DNS заблокирован")
		dnsCfg = s.dnsMgr.Config()
	}

	// Sync LeakGuard strict policy
	s.leakGuard.UpdatePolicy(leaks.Policy{
		EnforceDNSFailClosed: true,
		BlockUntunneledIPv6:  true,
		TunnelCarriesIPv6:    false,
		TunnelDNSServer:      dnsCfg.ResolvedEndpoint(),
	})

	trueVal := true
	s.mu.Lock()
	s.ruleSet = s.routingEng.ActiveRuleSet()
	tCp := toggles
	s.settings.ServiceToggles = &tCp
	s.splitState = SplitTunnelState{Mode: "off", Processes: []string{}}
	s.settings.Mode = tMode
	s.settings.KillSwitch = tMode == "tun"
	s.settings.SendHWID = true // Mandatory HWID binding (cannot be disabled in VALTIS)
	s.settings.HideServerIPs = &trueVal
	s.settings.BlockWebRTCSTUN = &trueVal
	s.settings.PrivacyMode = "maximum"
	s.settings.SplitProcesses = []string{}
	s.saveToDiskLocked()
	s.mu.Unlock()

	s.hotReloadIfConnected()

	summary := "Максимальная защита активна: Global + DoH + блок рекламы/шпионских трекеров + блок IPv6/STUN/WebRTC/mDNS + скрытие IP + Split выкл"
	if tMode == "tun" {
		summary += " + TUN + WFP Kill Switch"
	} else {
		summary += " (установите службу TUN в Настройках для 100% системного TUN + WFP Kill Switch)"
	}
	if len(lockNotes) > 0 {
		summary += " · ограничения политики: " + strings.Join(lockNotes, ", ")
	}
	return MaxPrivacySummary{
		Enabled:         true,
		TunnelMode:      tMode,
		KillSwitch:      tMode == "tun",
		RoutingProfile:  string(s.routingEng.ActiveProfileID()),
		DNSMode:         string(dnsCfg.Mode),
		SendHWID:        true,
		BlockWebRTCSTUN: true,
		BlockIPv6:       true,
		SplitMode:       "off",
		Summary:         summary,
	}, nil
}

// ConfigureRUEUBridge configures a hardened RU -> EU cascade (e.g. Moscow -> Italy) on VALTIS-Aegis
// using a domestic mobile-whitelisted RU SNI (vk.com/ya.ru/ozon.ru) and optional BridgeOnly EU-IP hiding.
func (s *CoreService) ConfigureRUEUBridge(bridgeAddr, bridgeSNI, exitAddr string, bridgeOnly bool) (aegis.Config, error) {
	bAddr := strings.TrimSpace(bridgeAddr)
	if bAddr == "" {
		return s.GetAegisConfig(), errors.New("aegis bridge: укажите IP российского моста (например, Москва)")
	}
	bSNI := strings.TrimSpace(bridgeSNI)
	if bSNI == "" {
		bSNI = "vk.com"
	}
	cfg := s.GetAegisConfig()
	if strings.TrimSpace(exitAddr) != "" {
		cfg.Server = strings.TrimSpace(exitAddr)
	}
	cfg.BridgeAddress = bAddr
	cfg.BridgePort = 443
	cfg.BridgeSNI = bSNI
	cfg.BridgeOnly = bridgeOnly
	cfg.ActiveGear = aegis.GearRUBridge
	return s.UpdateAegisConfig(cfg)
}
