package core

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/adapt"
	"valtis-next/backend/automation"
	"valtis-next/backend/autoswitch"
	"valtis-next/backend/custom"
	"valtis-next/backend/diagnostics"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/hwid"
	"valtis-next/backend/leaks"
	"valtis-next/backend/netselect"
	"valtis-next/backend/packet"
	"valtis-next/backend/ping"
	"valtis-next/backend/pool"
	"valtis-next/backend/probe"
	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/protocols/registry"
	"valtis-next/backend/provider"
	"valtis-next/backend/routing"
	"valtis-next/backend/speedtest"
	"valtis-next/backend/state"
	"valtis-next/backend/subscription"
	"valtis-next/backend/telemetry"
	"valtis-next/backend/tunnel"
	"valtis-next/backend/update"
)

// Metrics holds runtime telemetry surfaced to React via Wails v3 bindings.
type Metrics struct {
	State         state.ConnectionState `json:"state"`
	ActiveProfile string                `json:"activeProfile"`
	Protocol      string                `json:"protocol"`
	LatencyMs     int                   `json:"latencyMs"`
	DownBps       int64                 `json:"downBps"`
	UpBps         int64                 `json:"upBps"`
	TotalDown     int64                 `json:"totalDown"`
	TotalUp       int64                 `json:"totalUp"`
	DirectDown    int64                 `json:"directDown,omitempty"`
	DirectUp      int64                 `json:"directUp,omitempty"`
	ActiveConns   int                   `json:"activeConns"`
	UptimeSec     int64                 `json:"uptimeSec"`
	LastError     string                `json:"lastError"`
}

// ClientSettings holds user-configurable desktop settings stored strictly in Go backend.
type ClientSettings struct {
	ProtocolMode   string   `json:"protocolMode"`   // "native" | "compat"
	PreferredProto string   `json:"preferredProto"` // "valtis-aegis" | "vless" | "anytls" | "ss" | "hysteria2"
	Mode           string   `json:"mode"`           // "tun" | "proxy"
	DNSMode        string   `json:"dnsMode"`        // "doh" | "default" | "custom"
	CustomDNS      string   `json:"customDns"`
	KillSwitch     bool     `json:"killSwitch"`
	BatteryMode    bool     `json:"batteryMode"`
	SendHWID            bool                           `json:"sendHwid"` // Mandatory in VALTIS (always true; cannot be disabled)
	HideServerIPs       *bool                          `json:"hideServerIps,omitempty"`
	AnimationsEnabled   *bool                          `json:"animationsEnabled,omitempty"`
	ClientIdentityMode  string                         `json:"clientIdentityMode,omitempty"` // "valtis" | "happ" | "hiddify" | "v2rayn" | "clash" | "singbox" | "custom"
	CustomClientName    string                         `json:"customClientName,omitempty"`
	WindowWidth         int                            `json:"windowWidth,omitempty"`
	WindowHeight        int                            `json:"windowHeight,omitempty"`
	CloseToTray         *bool                          `json:"closeToTray,omitempty"`
	ProxyGuard          *bool                          `json:"proxyGuard,omitempty"`
	BlockWebRTCSTUN     *bool                          `json:"blockWebRtcStun,omitempty"`
	PrivacyMode         string                         `json:"privacyMode,omitempty"` // "standard" | "maximum"
	Seed                int64                          `json:"seed"`
	SplitProcesses      []string                       `json:"splitProcesses"`
	MixedPort           int                            `json:"mixedPort"`
	ManualPinned        bool                           `json:"manualPinned,omitempty"`
	ManualCollapsed     bool                           `json:"manualCollapsed,omitempty"`
	DefaultChainEntryID string                         `json:"defaultChainEntryId,omitempty"`
	ServiceToggles      *routing.ServiceRoutingToggles `json:"serviceToggles,omitempty"`
	Appearance          *AppearanceSettings            `json:"appearance,omitempty"`
}

// DefaultClientSettings returns safe VALTIS defaults.
func DefaultClientSettings() ClientSettings {
	defaultTrue1 := true
	defaultTrue2 := true
	defaultTrue3 := true
	defaultHideIP := true
	defaultAnim := true
	return ClientSettings{
		ProtocolMode:       "native",
		PreferredProto:     "valtis-aegis",
		Mode:               "proxy",
		DNSMode:            "doh",
		CustomDNS:          "https://1.1.1.1/dns-query",
		KillSwitch:         false,
		BatteryMode:        false,
		SendHWID:           true, // Mandatory device HWID binding (cannot be disabled in VALTIS)
		HideServerIPs:      &defaultHideIP,
		AnimationsEnabled:  &defaultAnim,
		ClientIdentityMode: "valtis",
		CloseToTray:        &defaultTrue1,
		ProxyGuard:         &defaultTrue2,
		BlockWebRTCSTUN:    &defaultTrue3,
		PrivacyMode:        "standard",
		Seed:               42,
		SplitProcesses:     []string{}, // Never leak P2P/BitTorrent or apps outside VPN by default!
		MixedPort:          2080,
	}
}

// IsCloseToTrayEnabled reports whether closing the main window hides to system tray (default true).
func (s *CoreService) IsCloseToTrayEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.settings.CloseToTray == nil {
		return true
	}
	return *s.settings.CloseToTray
}

// SetCloseToTray persists the Close-to-Tray preference cleanly.
func (s *CoreService) SetCloseToTray(enabled bool) ClientSettings {
	s.mu.Lock()
	v := enabled
	s.settings.CloseToTray = &v
	s.saveToDiskLocked()
	cp := s.settings
	s.mu.Unlock()
	return cp
}

// SetProxyGuardEnabled enables or disables System Proxy Guard auto-repair in Mixed/SystemProxy modes.
func (s *CoreService) SetProxyGuardEnabled(enabled bool) ClientSettings {
	s.mu.Lock()
	v := enabled
	s.settings.ProxyGuard = &v
	s.ensureTunnelEngineLocked()
	s.tunnelEng.SetProxyGuardEnabled(enabled)
	s.saveToDiskLocked()
	cp := s.settings
	s.mu.Unlock()
	return cp
}

// KillSwitchServiceStatus reports whether the LocalSystem ValtisNext SCM service is running
// and ready to manage WFP kill-switch filters for the unprivileged GUI.
type KillSwitchServiceStatus struct {
	Running     bool   `json:"running"`
	Active      bool   `json:"active"`
	FilterCount int    `json:"filterCount"`
	ServiceName string `json:"serviceName"`
	Message     string `json:"message"`
}

// KillSwitchStatusProvider is implemented by platform service clients to report SCM status.
type KillSwitchStatusProvider interface {
	QueryKillSwitchServiceStatus() KillSwitchServiceStatus
}

