package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"valtis-next/backend/automation"
	"valtis-next/backend/autoswitch"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/netselect"
	"valtis-next/backend/packet"
	"valtis-next/backend/ping"
	"valtis-next/backend/probe"
	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/routing"
)

type persistedData struct {
	Subscriptions        []Subscription          `json:"subscriptions"`
	Profiles             []Profile               `json:"profiles"`
	ActiveProfileID      string                  `json:"activeProfileId"`
	ManualSelected       *bool                   `json:"manualSelected,omitempty"`
	CrashReportOptIn     *bool                   `json:"crashReportOptIn,omitempty"`
	Settings             ClientSettings          `json:"settings"`
	SplitTunnel          *SplitTunnelState       `json:"splitTunnel,omitempty"`
	PacketTuning         *packet.TuningConfig    `json:"packetTuning,omitempty"`
	PingConfig           *ping.Config            `json:"pingConfig,omitempty"`
	NotificationSettings *NotificationSettings   `json:"notificationSettings,omitempty"`
	AutomationConfig     *automation.Config      `json:"automationConfig,omitempty"`
	DNSConfig            *dnsconfig.Config       `json:"dnsConfig,omitempty"`
	AutoSwitchConfig     *autoswitch.Config      `json:"autoSwitchConfig,omitempty"`
	AutoProtocolPolicy   string                  `json:"autoProtocolPolicy,omitempty"`
	ActiveRoutingProfile string                  `json:"activeRoutingProfile,omitempty"`
	CustomRuleSets       []routing.CustomRuleSet `json:"customRuleSets,omitempty"`
	UserPresets          []UserPreset            `json:"userPresets,omitempty"`
	AegisConfig          *aegis.Config           `json:"aegisConfig,omitempty"`
	TrafficCounters      *TrafficCountersStore   `json:"trafficCounters,omitempty"`
	ProbeSettings        *probe.Settings         `json:"probeSettings,omitempty"`
}

func (s *CoreService) resetLoadedStateLocked() {
	s.subscriptions = []Subscription{}
	s.profiles = []Profile{}
	s.activeProfileID = ""
	s.settings = DefaultClientSettings()
	s.storageReadOnlyErr = ""
	s.customRuleSets = nil
	s.userPresets = nil
	s.splitState = SplitTunnelState{}
	s.loadedAutomation = nil
	s.loadedDNS = nil
	s.loadedAutoSwitch = nil
	s.loadedManualSelected = nil
	s.loadedCrashOptIn = nil
	s.loadedNetPolicy = ""
	s.loadedRoutingProfile = ""
	s.loadedAegis = nil
	s.loadedProbeSettings = nil
	s.aegisInit = false
	s.trafficStore = TrafficCountersStore{}
	s.trafficStoreInit = false
	s.notifyCfgInit = false
	s.customStore = nil
	s.tunnelEng = nil
	s.tunnelConfigured = false
	s.routingEng = nil
	s.dnsMgr = nil
	s.autoSwitch = nil
	s.autoMgr = nil
}

// AttachStorage binds a JSON persistence file path so subscriptions, profiles, custom icons,
// packet tuning, ping config, provider cache, and settings survive restarts.
func (s *CoreService) AttachStorage(filePath string) error {
	if filePath == "" {
		return nil
	}
	cleanPath := filepath.Clean(filePath)
	s.mu.Lock()
	switching := s.storagePath != "" && !strings.EqualFold(filepath.Clean(s.storagePath), cleanPath)
	s.storagePath = cleanPath
	if switching {
		s.resetLoadedStateLocked()
	}
	s.mu.Unlock()
	s.initPlatformFeatures(filepath.Dir(cleanPath))
	return s.loadFromDisk()
}

