package winplatform

import (
	"strings"
	"sync"

	"valtis-next/backend/core"
	"valtis-next/backend/state"
)

// PlatformManager connects Windows WFP kill switch and WM_POWERBROADCAST sleep/wake handling
// directly into CoreService's SingBoxEngine state hooks.
type PlatformManager struct {
	mu           sync.Mutex
	coreSvc      *core.CoreService
	killSwitch   *KillSwitchManager
	powerWatcher *PowerWatcher
	wasConnected bool
	lastURI      string
	reconnects   int
	sleepCycle   uint64
	resumedCycle uint64
	userOffSeq   uint64
}

// NewPlatformManager wires Windows platform integration into CoreService.
func NewPlatformManager(coreSvc *core.CoreService, fw FirewallBackend) *PlatformManager {
	pm := &PlatformManager{
		coreSvc:    coreSvc,
		killSwitch: NewKillSwitchManager(fw),
	}
	pm.powerWatcher = NewPowerWatcher(pm.handlePowerEvent)

	if coreSvc != nil {
		if coreSvc.Engine() != nil {
			coreSvc.Engine().AddStateHook(pm.onCoreStateChange)
		}
		coreSvc.SetKillSwitchStatusProvider(&platformStatusProvider{fw: fw, ks: pm.killSwitch})
	}
	return pm
}

type platformStatusProvider struct {
	fw FirewallBackend
	ks *KillSwitchManager
}

func (p *platformStatusProvider) QueryKillSwitchServiceStatus() core.KillSwitchServiceStatus {
	if svcFW, ok := p.fw.(*ServiceFirewallBackend); ok {
		st := svcFW.QueryStatus()
		return core.KillSwitchServiceStatus{
			Running:     st.Running,
			Active:      st.Active,
			FilterCount: st.FilterCount,
			ServiceName: st.ServiceName,
			Message:     st.Message,
		}
	}
	return core.KillSwitchServiceStatus{
		Running:     true,
		Active:      p.ks.IsActive(),
		ServiceName: WindowsServiceName,
		Message:     "Локальный firewall backend активен",
	}
}

func (pm *PlatformManager) onCoreStateChange(st state.ConnectionState, cfg core.RuntimeConfig) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	switch st {
	case state.StateConnecting:
		if cfg.KillSwitch {
			serverAddr := strings.TrimSpace(cfg.Profile.Address)
			if cfg.ChainEntryOutbound != nil {
				if entrySrv, ok := cfg.ChainEntryOutbound["server"].(string); ok && strings.TrimSpace(entrySrv) != "" {
					serverAddr = strings.TrimSpace(entrySrv)
				} else if peers, ok := cfg.ChainEntryOutbound["peers"].([]map[string]any); ok && len(peers) > 0 {
					if pa, ok := peers[0]["address"].(string); ok && strings.TrimSpace(pa) != "" {
						serverAddr = strings.TrimSpace(pa)
					}
				} else if peersAny, ok := cfg.ChainEntryOutbound["peers"].([]any); ok && len(peersAny) > 0 {
					if pm, ok := peersAny[0].(map[string]any); ok {
						if pa, ok := pm["address"].(string); ok && strings.TrimSpace(pa) != "" {
							serverAddr = strings.TrimSpace(pa)
						}
					}
				}
			}
			tunIface := "valtis-tun0"
			for _, inb := range cfg.Inbounds {
				if typ, _ := inb["type"].(string); strings.EqualFold(typ, "tun") {
					if name, _ := inb["interface_name"].(string); strings.TrimSpace(name) != "" {
						tunIface = strings.TrimSpace(name)
					}
					break
				}
			}
			var allowList []string
			seenAllow := map[string]bool{}
			addAllow := func(h string) {
				h = strings.TrimSpace(h)
				if h == "" {
					return
				}
				k := strings.ToLower(h)
				if seenAllow[k] {
					return
				}
				seenAllow[k] = true
				allowList = append(allowList, h)
			}
			addAllow(serverAddr)
			if cfg.ChainEntryOutbound == nil {
				addAllow(cfg.XrayBypassHost)
				for _, bh := range cfg.XrayBypassHosts {
					addAllow(bh)
				}
			}
			allowedEndpoints := strings.Join(allowList, ",")
			if err := pm.killSwitch.Enable(allowedEndpoints, tunIface); err != nil {
				return err
			}
		}
	case state.StateConnected:
		pm.wasConnected = true
		// Always remember Profile.ID first so PowerResume preserves SubID and all owner locks (hide-server-ip, TSPU, Routing, DNS).
		if strings.TrimSpace(cfg.Profile.ID) != "" {
			pm.lastURI = strings.TrimSpace(cfg.Profile.ID)
		} else {
			pm.lastURI = cfg.Profile.RawURI
		}
	case state.StateIdle:
		// Explicit disconnect ALWAYS cancels any pending wake reconnect (even during sleep grace!).
		pm.wasConnected = false
		pm.userOffSeq++
		if !pm.killSwitch.IsSuspended() {
			return pm.killSwitch.Disable()
		}
	}
	return nil
}