// CoreService is bound into Wails v3 so React dispatches commands and reads snapshots from Go.
type CoreService struct {
	mu                 sync.RWMutex
	connectMu          sync.Mutex
	engine             *SingBoxEngine
	storageReadOnlyErr string
	subscriptions      []Subscription
	profiles           []Profile
	activeProfileID    string
	runningProfileID   string
	runningTunnelMode  string
	settings           ClientSettings
	ruleSet            routing.RuleSet
	routingEng         *routing.Engine
	customRuleSets     []routing.CustomRuleSet
	userPresets        []UserPreset
	storagePath        string
	killSwitchProvider KillSwitchStatusProvider
	pingEngine         *ping.Engine
	packetTuning       packet.TuningConfig
	packetConstraints  packet.Constraints
	providerMgr        *provider.Manager
	protoRegistry      *registry.Registry
	leakGuard          *leaks.Guard
	updater            *update.Updater
	crashRep           *telemetry.Reporter
	serverPool         *pool.Pool
	subRefresh         *subscription.Refresher
	splitState         SplitTunnelState
	procLister         func() []RunningProcess
	autoSwitch         *autoswitch.Controller
	autoMgr            *automation.Manager
	dnsMgr             *dnsconfig.Manager
	diagStats          *diagnostics.StatsTracker
	speedRunner        *speedtest.Runner
	speedCancel        context.CancelFunc
	netSel             *netselect.Selector
	whitelistDet       *adapt.WhitelistDetector
	workingCache       *adapt.WorkingCache
	customStore        *custom.Store
	customModes        *custom.ModeController
	tunnelEng          *tunnel.Engine
	tunnelConfigured   bool
	probeOrch          *probe.Orchestrator
	probeMon           *probe.HealthMonitor
	quickPinger        *probe.QuickPinger
	urlTestCache       *probe.QuickTTLCache
	fullProber         *probe.FullProber
	eventEmit          func(name string, data any)
	quickCancel        context.CancelFunc
	quickBatchSeq      uint64
	fullCancels        map[string]context.CancelFunc
	probeProg          ProbeProgress
	probeEvents        []probe.HealthTransitionEvent
	notifyCfg          NotificationSettings
	notifyCfgInit      bool
	notifyLastSent     map[string]time.Time
	notifyNow          func() time.Time
	nativeNotifier      func(id, title, body string) error
	trayRefresh         func()
	appQuit             func()
	isElevatedFn        func() bool
	installTUNServiceFn func() error
	windowResizeFn      func(width, height int)
	windowTitleFn       func(title string)
	loadedAutomation     *automation.Config
	loadedDNS            *dnsconfig.Config
	loadedAutoSwitch     *autoswitch.Config
	loadedNetPolicy      string
	loadedRoutingProfile string
	aegisCfg             aegis.Config
	aegisGearbox         *aegis.Gearbox
	aegisInit              bool
	loadedAegis            *aegis.Config
	loadedProbeSettings    *probe.Settings
	aegisAP                *aegisAutopilotState
	trafficSampleMu        sync.Mutex
	trafficSessionGen      uint64
	lastTrackedSessionGen  uint64
	trafficStore           TrafficCountersStore
	trafficStoreInit       bool
	lastTrackedSessionUp   int64
	lastTrackedSessionDown int64
	lastTrafficPersist     time.Time
	downHistoryBps         []int64
	upHistoryBps           []int64
	bgSub                  *bgSubRefreshState
}

// NewCoreService initializes the backend CoreService with clean defaults.
func NewCoreService(engine *SingBoxEngine) *CoreService {
	if engine == nil {
		engine = NewSingBoxEngine(state.NewStateService())
	}
	svc := &CoreService{
		engine:            engine,
		subscriptions:     []Subscription{},
		profiles:          []Profile{},
		settings:          DefaultClientSettings(),
		ruleSet:           routing.DefaultRuleSet(),
		packetTuning:      packet.DefaultTuningConfig(),
		packetConstraints: packet.DefaultConstraints(),
		pingEngine:        ping.NewEngine(ping.DefaultConfig()),
		protoRegistry:     ActiveCustomRegistry(),
	}
	svc.initPlatformFeatures("")
	return svc
}

// AttachEventEmitter connects a Wails v3 EventManager emitter without exposing a func parameter in bindings.
func AttachEventEmitter(s *CoreService, fn func(name string, data any)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.eventEmit = fn
	s.mu.Unlock()
}

// Engine exposes the underlying engine for platform hook attachment.
func (s *CoreService) Engine() *SingBoxEngine {
	return s.engine
}

// SetKillSwitchStatusProvider attaches the platform SCM service status probe for Advanced UI diagnostics.
func (s *CoreService) SetKillSwitchStatusProvider(p KillSwitchStatusProvider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.killSwitchProvider = p
}

// GetKillSwitchServiceStatus reports live ValtisNext Windows Service reachability without requiring GUI elevation.
func (s *CoreService) GetKillSwitchServiceStatus() KillSwitchServiceStatus {
	s.mu.RLock()
	p := s.killSwitchProvider
	s.mu.RUnlock()
	if p != nil {
		return p.QueryKillSwitchServiceStatus()
	}
	return KillSwitchServiceStatus{
		Running:     false,
		Active:      false,
		ServiceName: "ValtisNext",
		Message:     "Служба ValtisNext не подключена.",
	}
}

// GetDeviceInfo exposes the machine HWID and OS headers sent with subscription requests.
func (s *CoreService) GetDeviceInfo() hwid.DeviceInfo {
	return hwid.Get()
}

// OpenExternalURL opens a validated http(s):// or tg:// quick link in the user's default OS handler.
func (s *CoreService) OpenExternalURL(rawURL string) error {
	clean := sanitizeMetaURL(rawURL)
	if clean == "" {
		return errors.New("core: unsupported or unsafe external URL (allowed: https, http, tg)")
	}
	return openExternalOS(clean)
}

// GetSubscriptions returns stored remote subscriptions sorted with pinned items first, then OrderIndex ascending.
func (s *CoreService) GetSubscriptions() []Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sortedSubscriptionsLocked()
}

// ToggleSubscriptionPin pins/unpins a subscription (or "__manual__" for direct keys) and persists to disk.
func (s *CoreService) ToggleSubscriptionPin(subID string) []Subscription {
	s.mu.Lock()
	if subID == "__manual__" {
		s.settings.ManualPinned = !s.settings.ManualPinned
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetSubscriptions()
	}
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].Pinned = !s.subscriptions[i].Pinned
			s.subscriptions[i].PinUserTouched = true
			s.saveToDiskLocked()
			break
		}
	}
	s.mu.Unlock()
	return s.GetSubscriptions()
}

// ToggleSubscriptionCollapse collapses/expands a subscription (or "__manual__" for direct keys) and persists to disk.
func (s *CoreService) ToggleSubscriptionCollapse(subID string) []Subscription {
	s.mu.Lock()
	if subID == "__manual__" {
		s.settings.ManualCollapsed = !s.settings.ManualCollapsed
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetSubscriptions()
	}
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].Collapsed = !s.subscriptions[i].Collapsed
			s.saveToDiskLocked()
			break
		}
	}
	s.mu.Unlock()
	return s.GetSubscriptions()
}

// SetAllSubscriptionsCollapsed collapses or expands all subscriptions and the direct keys section at once.
func (s *CoreService) SetAllSubscriptionsCollapsed(collapsed bool) []Subscription {
	s.mu.Lock()
	for i := range s.subscriptions {
		s.subscriptions[i].Collapsed = collapsed
	}
	s.settings.ManualCollapsed = collapsed
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetSubscriptions()
}

// RefreshSingleSubscription re-fetches one saved remote subscription by ID without affecting others.
func (s *CoreService) RefreshSingleSubscription(subID string) ([]Profile, error) {
	s.mu.RLock()
	var targetURL string
	for _, sub := range s.subscriptions {
		if sub.ID == subID {
			targetURL = sub.URL
			break
		}
	}
	s.mu.RUnlock()
	if targetURL == "" {
		return s.GetProfiles(), fmt.Errorf("subscription: %q not found", subID)
	}
	return s.ImportProfiles(targetURL)
}