func (s *CoreService) loadFromDisk() error {
	s.mu.Lock()
	path := s.storagePath
	s.mu.Unlock()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		// Lock persistence read-only on transient/permission ReadFile failures so SaveWindowSize
		// or other saves cannot overwrite the user's existing data with an empty snapshot.
		s.mu.Lock()
		s.storageReadOnlyErr = fmt.Sprintf("не удалось прочитать %s (%v); перезапись заблокирована", filepath.Base(path), err)
		s.mu.Unlock()
		if s.engine != nil {
			s.engine.AppendLog("ERR", "[STORAGE] "+s.storageReadOnlyErr)
		}
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	preserveUnreadable := func(reason string, cause error) error {
		bakPath := fmt.Sprintf("%s.unreadable-%d.bak", path, time.Now().UTC().Unix())
		bakBytes := raw
		if runtime.GOOS == "windows" && !isStorageProtected(raw) {
			if enc, perr := protectStorageBytes(raw); perr == nil && len(enc) > 0 {
				bakBytes = enc
			}
		}
		bakNote := "резервная копия сохранена в " + filepath.Base(bakPath)
		if werr := WriteFileAtomic(bakPath, bakBytes, 0o600); werr != nil {
			bakNote = fmt.Sprintf("не удалось сохранить резервную копию (%v)", werr)
		}
		msg := fmt.Sprintf("не удалось расшифровать/прочитать %s (%s: %v); %s (перезапись заблокирована)",
			filepath.Base(path), reason, cause, bakNote)
		s.mu.Lock()
		s.storageReadOnlyErr = msg
		s.mu.Unlock()
		if s.engine != nil {
			s.engine.AppendLog("ERR", "[STORAGE] "+msg)
		}
		return fmt.Errorf("storage: %s", msg)
	}
	wasProtected := isStorageProtected(raw)
	b, err := unprotectStorageBytes(raw)
	if err != nil {
		return preserveUnreadable("DPAPI / другой пользователь Windows", err)
	}
	var d persistedData
	if err := json.Unmarshal(b, &d); err != nil {
		return preserveUnreadable("поврежденный JSON", err)
	}
	s.mu.Lock()
	s.storageReadOnlyErr = ""
	defer s.mu.Unlock()
	if d.Subscriptions != nil {
		s.subscriptions = d.Subscriptions
	}
	if d.Profiles != nil {
		// Only rebuild missing Outbound maps from RawURI; NEVER clobber valid edited VLESS TCP JSON outbounds
		// (valid VLESS TCP has no "transport" key!).
		for i := range d.Profiles {
			if d.Profiles[i].Protocol == "vless" && d.Profiles[i].RawURI != "" && len(d.Profiles[i].Outbound) == 0 {
				if reparsed, perr := ParseURI(d.Profiles[i].RawURI); perr == nil {
					d.Profiles[i].Outbound = reparsed.Outbound
				}
			}
		}
		s.profiles = d.Profiles
	}
	if d.ActiveProfileID != "" {
		s.activeProfileID = d.ActiveProfileID
	}
	if d.ManualSelected != nil {
		ms := *d.ManualSelected
		s.loadedManualSelected = &ms
		if s.autoSwitch != nil {
			s.autoSwitch.SetManualSelection(ms)
		}
	}
	if d.CrashReportOptIn != nil {
		co := *d.CrashReportOptIn
		s.loadedCrashOptIn = &co
		if s.crashRep != nil {
			s.crashRep.SetOptIn(co)
		}
	}
	if d.SplitTunnel != nil && d.SplitTunnel.Mode != "" {
		st := *d.SplitTunnel
		st.Processes = append([]string(nil), st.Processes...)
		s.splitState = st
	}
	// Merge ClientSettings safely even when migrating legacy schemas with MixedPort == 0.
	defSt := DefaultClientSettings()
	merged := d.Settings
	if merged.MixedPort <= 0 {
		merged.MixedPort = defSt.MixedPort
	}
	if merged.Mode == "" {
		merged.Mode = defSt.Mode
	}
	if merged.ProtocolMode == "" {
		merged.ProtocolMode = defSt.ProtocolMode
	}
	if merged.DNSMode == "" {
		merged.DNSMode = defSt.DNSMode
	}
	if merged.CustomDNS == "" {
		merged.CustomDNS = defSt.CustomDNS
	}
	if merged.Seed == 0 {
		merged.Seed = defSt.Seed
	}
	// Mandatory HWID policy: always true even when migrating older storage files.
	merged.SendHWID = true
	if merged.HideServerIPs == nil {
		v := true
		merged.HideServerIPs = &v
	}
	if merged.AnimationsEnabled == nil {
		v := true
		merged.AnimationsEnabled = &v
	}
	if merged.CloseToTray == nil {
		v := true
		merged.CloseToTray = &v
	}
	if merged.ProxyGuard == nil {
		v := true
		merged.ProxyGuard = &v
	}
	if merged.BlockWebRTCSTUN == nil {
		v := true
		merged.BlockWebRTCSTUN = &v
	}
	if merged.ClientIdentityMode == "" {
		merged.ClientIdentityMode = "valtis"
	}
	migratedSettings := false
	if merged.LocationClickAction == "" {
		merged.LocationClickAction = "switch_when_connected"
	} else if merged.LocationClickAction == "always_connect" && !merged.LocationClickActionExplicit {
		// One-time upgrade migration from pre-v1.5.0.49 builds where "always_connect" was auto-persisted as default.
		// Any subsequent explicit choice in Settings -> Customization sets LocationClickActionExplicit=true and persists.
		merged.LocationClickAction = "switch_when_connected"
		migratedSettings = true
	}
	s.settings = merged

	if d.ProbeSettings != nil {
		ps := *d.ProbeSettings
		ps.Normalize()
		s.loadedProbeSettings = &ps
		if s.probeOrch != nil {
			s.probeOrch.UpdateSettings(ps)
		}
	}
	if d.TrafficCounters != nil {
		tc := *d.TrafficCounters
		if tc.Custom == nil {
			tc.Custom = []CustomTrafficCounter{}
		}
		if len(tc.Custom) > MaxCustomTrafficCounters {
			tc.Custom = tc.Custom[:MaxCustomTrafficCounters]
		}
		if tc.PerLocation == nil {
			tc.PerLocation = map[string]LocationTrafficStat{}
		}
		s.trafficStore = tc
		s.trafficStoreInit = true
	}
	if d.PacketTuning != nil {
		s.packetTuning = *d.PacketTuning
		s.applyActiveProviderLocked()
	}
	if d.PingConfig != nil && s.pingEngine != nil {
		_ = s.pingEngine.UpdateConfig(*d.PingConfig)
	}
	if d.NotificationSettings != nil {
		nc := *d.NotificationSettings
		s.notifyCfg = nc
		s.notifyCfgInit = true
	}
	if d.AutomationConfig != nil {
		ac := *d.AutomationConfig
		s.loadedAutomation = &ac
		if s.autoMgr != nil {
			_, _ = s.autoMgr.Update(ac)
		}
	}
	if d.DNSConfig != nil {
		dc := *d.DNSConfig
		s.loadedDNS = &dc
		if s.dnsMgr != nil {
			_, _ = s.dnsMgr.Update(dc)
		}
	}
	if d.AutoSwitchConfig != nil {
		sc := *d.AutoSwitchConfig
		s.loadedAutoSwitch = &sc
		if s.autoSwitch != nil {
			_, _ = s.autoSwitch.UpdateConfig(sc)
		}
	}
	if d.AutoProtocolPolicy != "" {
		s.loadedNetPolicy = d.AutoProtocolPolicy
		if s.netSel != nil {
			_, _ = s.netSel.SetPolicy(netselect.Policy(d.AutoProtocolPolicy))
		}
	}
	if d.ActiveRoutingProfile != "" {
		s.loadedRoutingProfile = d.ActiveRoutingProfile
		if s.routingEng != nil {
			if err := s.routingEng.SetProfile(routing.ProfileID(d.ActiveRoutingProfile)); err == nil {
				s.ruleSet = s.routingEng.ActiveRuleSet()
			}
		}
	}
	if len(d.CustomRuleSets) > 0 {
		s.customRuleSets = append([]routing.CustomRuleSet(nil), d.CustomRuleSets...)
	}
	if len(d.UserPresets) > 0 {
		s.userPresets = append([]UserPreset(nil), d.UserPresets...)
	}
	if d.AegisConfig != nil {
		ac := *d.AegisConfig
		s.loadedAegis = &ac
		if s.aegisInit {
			if ac.NormalizeAndValidate() == nil {
				s.aegisCfg = ac
				s.aegisGearbox, _ = aegis.NewGearbox(ac)
			}
		}
	}
	// Run legacy migrations OR immediate encryption migration for legacy plaintext storage files!
	migrated := s.migrateLegacyProfilesLocked()
	if migrated || migratedSettings || !wasProtected {
		_ = s.saveToDiskLockedErr()
	}
	return nil
}