func (pm *PlatformManager) handlePowerEvent(ev PowerEvent) {
	pm.mu.Lock()
	switch ev {
	case PowerSuspend:
		// Advance sleep cycle and enter sleep grace to prevent false kill-switch lockouts while NIC goes down.
		pm.sleepCycle++
		pm.killSwitch.SuspendForSleep()
		svc := pm.coreSvc
		pm.mu.Unlock()
		if svc != nil && svc.Engine() != nil {
			svc.Engine().AppendLog("INFO", "Windows WM_POWERBROADCAST: SUSPEND (sleep grace active)")
		}
		return
	case PowerResume:
		// Coalesce duplicate PBT_APMRESUMEAUTOMATIC + PBT_APMRESUMESUSPEND for the same sleep cycle into ONE resume!
		cycle := pm.sleepCycle
		if cycle > 0 && pm.resumedCycle == cycle {
			pm.mu.Unlock()
			return
		}
		pm.resumedCycle = cycle
		shouldReconnect := pm.wasConnected && pm.lastURI != "" && pm.coreSvc != nil
		uri := pm.lastURI
		offSeq := pm.userOffSeq
		svc := pm.coreSvc
		ks := pm.killSwitch
		if shouldReconnect {
			pm.reconnects++
		}
		pm.mu.Unlock()

		// Restore WFP kill-switch state cleanly (powerWndProc already dispatches off the Win32 thread).
		_ = ks.ResumeFromWake()
		if svc != nil && svc.Engine() != nil {
			svc.Engine().AppendLog("INFO", "Windows WM_POWERBROADCAST: RESUME (restoring tunnel)")
		}
		if shouldReconnect && svc != nil {
			go func() {
				pm.mu.Lock()
				stillAllowed := pm.wasConnected && pm.userOffSeq == offSeq
				pm.mu.Unlock()
				if !stillAllowed {
					return
				}
				_, _ = svc.StartProfile(uri)
			}()
		}
		return
	}
	pm.mu.Unlock()
}

// Start begins listening for Windows WM_POWERBROADCAST events.
func (pm *PlatformManager) Start() error {
	return pm.powerWatcher.Start()
}

// Stop tears down power watcher and disables active WFP filters cleanly.
func (pm *PlatformManager) Stop() {
	pm.powerWatcher.Stop()
	_ = pm.killSwitch.Disable()
}

// KillSwitch exposes the WFP manager for diagnostics and testing.
func (pm *PlatformManager) KillSwitch() *KillSwitchManager {
	return pm.killSwitch
}

// PowerWatcher exposes the power watcher for testing.
func (pm *PlatformManager) PowerWatcher() *PowerWatcher {
	return pm.powerWatcher
}

// ReconnectCount reports how many automatic sleep/wake recoveries were triggered.
func (pm *PlatformManager) ReconnectCount() int {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.reconnects
}