// DeleteSubscription removes one subscription and archives its profiles into the 7-day deleted cache.
func (s *CoreService) DeleteSubscription(subID string) ([]Profile, error) {
	s.mu.Lock()
	idx := -1
	for i, sub := range s.subscriptions {
		if sub.ID == subID {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return s.GetProfiles(), fmt.Errorf("subscription: %q not found", subID)
	}
	removedSub := s.subscriptions[idx]
	s.subscriptions = append(s.subscriptions[:idx], s.subscriptions[idx+1:]...)

	kept := make([]Profile, 0, len(s.profiles))
	var archived []custom.DeletedLocation
	for _, p := range s.profiles {
		if p.SubID == subID {
			archived = append(archived, custom.DeletedLocation{
				ID: p.ID, Name: p.Name, Protocol: p.Protocol,
				Address: p.Address, Port: p.Port, RawURI: p.RawURI, Country: p.Country,
			})
			continue
		}
		kept = append(kept, p)
	}
	s.ensureCustomStoreLocked()
	if len(archived) > 0 {
		_ = s.customStore.ArchiveDeleted(archived)
	}
	s.profiles = kept
	removedRuleFiles := s.removeCustomRuleSetsForSubLocked(subID)

	activeExists := false
	for _, p := range s.profiles {
		if p.ID == s.activeProfileID {
			activeExists = true
			break
		}
	}
	if !activeExists {
		s.activeProfileID = pickFirstNonLTEProfileID(s.profiles)
	}
	s.saveToDiskLocked()
	s.mu.Unlock()
	for _, fp := range removedRuleFiles {
		_ = os.Remove(fp)
	}

	s.engine.AppendLog("INFO", fmt.Sprintf("Подписка %q удалена (локаций в архиве: %d)", removedSub.Name, len(archived)))
	return s.GetProfiles(), nil
}

// StartProfile parses a URI (or matches an existing profile ID) and starts the embedded sing-box core.
func (s *CoreService) StartProfile(uriOrID string) (Metrics, error) {
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	return s.startProfileLocked(uriOrID, false)
}

// reloadActiveProfile cleanly restarts the currently active profile through the full TunnelEngine
// lifecycle (preserving TUN / ValtisNext service, Xray sidecar, SRS rules, Multi-Hop, WFP Kill Switch, and Proxy Guard)
// without emitting spurious disconnect/connect notifications.
func (s *CoreService) reloadActiveProfile() error {
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	if s.engine == nil || s.engine.Status().State != state.StateConnected {
		return nil
	}
	s.mu.RLock()
	targetID := strings.TrimSpace(s.runningProfileID)
	if targetID == "" {
		targetID = strings.TrimSpace(s.activeProfileID)
	}
	s.mu.RUnlock()
	if targetID == "" {
		return nil
	}
	_, err := s.startProfileLocked(targetID, true)
	return err
}

func (s *CoreService) startProfileLocked(uriOrID string, silent bool) (Metrics, error) {
	trimmed := strings.TrimSpace(uriOrID)
	if trimmed == "" {
		return s.GetMetrics(), errors.New("core: empty profile uri or id")
	}

	var chosen *Profile
	s.mu.RLock()
	for i := range s.profiles {
		if s.profiles[i].ID == trimmed {
			cp := s.profiles[i]
			chosen = &cp
			break
		}
	}
	cfgSettings := s.settings
	rs := s.ruleSet
	s.mu.RUnlock()

	if chosen == nil {
		var wantedID string
		if one, perr := ParseURI(trimmed); perr == nil {
			wantedID = one.ID
		}
		parsed, err := s.ImportProfiles(trimmed)
		if err != nil {
			return s.GetMetrics(), err
		}
		if len(parsed) == 0 {
			return s.GetMetrics(), errors.New("core: no valid profiles parsed from input")
		}
		var picked Profile
		foundPicked := false
		if wantedID != "" {
			for _, p := range parsed {
				if p.ID == wantedID {
					picked = p
					foundPicked = true
					break
				}
			}
		}
		// Never auto-select an LTE/mobile-quota profile when starting from a subscription URL!
		if !foundPicked {
			if nonLTE := pickFirstNonLTEProfileID(parsed); nonLTE != "" {
				for _, p := range parsed {
					if p.ID == nonLTE {
						picked = p
						foundPicked = true
						break
					}
				}
			}
		}
		if !foundPicked {
			if len(parsed) == 1 && wantedID != "" {
				picked = parsed[0]
			} else {
				return s.GetMetrics(), errors.New("core: в подписке остались только LTE-локации; выберите LTE-локацию вручную")
			}
		}
		chosen = &picked
	}

	if !s.IsProtocolAllowedByProvider(chosen.Protocol) {
		return s.GetMetrics(), fmt.Errorf("core: протокол %q запрещен политикой провайдера", chosen.Protocol)
	}

	s.mu.Lock()
	s.ensureSplitTunnelLocked()
	s.ensureTunnelEngineLocked()
	splitCopy := s.splitState
	tEng := s.tunnelEng
	tConfigured := s.tunnelConfigured
	s.mu.Unlock()

	var preparedInbounds []map[string]any
	var preparedTunnel tunnel.TunnelConfig
	useTunnelEngine := tConfigured && tEng != nil
	effectiveMode := cfgSettings.Mode
	effectiveKillSwitch := cfgSettings.KillSwitch

	// If already connected (server switch / hot-reload / wake reconnect), keep WFP Kill Switch ARMED,
	// stop the previous core while activeProfileID STILL points to the outgoing location, and flush its final bytes
	// right before stopping so zero outgoing bytes leak into the replacement location!
	wasConnected := s.engine != nil && s.engine.Status().State == state.StateConnected
	startedOK := false
	if wasConnected {
		s.engine.BeginReload()
		defer func() {
			s.engine.EndReload()
			if !startedOK {
				// HIGH #1 fix: when Kill Switch is enabled, KEEP WFP blocking armed fail-closed on failed server switch
				// (user can retry another server or click Disconnect to disarm); when KS is off, cleanly tear down to Idle.
				if !effectiveKillSwitch {
					_ = s.engine.Stop()
				} else {
					s.engine.AppendLog("WARN", "[KILLSWITCH] Fail-closed: WFP block stays armed after failed server switch until reconnect or explicit Disconnect")
				}
			}
		}()
		if useTunnelEngine {
			_ = tEng.Stop()
		}
		_ = s.sampleAndAccumulateTraffic(true)
		_ = s.engine.Stop()
		s.resetSessionTrafficBaseline()
	}

	s.mu.Lock()
	if !silent {
		s.activeProfileID = chosen.ID
	}
	tuningCopy := s.effectivePacketTuningForProfileLocked(*chosen)
	subTunnelOverride, subTunnelLocked := s.effectiveTunnelModeForProfileLocked(*chosen)
	s.saveToDiskLocked()
	s.mu.Unlock()

	if useTunnelEngine {
		eff, inb, terr := tEng.PrepareWithModeOverride(chosen.ID, subTunnelOverride, subTunnelLocked, cfgSettings.KillSwitch)
		// Auto-resolve ALL busy local proxy ports cleanly WITHOUT recursively re-entering StartProfile!
		for attempt := 0; attempt < 3 && terr != nil; attempt++ {
			var ce *tunnel.ConflictError
			if !errors.As(terr, &ce) || ce.Kind != "port" || ce.SuggestedPort <= 0 {
				break
			}
			if _, aerr := s.applySuggestedFreePortNoReload(); aerr != nil {
				break
			}
			eff, inb, terr = tEng.PrepareWithModeOverride(chosen.ID, subTunnelOverride, subTunnelLocked, cfgSettings.KillSwitch)
		}
		if terr != nil {
			s.engine.AppendLog("ERR", "Туннель: "+terr.Error())
			s.NotifyUser("error", "Конфликт режима туннеля", terr.Error())
			return s.GetMetrics(), terr
		}
		preparedTunnel = eff
		preparedInbounds = inb
		effectiveMode = string(eff.Mode)
		// WFP Kill Switch applies strictly to TUN/TProxy modes; never fail unprivileged System Proxy / SOCKS5 / HTTP connects!
		if eff.KillSwitchSupport() == tunnel.KillSwitchNone {
			effectiveKillSwitch = false
		}
		// Warn clearly (without blocking) if another VPN's TUN adapter (e.g. happ-xray) is active alongside VALTIS
		if !eff.UsesTUN() {
			if otherTUNs := tunnel.DetectActiveExternalTUNAdapters(); len(otherTUNs) > 0 {
				msg := fmt.Sprintf("Обнаружен активный VPN-адаптер (%s). Чтобы трафик шёл через VALTIS, отключите другой VPN.", strings.Join(otherTUNs, ", "))
				s.engine.AppendLog("WARN", msg)
				s.NotifyUser("warning", "Активен другой VPN", msg)
			}
		}
	}

	dnsCopy, dnsErr := s.effectiveDNSForProfile(*chosen)
	if dnsErr != nil {
		if useTunnelEngine {
			_ = tEng.Stop()
		}
		s.engine.AppendLog("ERR", "[DNS POLICY FAIL-CLOSED] "+dnsErr.Error())
		s.NotifyUser("error", "Политика DNS подписки", dnsErr.Error())
		return s.GetMetrics(), dnsErr
	}
	effRoutingEng, effRoutingProf, chainOb, chainName, chainErr := s.resolveProfileRoutingAndChain(*chosen)
	if chainErr != nil {
		if useTunnelEngine {
			_ = tEng.Stop()
		}
		s.engine.AppendLog("ERR", "[MULTI-HOP FAIL-CLOSED] "+chainErr.Error())
		s.NotifyUser("error", "Multi-Hop (мост)", chainErr.Error())
		return s.GetMetrics(), chainErr
	}
	togglesCopy := s.effectiveServiceToggles()
	blockWebRTC := cfgSettings.BlockWebRTCSTUN == nil || *cfgSettings.BlockWebRTCSTUN
	allowLAN := useTunnelEngine && preparedTunnel.AllowLAN
	rcfg := RuntimeConfig{
		Profile:              *chosen,
		Mode:                 effectiveMode,
		MixedPort:            cfgSettings.MixedPort,
		Inbounds:             preparedInbounds,
		RuleSet:              rs,
		RoutingEngine:        effRoutingEng,
		KillSwitch:           effectiveKillSwitch,
		ProtocolMode:         cfgSettings.ProtocolMode,
		DNSMode:              string(dnsCopy.Mode),
		CustomDNS:            dnsCopy.ResolvedEndpoint(),
		DNSConfig:            &dnsCopy,
		SplitMode:            splitCopy.Mode,
		SplitProcs:           splitCopy.Processes,
		PacketTuning:         &tuningCopy,
		ChainEntryOutbound:   chainOb,
		SRSCacheDir:          s.srsCacheDir(),
		ServiceToggles:       &togglesCopy,
		CustomRuleSets:       s.GetCustomRuleSets(),
		ActiveRoutingProfile: effRoutingProf,
		BlockWebRTCSTUN:      blockWebRTC,
		BlockIPv6:            true,
		AllowLAN:             allowLAN,
	}
	if chainName != "" {
		s.engine.AppendLog("INFO", fmt.Sprintf("[MULTI-HOP] Chaining %s -> via entry hop %s", chosen.Name, chainName))
	}
	if err := s.engine.Start(rcfg); err != nil {
		// Fail-safe ON/OFF transition guard: always roll back WinINET system proxy if core start/switch fails
		// so the OS is never stranded on a dead localhost proxy.
		if useTunnelEngine {
			_ = tEng.Stop()
			s.engine.AppendLog("INFO", "[SHIELD] Fail-safe rollback: Windows System Proxy restored after failed connect")
		}
		// Never spray direct physical-NIC probes on connect failure (prevents ISP IP & VPS fleet leaks!)
		s.NotifyUser("error", "Ошибка подключения", "Не удалось подключиться: "+err.Error())
		return s.GetMetrics(), err
	}
	if useTunnelEngine {
		if err := tEng.ApplyPostStart(preparedTunnel, effectiveKillSwitch); err != nil {
			// Fail-closed: NEVER report CONNECTED when OS System Proxy failed to apply!
			_ = tEng.Stop()
			s.engine.EndReload()
			_ = s.engine.Stop()
			s.engine.AppendLog("ERR", "[SHIELD] Fail-closed abort: failed to apply Windows System Proxy: "+err.Error())
			s.NotifyUser("error", "Ошибка системного прокси", "Не удалось применить системный прокси Windows: "+err.Error())
			return s.GetMetrics(), err
		}
	}
	startedOK = true
	s.mu.Lock()
	s.runningProfileID = chosen.ID
	s.runningTunnelMode = effectiveMode
	s.mu.Unlock()
	s.engine.AppendLog("INFO", fmt.Sprintf("[SHIELD] Active (mode=%s, handshake=%v, anti16kb=%v, fragment=%s, ks=%v)",
		effectiveMode, tuningCopy.HandshakeShield, tuningCopy.Anti16KBGuard, tuningCopy.Fragmentation, effectiveKillSwitch))
	s.mu.RLock()
	activeProxyTr := s.resolveActiveLocalProxyTransportLocked()
	s.mu.RUnlock()
	if isAegisProfile(*chosen) {
		if silent {
			s.updateAegisAutopilotEndpoint(*chosen, activeProxyTr)
		} else {
			s.startAegisAutopilot(*chosen, activeProxyTr)
		}
	} else {
		s.stopAegisAutopilot()
	}
	s.resetSessionTrafficBaseline()
	if !silent {
		connectDetail := chosen.Name
		if chosen.LatencyMs > 0 {
			connectDetail = fmt.Sprintf("%s · %dms", chosen.Name, chosen.LatencyMs)
		}
		s.NotifyUser("connect", "Подключено", "Подключено к "+connectDetail)
	}
	s.triggerTrayRefresh()
	return s.GetMetrics(), nil
}

// Stop halts the active tunnel cleanly, restores Windows System Proxy BEFORE closing listeners,
// and tears down WFP filters cleanly (ON/OFF transition guard).
func (s *CoreService) Stop() error {
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	_ = s.sampleAndAccumulateTraffic(true)
	s.stopAegisAutopilot()
	wasActive := s.engine.Status().State != state.StateIdle
	s.mu.Lock()
	tEng := s.tunnelEng
	s.runningProfileID = ""
	s.runningTunnelMode = ""
	s.mu.Unlock()
	var stopErr error
	if tEng != nil {
		if terr := tEng.Stop(); terr != nil {
			stopErr = terr
			s.engine.AppendLog("WARN", "[SHIELD] Tunnel/System Proxy cleanup warning: "+terr.Error())
		}
	}
	err := s.engine.Stop()
	if err == nil {
		err = stopErr
	}
	s.resetSessionTrafficBaseline()
	if err != nil {
		s.engine.AppendLog("WARN", "[SHIELD] Disconnect finished with warning: "+err.Error())
	} else {
		s.engine.AppendLog("INFO", "[SHIELD] Clean disconnect: proxy restored, core stopped, filters cleared")
	}
	if wasActive {
		s.NotifyUser("disconnect", "Отключено", "Туннель остановлен, системный прокси восстановлен")
	}
	s.triggerTrayRefresh()
	return err
}

// GetMetrics returns current connection telemetry and accumulates live traffic into persistent counters.
func (s *CoreService) GetMetrics() Metrics {
	return s.sampleAndAccumulateTraffic(false)
}

// GetState returns the authoritative backend state snapshot.
func (s *CoreService) GetState() (state.Status, error) {
	return s.engine.Status(), nil
}

func (s *CoreService) buildFetchOptions() FetchOptions {
	s.mu.RLock()
	idMode := s.settings.ClientIdentityMode
	customName := s.settings.CustomClientName
	s.mu.RUnlock()
	dev := hwid.Get()
	ua, strictUA := ResolveClientUserAgent(idMode, customName)
	return FetchOptions{
		SendHWID:        true, // Mandatory HWID tracking: cannot be disabled in VALTIS
		HWID:            dev.HWID,
		DeviceOS:        dev.DeviceOS,
		VerOS:           dev.VerOS,
		DeviceModel:     dev.DeviceModel,
		UserAgent:       ua,
		StrictUserAgent: strictUA,
		ProxyURL:        s.activeLocalSubscriptionProxyURL(),
	}
}

// ImportProfiles accepts subscription URLs (https://..., happ://add/..., v2raytun://...)
// OR raw VPN keys (vltis-*, vless, vmess, trojan, ss, hy2, tuic, socks, JSON, Base64),
// fetches remote subscriptions with HWID headers, preserves custom icons, and persists to disk.
func (s *CoreService) ImportProfiles(raw string) ([]Profile, error) {
	// Support Happ / VALTIS routing deep links pasted directly into "+ Ключ" or "Из буфера"
	if routing.IsCustomRoutingDeepLink(raw) {
		sets, err := s.ImportCustomRuleSet(raw, "", string(routing.ActionProxy))
		if err != nil {
			s.engine.AppendLog("ERR", "Ошибка импорта маршрутизации: "+err.Error())
			s.NotifyUser("error", "Ошибка маршрутизации", err.Error())
			return nil, err
		}
		lastName := "Маршрутизация"
		if len(sets) > 0 {
			lastName = sets[len(sets)-1].Name
		}
		s.NotifyUser("info", "Маршрутизация добавлена", fmt.Sprintf("Импортирован набор правил: %s (включен в разделе Маршрутизация)", lastName))
		return s.GetProfiles(), nil
	}

	unwrapped, err := UnwrapInput(raw)
	if err != nil {
		return nil, err
	}

	if IsSubscriptionURL(unwrapped) {
		opts := s.buildFetchOptions()
		s.engine.AppendLog("INFO", fmt.Sprintf("Загрузка подписки (HWID=%v): %s", opts.SendHWID, redactURLForLog(unwrapped)))
		sub, profs, err := FetchSubscription(unwrapped, opts)
		if err != nil {
			s.engine.AppendLog("ERR", "Ошибка подписки: "+err.Error())
			s.NotifyUser("error", "Ошибка загрузки подписки", err.Error())
			return nil, err
		}
		s.replaceSubscriptionProfiles(*sub, profs)
		// Stage subscription-supplied routing rule-sets strictly scoped to this SubID, disabled by default
		// (requires user opt-in in Routing tab; never silently bypasses VPN or deadlocks connectMu via nested reload!).
		if sub.RoutingLink != "" {
			if _, rerr := s.importCustomRuleSetInternal(sub.RoutingLink, sub.Name+" · Маршруты", string(routing.ActionProxy), sub.ID, false, true); rerr != nil && s.engine != nil {
				s.engine.AppendLog("WARN", "[ROUTING] Не удалось загрузить маршрутизацию из подписки: "+rerr.Error())
			}
		}
		s.InvalidateProbeCache()
		s.NotifyUser("subscription", "Подписка обновлена", fmt.Sprintf("%s: загружено %d локаций", sub.Name, len(profs)))
		s.engine.AppendLog("INFO", fmt.Sprintf("Подписка %q обновлена: %d локаций", sub.Name, len(profs)))
		return s.GetProfiles(), nil
	}

	parsed, skipped, err := ParseSubscriptionWithStats(unwrapped)
	if err != nil {
		s.engine.AppendLog("ERR", "Ошибка разбора ключа: "+err.Error())
		s.NotifyUser("error", "Ошибка импорта ключа", err.Error())
		return nil, err
	}
	if skipped > 0 {
		s.engine.AppendLog("WARN", fmt.Sprintf("[SUB-PARSE] Пропущено неподдерживаемых строк: %d (загружено %d)", skipped, len(parsed)))
	}
	s.upsertProfiles(parsed)
	for _, p := range parsed {
		if s.quickPinger != nil {
			s.quickPinger.InvalidateLocation(p.ID)
		}
		if s.urlTestCache != nil {
			s.urlTestCache.Delete(p.ID)
		}
		if s.fullProber != nil {
			s.fullProber.InvalidateLocation(p.ID)
		}
		if s.probeOrch != nil {
			s.probeOrch.InvalidateLocation(p.ID)
		}
	}
	s.engine.AppendLog("INFO", fmt.Sprintf("Добавлено серверов: %d", len(parsed)))
	return s.GetProfiles(), nil
}

// RefreshSubscriptions re-fetches all saved remote subscriptions with HWID headers.
func (s *CoreService) RefreshSubscriptions() ([]Profile, error) {
	subs := s.GetSubscriptions()
	if len(subs) == 0 {
		return s.GetProfiles(), nil
	}
	var lastErr error
	for _, sub := range subs {
		if _, err := s.ImportProfiles(sub.URL); err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		return s.GetProfiles(), lastErr
	}
	return s.GetProfiles(), nil
}

// canonicalSubURL normalizes ONLY scheme and host (RFC 3986), preserving case-sensitive tokens in path/query.
func canonicalSubURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u == nil || u.Host == "" {
		return s
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	return u.String()
}

func pickFirstNonLTEProfileID(list []Profile) string {
	for _, p := range list {
		if !autoswitch.IsLTELocationName(p.Name) {
			return p.ID
		}
	}
	return ""
}

func (s *CoreService) replaceSubscriptionProfiles(sub Subscription, incoming []Profile) {
	s.mu.Lock()
	defer s.mu.Unlock()

	incoming = dedupeProfiles(incoming)
	oldSubID := ""
	replaced := false
	subURLNorm := canonicalSubURL(sub.URL)
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == sub.ID || (subURLNorm != "" && canonicalSubURL(s.subscriptions[i].URL) == subURLNorm) {
			prev := s.subscriptions[i]
			oldSubID = prev.ID
			if prev.ID != "" {
				sub.ID = prev.ID
			}
			// Preserve user manual pin/order/collapse choices without silently resetting them on refresh!
			if prev.PinUserTouched || sub.OwnerPinned == nil {
				sub.Pinned = prev.Pinned
				sub.PinUserTouched = prev.PinUserTouched
			}
			if prev.OrderUserTouched || sub.OwnerOrder == nil {
				sub.OrderIndex = prev.OrderIndex
				sub.OrderUserTouched = prev.OrderUserTouched
			}
			sub.Collapsed = prev.Collapsed
			if sub.RoutingProfile == "" {
				sub.RoutingProfile = prev.RoutingProfile
			}
			// Preserve user-picked subscription icon (PNG/WebP/SVG/flag/preset) across refreshes
			if prev.IconUserTouched {
				sub.CustomIcon = prev.CustomIcon
				sub.IconUserTouched = true
			} else if sub.OwnerIcon == "" && prev.CustomIcon != "" {
				sub.CustomIcon = prev.CustomIcon
			}
			// Preserve per-subscription expiry customizations ONLY when explicitly user-touched
			if prev.ExpiryUserTouched {
				sub.ExpiryFormat = prev.ExpiryFormat
				sub.ExpiryLabel = prev.ExpiryLabel
				sub.ExpiryWarnDays = prev.ExpiryWarnDays
				sub.ExpiryUserTouched = true
			}
			// Merge owner hashtags with user-added hashtags cleanly (zero silent tag loss on refresh)
			if len(prev.Tags) > 0 || len(sub.OwnerTags) > 0 {
				merged := append([]string(nil), sub.OwnerTags...)
				merged = append(merged, prev.Tags...)
				sub.Tags = SanitizeSubTags(merged)
			}
			// TSPU 16 KB governance: when owner locks TSPU, owner settings win unconditionally;
			// when unlocked, preserve ONLY explicit user-customized TSPU overrides (never freeze stale owner defaults!).
			if sub.LockTSPU {
				sub.TSPU = nil
				sub.TSPUUserTouched = false
			} else if prev.TSPUUserTouched && prev.TSPU != nil && prev.TSPU.Enabled {
				cp := *prev.TSPU
				cp.Normalize()
				sub.TSPU = &cp
				sub.TSPUUserTouched = true
			} else {
				sub.TSPU = nil
				sub.TSPUUserTouched = false
			}
			// Per-subscription isolated settings (Ping, Routing, DNS, Tunnel, HideIP, AutoRefresh):
			// preserve ALL user-touched overrides unless the owner explicitly locked that section.
			mergeSubscriptionPolicyOnRefresh(prev, &sub)
			if sub.Description == "" {
				sub.Description = prev.Description
			}
			// Preserve read/hidden state of owner update cards across subscription refreshes!
			// When the owner publishes a NEW update (UpdatesHash != UpdatesReadHash), the unread bell glows automatically.
			sub.UpdatesReadHash = prev.UpdatesReadHash
			sub.UpdatesHidden = prev.UpdatesHidden
			if len(sub.QuickLinks) == 0 && len(prev.QuickLinks) > 0 {
				sub.QuickLinks = prev.QuickLinks
				sub.WebPageURL = prev.WebPageURL
				sub.SupportURL = prev.SupportURL
				sub.AnnounceURL = prev.AnnounceURL
			}
			sub.ProfileCount = len(incoming)
			s.subscriptions[i] = sub
			replaced = true
			break
		}
	}
	if !replaced {
		if sub.OrderIndex == 0 {
			sub.OrderIndex = len(s.subscriptions) + 1
		}
		sub.ProfileCount = len(incoming)
		s.subscriptions = append(s.subscriptions, sub)
	}
	for i := range incoming {
		incoming[i].SubID = sub.ID
	}

	iconByID := make(map[string]string, len(s.profiles))
	styleByID := make(map[string]*CardStyle, len(s.profiles))
	chainByID := make(map[string]string, len(s.profiles))
	iconByName := make(map[string]string)
	styleByName := make(map[string]*CardStyle)
	chainByName := make(map[string]string)
	for _, p := range s.profiles {
		sameSub := p.SubID == sub.ID || (oldSubID != "" && p.SubID == oldSubID)
		nk := strings.ToLower(strings.TrimSpace(p.Name))
		if p.CustomIcon != "" {
			iconByID[p.ID] = p.CustomIcon
			if sameSub && nk != "" {
				iconByName[nk] = p.CustomIcon
			}
		}
		if p.Style != nil {
			cp := *p.Style
			styleByID[p.ID] = &cp
			if sameSub && nk != "" {
				cp2 := *p.Style
				styleByName[nk] = &cp2
			}
		}
		if p.ChainEntryID != "" {
			chainByID[p.ID] = p.ChainEntryID
			if sameSub && nk != "" {
				chainByName[nk] = p.ChainEntryID
			}
		}
	}
	for i := range incoming {
		nk := strings.ToLower(strings.TrimSpace(incoming[i].Name))
		if ic, ok := iconByID[incoming[i].ID]; ok {
			incoming[i].CustomIcon = ic
		} else if ic, ok := iconByName[nk]; ok {
			incoming[i].CustomIcon = ic
		}
		if st, ok := styleByID[incoming[i].ID]; ok && incoming[i].Style == nil {
			incoming[i].Style = st
		} else if st, ok := styleByName[nk]; ok && incoming[i].Style == nil {
			incoming[i].Style = st
		}
		if ch, ok := chainByID[incoming[i].ID]; ok && incoming[i].ChainEntryID == "" {
			incoming[i].ChainEntryID = ch
		} else if ch, ok := chainByName[nk]; ok && incoming[i].ChainEntryID == "" {
			incoming[i].ChainEntryID = ch
		}
	}

	incomingIDs := make(map[string]bool, len(incoming))
	incomingNameSet := make(map[string]bool, len(incoming))
	for _, np := range incoming {
		incomingIDs[np.ID] = true
		if nk := strings.ToLower(strings.TrimSpace(np.Name)); nk != "" {
			incomingNameSet[nk] = true
		}
	}
	prevSubIDs := make(map[string]bool)
	prevSubNameSet := make(map[string]bool)
	var removed []custom.DeletedLocation
	var removedNames []string
	kept := make([]Profile, 0, len(s.profiles)+len(incoming))
	for _, p := range s.profiles {
		sameSub := p.SubID == sub.ID || (oldSubID != "" && p.SubID == oldSubID)
		if !sameSub {
			kept = append(kept, p)
		} else {
			prevSubIDs[p.ID] = true
			nk := strings.ToLower(strings.TrimSpace(p.Name))
			if nk != "" {
				prevSubNameSet[nk] = true
			}
			if !incomingIDs[p.ID] {
				// Only treat as truly removed when the location name is NOT still present with rotated params!
				if nk == "" || !incomingNameSet[nk] {
					rName := p.Name
					if sub.HideServerIP {
						rName = scrubLockedProfileName(rName, p.Address)
					}
					removedNames = append(removedNames, rName)
					removed = append(removed, custom.DeletedLocation{
						ID: p.ID, Name: p.Name, Protocol: p.Protocol,
						Address: p.Address, Port: p.Port, RawURI: p.RawURI, RawXrayJSON: p.RawXrayJSON, Country: p.Country,
					})
				}
			}
		}
	}
	s.ensureCustomStoreLocked()
	if len(removed) > 0 {
		_ = s.customStore.ArchiveDeleted(removed)
	}

	// Keep subscription list clean: do NOT show noisy auto "+N / -N" location diff spam on refresh
	// (owners publish structured changelog/update cards via Subscription.Updates with unread bell badge instead).
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == sub.ID {
			s.subscriptions[i].LastRefreshDiff = nil
			break
		}
	}

	s.profiles = append(kept, incoming...)
	s.applyCustomOrderLocked()

	activeExists := false
	for _, p := range s.profiles {
		if p.ID == s.activeProfileID {
			activeExists = true
			break
		}
	}
	// When active profile disappears on refresh, NEVER silently auto-select an LTE/mobile-quota location!
	if !activeExists && len(incoming) > 0 {
		s.activeProfileID = pickFirstNonLTEProfileID(incoming)
	}
	if s.activeProfileID == "" && !activeExists && len(s.profiles) > 0 {
		s.activeProfileID = pickFirstNonLTEProfileID(s.profiles)
	}
	s.saveToDiskLocked()
}

