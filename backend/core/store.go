package core

import (
	"encoding/json"
	"os"
	"path/filepath"

	"valtis-next/backend/automation"
	"valtis-next/backend/autoswitch"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/netselect"
	"valtis-next/backend/packet"
	"valtis-next/backend/ping"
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
	ActiveRoutingProfile string                `json:"activeRoutingProfile,omitempty"`
	AegisConfig          *aegis.Config         `json:"aegisConfig,omitempty"`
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
		return err
	}
	b, err := unprotectStorageBytes(raw)
	if err != nil {
		return err
	}
	var d persistedData
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	s.mu.Lock()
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
	return nil
}

func (s *CoreService) saveToDiskLocked() {
	if s.storagePath == "" {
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
		AegisConfig:          aegisPtr,
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return
	}
	// Encrypt VPN credentials, UUIDs, PSKs, and subscription tokens at rest via Windows DPAPI
	toWrite := b
	if enc, eerr := protectStorageBytes(b); eerr == nil && len(enc) > 0 {
		toWrite = enc
	}
	_ = os.MkdirAll(filepath.Dir(s.storagePath), 0o700)
	tmp := s.storagePath + ".tmp"
	if err := os.WriteFile(tmp, toWrite, 0o600); err == nil {
		_ = os.Rename(tmp, s.storagePath)
	}
}