// GetStorageWarning returns any active storage read-only / decryption error so the UI can warn the user honestly.
func (s *CoreService) GetStorageWarning() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.storageReadOnlyErr
}

func (s *CoreService) saveToDiskLocked() {
	_ = s.saveToDiskLockedErr()
}

func (s *CoreService) saveToDiskLockedErr() error {
	if s.storagePath == "" {
		return nil
	}
	if s.storageReadOnlyErr != "" {
		return fmt.Errorf("storage read-only: %s", s.storageReadOnlyErr)
	}
	ptCopy := s.packetTuning
	var pcPtr *ping.Config
	if s.pingEngine != nil {
		pc := s.pingEngine.Config()
		pcPtr = &pc
	}
	s.ensureNotificationStateLocked()
	ncCopy := s.notifyCfg

	var autoPtr *automation.Config
	if s.autoMgr != nil {
		ac := s.autoMgr.Config()
		autoPtr = &ac
	} else if s.loadedAutomation != nil {
		ac := *s.loadedAutomation
		autoPtr = &ac
	}

	var dnsPtr *dnsconfig.Config
	if s.dnsMgr != nil {
		dc := s.dnsMgr.Config()
		dnsPtr = &dc
	} else if s.loadedDNS != nil {
		dc := *s.loadedDNS
		dnsPtr = &dc
	}

	var asPtr *autoswitch.Config
	var manualPtr *bool
	if s.autoSwitch != nil {
		sc := s.autoSwitch.Config()
		asPtr = &sc
		ms := s.autoSwitch.IsManualSelection()
		manualPtr = &ms
	} else {
		if s.loadedAutoSwitch != nil {
			sc := *s.loadedAutoSwitch
			asPtr = &sc
		}
		if s.loadedManualSelected != nil {
			ms := *s.loadedManualSelected
			manualPtr = &ms
		}
	}

	var crashPtr *bool
	if s.crashRep != nil {
		co := s.crashRep.IsOptIn()
		crashPtr = &co
	} else if s.loadedCrashOptIn != nil {
		co := *s.loadedCrashOptIn
		crashPtr = &co
	}

	var splitPtr *SplitTunnelState
	if s.splitState.Mode != "" {
		sp := s.splitState
		sp.Processes = append([]string(nil), sp.Processes...)
		splitPtr = &sp
	}

	netPol := s.loadedNetPolicy
	if s.netSel != nil {
		netPol = string(s.netSel.Policy())
	}

	routeProf := s.loadedRoutingProfile
	if s.routingEng != nil {
		routeProf = string(s.routingEng.ActiveProfileID())
	}

	var aegisPtr *aegis.Config
	if s.aegisInit {
		ac := s.aegisCfg
		aegisPtr = &ac
	} else if s.loadedAegis != nil {
		ac := *s.loadedAegis
		aegisPtr = &ac
	}

	s.ensureTrafficStoreLocked()
	tcCopy := s.trafficStore
	tcCopy.Custom = append([]CustomTrafficCounter(nil), s.trafficStore.Custom...)
	if len(s.trafficStore.PerLocation) > 0 {
		tcCopy.PerLocation = make(map[string]LocationTrafficStat, len(s.trafficStore.PerLocation))
		for k, v := range s.trafficStore.PerLocation {
			tcCopy.PerLocation[k] = v
		}
	} else {
		tcCopy.PerLocation = nil
	}

	var probePtr *probe.Settings
	if s.probeOrch != nil {
		ps := s.probeOrch.Settings()
		probePtr = &ps
	} else if s.loadedProbeSettings != nil {
		ps := *s.loadedProbeSettings
		probePtr = &ps
	}

	d := persistedData{
		Subscriptions:        s.subscriptions,
		Profiles:             s.profiles,
		ActiveProfileID:      s.activeProfileID,
		ManualSelected:       manualPtr,
		CrashReportOptIn:     crashPtr,
		Settings:             s.settings,
		SplitTunnel:          splitPtr,
		PacketTuning:         &ptCopy,
		PingConfig:           pcPtr,
		NotificationSettings: &ncCopy,
		AutomationConfig:     autoPtr,
		DNSConfig:            dnsPtr,
		AutoSwitchConfig:     asPtr,
		AutoProtocolPolicy:   netPol,
		ActiveRoutingProfile: routeProf,
		CustomRuleSets:       append([]routing.CustomRuleSet(nil), s.customRuleSets...),
		UserPresets:          append([]UserPreset(nil), s.userPresets...),
		AegisConfig:          aegisPtr,
		TrafficCounters:      &tcCopy,
		ProbeSettings:        probePtr,
	}
	// Compact JSON avoids 2-3x marshal overhead under s.mu during large subscription/traffic saves
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	// Encrypt VPN credentials, UUIDs, PSKs, and subscription tokens at rest (Windows DPAPI / Unix AES-GCM).
	// FAIL-CLOSED: never silently write unencrypted secrets if encryption fails or returns empty bytes.
	enc, eerr := protectStorageBytes(b)
	if eerr != nil || len(enc) == 0 {
		if s.engine != nil {
			s.engine.AppendLog("ERR", fmt.Sprintf("[STORAGE] encryption protect failed (fail-closed, plaintext write refused): err=%v len=%d", eerr, len(enc)))
		}
		if eerr != nil {
			return eerr
		}
		return fmt.Errorf("storage: encryption returned empty payload")
	}
	if err := WriteFileAtomic(s.storagePath, enc, 0o600); err != nil {
		if s.engine != nil {
			s.engine.AppendLog("ERR", "[STORAGE] atomic save failed: "+err.Error())
		}
		return err
	}
	return nil
}