func (s *CoreService) upsertProfiles(incoming []Profile) {
	s.mu.Lock()
	defer s.mu.Unlock()

	byID := make(map[string]int, len(s.profiles))
	for i, p := range s.profiles {
		byID[p.ID] = i
	}
	for _, np := range incoming {
		if idx, exists := byID[np.ID]; exists {
			if np.CustomIcon == "" {
				np.CustomIcon = s.profiles[idx].CustomIcon
			}
			if np.Style == nil {
				np.Style = s.profiles[idx].Style
			}
			s.profiles[idx] = np
		} else {
			byID[np.ID] = len(s.profiles)
			s.profiles = append(s.profiles, np)
		}
	}
	if s.activeProfileID == "" && len(s.profiles) > 0 {
		s.activeProfileID = pickFirstNonLTEProfileID(s.profiles)
	}
	s.saveToDiskLocked()
}

// PingAll runs real end-to-end sing-box HTTP 204 URLTests across all WAN VPN servers (with TCP fallback for loopback).
func (s *CoreService) PingAll() []Profile {
	s.ensureProbeEngine()
	s.mu.RLock()
	profs := append([]Profile(nil), s.profiles...)
	reg := s.protoRegistry
	s.mu.RUnlock()
	if len(profs) == 0 {
		return profs
	}
	var realProfs []Profile
	var fallbackTargets []probe.TargetSpec
	for _, p := range profs {
		if shouldUseRealURLTest(p) {
			realProfs = append(realProfs, p)
		} else {
			fallbackTargets = append(fallbackTargets, profileToProbeTarget(p, reg))
		}
	}
	if len(realProfs) > 0 {
		pSettings := s.probeOrch.Settings()
		s.mu.RLock()
		lockedIPs := make(map[string]bool)
		for _, sub := range s.subscriptions {
			if sub.HideServerIP {
				for _, p := range realProfs {
					if p.SubID == sub.ID {
						lockedIPs[p.ID] = true
					}
				}
			}
		}
		subPingModes, subPingEndpoints, subPingLocked := s.collectSubPingOverridesLocked()
		s.mu.RUnlock()
		ownVPNActive := s.engine != nil && s.engine.Status().State == state.StateConnected
		pingTimeout := DefaultURLTestTimeout
		if ownVPNActive {
			pingTimeout = ActiveVPNURLTestTimeout
		}
		RunRealProxyURLTestBatchWithOpts(context.Background(), realProfs, URLTestOptions{
			Concurrency:      DefaultURLTestConcurrency,
			Timeout:          pingTimeout,
			Probes:           DefaultURLTestProbes,
			Retries:          DefaultURLTestRetries,
			ProviderEndpoint: s.resolveProviderPingEndpoint(),
			CustomPingURL:    pSettings.CustomPingURL,
			QuickMode:        pSettings.QuickPingMode,
			PingOrder:        pSettings.PingOrder,
			SpikeSettings:    pSettings,
			OwnVPNActive:     ownVPNActive,
			LockedIPs:        lockedIPs,
			SubPingModes:     subPingModes,
			SubPingEndpoints: subPingEndpoints,
			SubPingLocked:    subPingLocked,
			Seed:             s.settings.Seed,
			Registry:         reg,
			Cache:            s.urlTestCache,
			Force:            true,
		}, func(qr probe.QuickResult) {
			_ = s.probeOrch.RecordQuickResult(qr)
			s.applyQuickLatency(qr)
		})
	}
	if len(fallbackTargets) > 0 {
		for qr := range s.quickPinger.PingAll(context.Background(), fallbackTargets, true) {
			_ = s.probeOrch.RecordQuickResult(qr)
			s.applyQuickLatency(qr)
		}
	}
	return s.GetProfiles()
}

