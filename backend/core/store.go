package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
	Subscriptions        []Subscription        `json:"subscriptions"`
	Profiles             []Profile             `json:"profiles"`
	ActiveProfileID      string                `json:"activeProfileId"`
	Settings             ClientSettings        `json:"settings"`
	PacketTuning         *packet.TuningConfig  `json:"packetTuning,omitempty"`
	PingConfig           *ping.Config          `json:"pingConfig,omitempty"`
	NotificationSettings *NotificationSettings `json:"notificationSettings,omitempty"`
	AutomationConfig     *automation.Config    `json:"automationConfig,omitempty"`
	DNSConfig            *dnsconfig.Config     `json:"dnsConfig,omitempty"`
	AutoSwitchConfig     *autoswitch.Config    `json:"autoSwitchConfig,omitempty"`
	AutoProtocolPolicy   string                `json:"autoProtocolPolicy,omitempty"`
	ActiveRoutingProfile string                  `json:"activeRoutingProfile,omitempty"`
	CustomRuleSets       []routing.CustomRuleSet `json:"customRuleSets,omitempty"`
	UserPresets          []UserPreset            `json:"userPresets,omitempty"`
	AegisConfig          *aegis.Config           `json:"aegisConfig,omitempty"`
	TrafficCounters      *TrafficCountersStore `json:"trafficCounters,omitempty"`
	ProbeSettings        *probe.Settings       `json:"probeSettings,omitempty"`
}

// AttachStorage binds a JSON persistence file path so subscriptions, profiles, custom icons,
// packet tuning, ping config, provider cache, and settings survive restarts.
func (s *CoreService) AttachStorage(filePath string) error {
	if filePath == "" {
		return nil
	}
	s.mu.Lock()
	s.storagePath = filePath
	s.mu.Unlock()
	s.initPlatformFeatures(filepath.Dir(filePath))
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
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	preserveUnreadable := func(reason string, cause error) error {
		bakPath := fmt.Sprintf("%s.unreadable-%d.bak", path, time.Now().UTC().Unix())
		_ = WriteFileAtomic(bakPath, raw, 0o600)
		msg := fmt.Sprintf("не удалось расшифровать/прочитать %s (%s: %v); резервная копия сохранена в %s (перезапись заблокирована)",
			filepath.Base(path), reason, cause, filepath.Base(bakPath))
		s.mu.Lock()
		s.storageReadOnlyErr = msg
		s.mu.Unlock()
		if s.engine != nil {
			s.engine.AppendLog("ERR", "[STORAGE] "+msg)
		}
		return fmt.Errorf("storage: %s", msg)
	}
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
		// Upgrade any previously persisted VLESS profiles that lacked transport parsing
		for i := range d.Profiles {
			if d.Profiles[i].Protocol == "vless" && d.Profiles[i].RawURI != "" {
				if d.Profiles[i].Outbound == nil || d.Profiles[i].Outbound["transport"] == nil {
					if reparsed, err := ParseURI(d.Profiles[i].RawURI); err == nil {
						d.Profiles[i].Outbound = reparsed.Outbound
					}
				}
			}
		}
		s.profiles = d.Profiles
	}
	if d.ActiveProfileID != "" {
		s.activeProfileID = d.ActiveProfileID
	}
	if d.Settings.MixedPort > 0 {
		s.settings = d.Settings
		// Mandatory HWID policy: always true even when migrating older storage files.
		s.settings.SendHWID = true
		if s.settings.HideServerIPs == nil {
			v := true
			s.settings.HideServerIPs = &v
		}
		if s.settings.AnimationsEnabled == nil {
			v := true
			s.settings.AnimationsEnabled = &v
		}
		if s.settings.ClientIdentityMode == "" {
			s.settings.ClientIdentityMode = "valtis"
		}
	}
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
		nc.ToastInApp = true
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
	// Run legacy profile migrations ONLY AFTER all persisted sections (including AegisConfig) are loaded!
	if s.migrateLegacyProfilesLocked() {
		s.saveToDiskLocked()
	}
	return nil
}

func (s *CoreService) saveToDiskLocked() {
	if s.storagePath == "" || s.storageReadOnlyErr != "" {
		return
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
	if s.autoSwitch != nil {
		sc := s.autoSwitch.Config()
		asPtr = &sc
	} else if s.loadedAutoSwitch != nil {
		sc := *s.loadedAutoSwitch
		asPtr = &sc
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
		Settings:             s.settings,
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
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return
	}
	// Encrypt VPN credentials, UUIDs, PSKs, and subscription tokens at rest via Windows DPAPI.
	// FAIL-CLOSED: never silently write unencrypted secrets if Windows DPAPI encryption fails or returns empty bytes.
	enc, eerr := protectStorageBytes(b)
	if eerr != nil || (runtime.GOOS == "windows" && len(enc) == 0) {
		if s.engine != nil {
			s.engine.AppendLog("ERR", fmt.Sprintf("[STORAGE] DPAPI protect failed (fail-closed, plaintext write refused): err=%v len=%d", eerr, len(enc)))
		}
		return
	}
	toWrite := enc
	if len(toWrite) == 0 {
		toWrite = b
	}
	if err := WriteFileAtomic(s.storagePath, toWrite, 0o600); err != nil && s.engine != nil {
		s.engine.AppendLog("ERR", "[STORAGE] atomic save failed: "+err.Error())
	}
}