func (s *CoreService) isSubIPLockedLocked(subID string) bool {
	if subID == "" {
		return false
	}
	for _, sub := range s.subscriptions {
		if sub.ID == subID {
			return sub.HideServerIP
		}
	}
	return false
}

// sanitizeLockedOutbound retains ONLY non-secret protocol/transport display metadata
// (so protocol badges like "VLESS · Reality · Vision" render cleanly without exposing IP/port/UUID/keys to React).
func sanitizeLockedOutbound(ob map[string]any) map[string]any {
	if ob == nil {
		return nil
	}
	safe := map[string]any{}
	if t, ok := ob["type"]; ok {
		safe["type"] = t
	}
	if f, ok := ob["flow"]; ok {
		safe["flow"] = f
	}
	if tr, ok := ob["transport"].(map[string]any); ok {
		if tt, ok := tr["type"]; ok {
			safe["transport"] = map[string]any{"type": tt}
		}
	}
	if tlsMap, ok := ob["tls"].(map[string]any); ok {
		stls := map[string]any{}
		if en, ok := tlsMap["enabled"]; ok {
			stls["enabled"] = en
		}
		if r, ok := tlsMap["reality"].(map[string]any); ok {
			if ren, ok := r["enabled"]; ok {
				stls["reality"] = map[string]any{"enabled": ren}
			}
		}
		if len(stls) > 0 {
			safe["tls"] = stls
		}
	}
	return safe
}

func scrubLockedProfileName(name, addr string) string {
	clean := name
	if a := strings.TrimSpace(addr); a != "" {
		clean = strings.ReplaceAll(clean, a, "Скрытый узел")
	}
	return clean
}

// GetProfiles returns a snapshot copy of all stored profiles, strictly redacting raw server IP,
// port, RawURI, IP-bearing fallback names, and outbound secrets for subscriptions whose owner enforced hide-server-ip.
func (s *CoreService) GetProfiles() []Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make([]Profile, len(s.profiles))
	for i, p := range s.profiles {
		if s.isSubIPLockedLocked(p.SubID) {
			p.Name = scrubLockedProfileName(p.Name, p.Address)
			p.Address = ""
			p.Port = 0
			p.RawURI = ""
			p.RawXrayJSON = ""
			p.Outbound = sanitizeLockedOutbound(p.Outbound)
		}
		cp[i] = p
	}
	return cp
}

// GetActiveProfileID returns the currently selected profile ID.
func (s *CoreService) GetActiveProfileID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeProfileID
}

// SelectProfile selects an active profile by ID without immediately dialing (marks manual selection)
// and invalidates its cached quick ping so server switches always measure fresh latency.
func (s *CoreService) SelectProfile(id string) error {
	s.ensureAutoSwitch()
	s.mu.Lock()
	found := false
	for _, p := range s.profiles {
		if p.ID == id {
			s.activeProfileID = id
			s.autoSwitch.SetManualSelection(true)
			s.saveToDiskLocked()
			found = true
			break
		}
	}
	qp := s.quickPinger
	uc := s.urlTestCache
	s.mu.Unlock()
	if !found {
		return errors.New("core: profile not found")
	}
	if qp != nil {
		qp.InvalidateLocation(id)
	}
	if uc != nil {
		uc.Delete(id)
	}
	return nil
}

// DeleteProfile removes a profile by ID and archives it into 7-day deleted_cache.json (Invariant #17).
func (s *CoreService) DeleteProfile(id string) []Profile {
	s.mu.Lock()
	next := make([]Profile, 0, len(s.profiles))
	var removed []custom.DeletedLocation
	for _, p := range s.profiles {
		if p.ID != id {
			next = append(next, p)
		} else {
			removed = append(removed, custom.DeletedLocation{
				ID: p.ID, Name: p.Name, Protocol: p.Protocol,
				Address: p.Address, Port: p.Port, RawURI: p.RawURI, RawXrayJSON: p.RawXrayJSON, Country: p.Country,
			})
		}
	}
	s.ensureCustomStoreLocked()
	if len(removed) > 0 {
		_ = s.customStore.ArchiveDeleted(removed)
	}
	s.profiles = next
	if s.activeProfileID == id {
		s.activeProfileID = pickFirstNonLTEProfileID(s.profiles)
	}
	s.saveToDiskLocked()
	qp := s.quickPinger
	uc := s.urlTestCache
	fp := s.fullProber
	po := s.probeOrch
	s.mu.Unlock()
	if qp != nil {
		qp.InvalidateLocation(id)
	}
	if uc != nil {
		uc.Delete(id)
	}
	if fp != nil {
		fp.InvalidateLocation(id)
	}
	if po != nil {
		po.InvalidateLocation(id)
	}
	return s.GetProfiles()
}

var (
	validFlagIconRe   = regexp.MustCompile(`^flag:[A-Za-z]{2,4}$`)
	validPresetIconRe = regexp.MustCompile(`^icon:[a-z0-9_-]{1,32}$`)
	validImgPrefixRe  = regexp.MustCompile(`^img:data:image/(png|jpeg|jpg|webp|svg\+xml|x-icon|vnd\.microsoft\.icon);base64,([A-Za-z0-9+/=]+)$`)
	unsafeSVGAttrRe   = regexp.MustCompile(`(?i)<script|on[a-z]+\s*=|javascript:|<foreignobject`)
)

// ValidateCustomIcon strictly validates custom flags, built-in icon presets, or inline base64 PNG/JPG/WebP/SVG/ICO images.
// Rejects remote http(s) tracking pixels, javascript: URLs, active SVG scripts, and oversized payloads (>256 KB).
func ValidateCustomIcon(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if len(v) > 262144 {
		return "", errors.New("core: custom icon exceeds 256 KB")
	}
	if validFlagIconRe.MatchString(v) {
		return "flag:" + strings.ToUpper(strings.TrimPrefix(v, "flag:")), nil
	}
	if validPresetIconRe.MatchString(strings.ToLower(v)) {
		return strings.ToLower(v), nil
	}
	if m := validImgPrefixRe.FindStringSubmatch(v); len(m) == 3 {
		mimeSub := strings.ToLower(m[1])
		b64 := m[2]
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(decoded) == 0 {
			return "", errors.New("core: invalid base64 image payload")
		}
		if mimeSub == "svg+xml" && unsafeSVGAttrRe.Match(decoded) {
			return "", errors.New("core: unsafe SVG content rejected")
		}
		return v, nil
	}
	return "", errors.New("core: unsupported custom icon format")
}

// SetProfileIcon validates and saves a custom flag/icon/image on a profile (persisted across refresh).
func (s *CoreService) SetProfileIcon(profileID, customIcon string) ([]Profile, error) {
	v, err := ValidateCustomIcon(customIcon)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	found := false
	for i := range s.profiles {
		if s.profiles[i].ID == profileID {
			s.profiles[i].CustomIcon = v
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return nil, errors.New("core: profile not found")
	}
	return s.GetProfiles(), nil
}

// SetSubscriptionIcon validates and saves a custom PNG/WebP/SVG/flag/preset icon on a subscription (persisted across refresh).
func (s *CoreService) SetSubscriptionIcon(subID, customIcon string) ([]Subscription, error) {
	v, err := ValidateCustomIcon(customIcon)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	found := false
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			if v == "" {
				s.subscriptions[i].IconUserTouched = false
				s.subscriptions[i].CustomIcon = s.subscriptions[i].OwnerIcon
			} else {
				s.subscriptions[i].IconUserTouched = true
				s.subscriptions[i].CustomIcon = v
			}
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return nil, errors.New("core: subscription not found")
	}
	return s.GetSubscriptions(), nil
}

// SetSubscriptionExpiryDisplay saves per-subscription expiry display overrides (format, custom prefix label, warning threshold days).
// Passing empty format resets that subscription to inherit the global AppearanceSettings expiry format.
func (s *CoreService) SetSubscriptionExpiryDisplay(subID, format, label string, warnDays int) ([]Subscription, error) {
	normFmt := NormalizeExpiryFormat(format, true)
	cleanLabel := SanitizeExpiryLabel(label)
	if warnDays < 0 {
		warnDays = 0
	} else if warnDays > 60 {
		warnDays = 60
	}
	s.mu.Lock()
	found := false
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].ExpiryFormat = normFmt
			s.subscriptions[i].ExpiryLabel = cleanLabel
			s.subscriptions[i].ExpiryWarnDays = warnDays
			s.subscriptions[i].ExpiryUserTouched = normFmt != "" || cleanLabel != "" || warnDays > 0
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return nil, errors.New("core: subscription not found")
	}
	return s.GetSubscriptions(), nil
}

// DismissSubscriptionRefreshDiff hides the legacy diff banner for one subscription.
func (s *CoreService) DismissSubscriptionRefreshDiff(subID string) []Subscription {
	s.mu.Lock()
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].LastRefreshDiff = nil
			s.saveToDiskLocked()
			break
		}
	}
	s.mu.Unlock()
	return s.GetSubscriptions()
}

// SetSubscriptionUpdatesState toggles visibility and read state of owner-authored update/changelog tabs
// for one subscription and persists it in DPAPI storage.
func (s *CoreService) SetSubscriptionUpdatesState(subID string, hidden bool, markRead bool) []Subscription {
	s.mu.Lock()
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].UpdatesHidden = hidden
			if markRead && s.subscriptions[i].UpdatesHash != "" {
				s.subscriptions[i].UpdatesReadHash = s.subscriptions[i].UpdatesHash
			}
			s.saveToDiskLocked()
			break
		}
	}
	s.mu.Unlock()
	return s.GetSubscriptions()
}

// ResetSubscriptionCustomizations restores all location names, custom icons, card styles, subscription icon,
// expiry overrides, and tags for a subscription back to the exact original values provided by the key.
func (s *CoreService) ResetSubscriptionCustomizations(subID string) ([]Profile, error) {
	s.mu.Lock()
	found := false
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			sub := &s.subscriptions[i]
			sub.IconUserTouched = false
			sub.CustomIcon = sub.OwnerIcon
			sub.ExpiryUserTouched = false
			sub.ExpiryFormat = ""
			sub.ExpiryLabel = ""
			sub.ExpiryWarnDays = 0
			sub.PinUserTouched = false
			if sub.OwnerPinned != nil {
				sub.Pinned = *sub.OwnerPinned
			} else {
				sub.Pinned = false
			}
			sub.Tags = append([]string(nil), sub.OwnerTags...)
			sub.LastRefreshDiff = nil
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return s.GetProfiles(), errors.New("core: subscription not found")
	}
	// Protect shared profile IDs that also exist in another subscription from losing their overrides
	otherSubIDs := make(map[string]bool)
	for _, p := range s.profiles {
		if p.SubID != subID {
			otherSubIDs[p.ID] = true
		}
	}
	s.ensureCustomStoreLocked()
	var idsToClear []string
	for i := range s.profiles {
		if s.profiles[i].SubID == subID {
			s.profiles[i].CustomIcon = ""
			s.profiles[i].Style = nil
			if !otherSubIDs[s.profiles[i].ID] {
				idsToClear = append(idsToClear, s.profiles[i].ID)
			}
		}
	}
	clearErr := s.customStore.ClearOverrides(idsToClear)
	_ = s.customStore.SetOrder(nil)
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetProfiles(), clearErr
}

// GetSettings returns current client settings.
func (s *CoreService) GetSettings() ClientSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.settings
	cp.SplitProcesses = append([]string(nil), s.settings.SplitProcesses...)
	return cp
}

// UpdateSettings updates backend settings cleanly.
func (s *CoreService) UpdateSettings(next ClientSettings) ClientSettings {
	s.mu.Lock()
	if next.MixedPort <= 0 {
		next.MixedPort = 2080
	}
	if next.Mode != "tun" && next.Mode != "proxy" {
		next.Mode = "proxy"
	}
	if next.ProtocolMode != "native" && next.ProtocolMode != "compat" {
		next.ProtocolMode = "native"
	}
	if next.DNSMode != "doh" && next.DNSMode != "default" && next.DNSMode != "custom" {
		next.DNSMode = "doh"
	}
	// Mandatory HWID policy: HWID tracking cannot be disabled in VALTIS.
	next.SendHWID = true
	// Preserve auxiliary fields managed by dedicated endpoints when omitted by partial callers.
	if next.Appearance == nil {
		next.Appearance = s.settings.Appearance
	}
	if next.ServiceToggles == nil {
		next.ServiceToggles = s.settings.ServiceToggles
	}
	if next.HideServerIPs == nil {
		next.HideServerIPs = s.settings.HideServerIPs
	}
	if next.AnimationsEnabled == nil {
		next.AnimationsEnabled = s.settings.AnimationsEnabled
	}
	if strings.TrimSpace(next.ClientIdentityMode) == "" {
		next.ClientIdentityMode = s.settings.ClientIdentityMode
		if next.ClientIdentityMode == "" {
			next.ClientIdentityMode = "valtis"
		}
	}
	if next.CustomClientName == "" && s.settings.CustomClientName != "" && next.ClientIdentityMode == "custom" {
		next.CustomClientName = s.settings.CustomClientName
	}
	if next.WindowWidth == 0 && s.settings.WindowWidth > 0 {
		next.WindowWidth = s.settings.WindowWidth
	}
	if next.WindowHeight == 0 && s.settings.WindowHeight > 0 {
		next.WindowHeight = s.settings.WindowHeight
	}
	if next.CloseToTray == nil {
		next.CloseToTray = s.settings.CloseToTray
	}
	if next.ProxyGuard == nil {
		next.ProxyGuard = s.settings.ProxyGuard
	}
	if next.BlockWebRTCSTUN == nil {
		next.BlockWebRTCSTUN = s.settings.BlockWebRTCSTUN
	}
	if next.PrivacyMode == "" && s.settings.PrivacyMode != "" {
		next.PrivacyMode = s.settings.PrivacyMode
	}
	if next.ServiceToggles == nil {
		next.ServiceToggles = s.settings.ServiceToggles
	}
	if next.DefaultChainEntryID == "" && s.settings.DefaultChainEntryID != "" {
		next.DefaultChainEntryID = s.settings.DefaultChainEntryID
	}
	if !next.ManualPinned && s.settings.ManualPinned {
		next.ManualPinned = s.settings.ManualPinned
	}
	if !next.ManualCollapsed && s.settings.ManualCollapsed {
		next.ManualCollapsed = s.settings.ManualCollapsed
	}
	s.settings = next
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetSettings()
}

// GetLogs returns buffered core logs for the Advanced view.
func (s *CoreService) GetLogs() []string {
	return s.engine.GetLogs()
}
