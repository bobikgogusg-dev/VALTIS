package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	sblog "github.com/sagernet/sing-box/log"

	"valtis-next/backend/state"
)

// CoreBridge abstracts the underlying VPN core lifecycle so platform and UI layers remain decoupled.
type CoreBridge interface {
	Start(cfg RuntimeConfig) error
	Stop() error
	Reload(cfg RuntimeConfig) error
	Status() state.Status
	Metrics() Metrics
}

// StateHook is invoked synchronously on backend state transitions (used by Windows WFP/TUN hooks).
type StateHook func(st state.ConnectionState, cfg RuntimeConfig) error

// RemoteTUNRunner delegates privileged sing-box TUN lifecycle (Wintun adapter creation/teardown)
// to the LocalSystem Windows Service (ValtisNext) so the unprivileged desktop GUI runs without UAC.
type RemoteTUNRunner interface {
	IsAvailable() bool
	StartTUN(rawJSON []byte) (string, error)
	StopTUN() error
	TUNStatus() (active bool, iface string, err error)
	TUNMetrics() (TrafficSnapshot, error)
	CloseTUNConnection(id string) error
}

func hasTUNInbound(inbounds []map[string]any) bool {
	for _, in := range inbounds {
		if typ, _ := in["type"].(string); strings.EqualFold(typ, "tun") {
			return true
		}
	}
	return false
}

// SingBoxEngine implements CoreBridge over an embedded sing-box library instance.
type SingBoxEngine struct {
	mu           sync.Mutex
	logMu        sync.Mutex
	stateSvc     *state.StateService
	inst         *box.Box
	cancel       context.CancelFunc
	trafficMgr   *ProxyTrafficBundle
	lastUpBytes  int64
	lastDnBytes  int64
	lastSampleAt time.Time
	remoteTUN       RemoteTUNRunner
	remoteActive    bool
	remoteFailCount int
	reloading       bool
	killSwitchArmed bool
	sessionGen      uint64
	xraySidecar  *XraySidecar
	onCrash      func(reason string)
	lastCfg      RuntimeConfig
	startedAt    time.Time
	metrics      Metrics
	logs         []string
	hooks        []StateHook
}

var _ CoreBridge = (*SingBoxEngine)(nil)

// NewSingBoxEngine creates a new engine tied to the authoritative StateService.
func NewSingBoxEngine(stateSvc *state.StateService) *SingBoxEngine {
	if stateSvc == nil {
		stateSvc = state.NewStateService()
	}
	return &SingBoxEngine{
		stateSvc: stateSvc,
		metrics: Metrics{
			State: state.StateIdle,
		},
		logs: make([]string, 0, 128),
	}
}

// AddStateHook registers a platform hook (e.g. Windows WFP kill-switch or sleep/wake handler).
func (e *SingBoxEngine) AddStateHook(h StateHook) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if h != nil {
		e.hooks = append(e.hooks, h)
	}
}

// SetRemoteTUNRunner attaches the LocalSystem Windows Service IPC runner for elevation-free TUN mode.
func (e *SingBoxEngine) SetRemoteTUNRunner(r RemoteTUNRunner) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.remoteTUN = r
}

// HasRemoteTUNService reports whether the privileged ValtisNext TUN service is running and reachable.
func (e *SingBoxEngine) HasRemoteTUNService() bool {
	e.mu.Lock()
	r := e.remoteTUN
	e.mu.Unlock()
	return r != nil && r.IsAvailable()
}

// XrayPID returns the PID of VALTIS's own bundled Xray sidecar process (0 when not active).
func (e *SingBoxEngine) XrayPID() int {
	e.mu.Lock()
	sc := e.xraySidecar
	e.mu.Unlock()
	return sc.PID()
}

// QueryRemoteTUNStatus returns live reachability and Wintun adapter status from the service.
func (e *SingBoxEngine) QueryRemoteTUNStatus() (running bool, active bool, iface string) {
	e.mu.Lock()
	r := e.remoteTUN
	e.mu.Unlock()
	if r == nil {
		return false, false, ""
	}
	act, ifc, err := r.TUNStatus()
	if err != nil {
		return false, false, ""
	}
	return true, act, ifc
}

// AppendLog adds a timestamped entry to the bounded in-memory log buffer (lock-independent from lifecycle mu).
func (e *SingBoxEngine) AppendLog(level, msg string) {
	e.appendLogLocked(level, msg)
}

func (e *SingBoxEngine) appendLogLocked(level, msg string) {
	line := fmt.Sprintf("%s [%s] %s", time.Now().UTC().Format("15:04:05"), level, msg)
	e.logMu.Lock()
	e.logs = append(e.logs, line)
	if len(e.logs) > 400 {
		e.logs = e.logs[len(e.logs)-400:]
	}
	e.logMu.Unlock()
}

// GetLogs returns a copy of buffered core logs.
func (e *SingBoxEngine) GetLogs() []string {
	e.logMu.Lock()
	defer e.logMu.Unlock()
	cp := make([]string, len(e.logs))
	copy(cp, e.logs)
	return cp
}

type engineLogAdapter struct {
	engine *SingBoxEngine
}

func (a engineLogAdapter) WriteMessage(level sblog.Level, message string) {
	if a.engine == nil {
		return
	}
	lvl := "INFO"
	switch {
	case level <= sblog.LevelError:
		lvl = "ERR"
	case level == sblog.LevelWarn:
		lvl = "WARN"
	}
	a.engine.AppendLog("sing-box/"+lvl, message)
}

// SetCrashHandler registers a callback invoked if a critical child sidecar (e.g. xray.exe) dies unexpectedly.
func (e *SingBoxEngine) SetCrashHandler(fn func(reason string)) {
	e.mu.Lock()
	e.onCrash = fn
	e.mu.Unlock()
}

func (e *SingBoxEngine) handleXrayUnexpectedExit(sc *XraySidecar, errText string) {
	msg := "ядро Xray-core неожиданно завершилось"
	if errText != "" {
		msg += ": " + errText
	}
	e.mu.Lock()
	if e.xraySidecar != sc {
		e.mu.Unlock()
		return
	}
	keepKillSwitch := e.lastCfg.KillSwitch
	e.appendLogLocked("ERR", "[XRAY-WATCHDOG] "+msg)
	if keepKillSwitch {
		e.appendLogLocked("WARN", "[KILLSWITCH] Fail-closed: WFP-блокировка остается активной после сбоя Xray до переподключения или нажатия «Отключить»")
	}
	_ = e.stopLockedWithOptions(keepKillSwitch)
	e.killSwitchArmed = keepKillSwitch
	e.metrics.KillSwitchLocked = keepKillSwitch
	e.metrics.LastError = msg
	crashGen := e.sessionGen
	cb := e.onCrash
	e.mu.Unlock()
	if cb != nil {
		// Guard against delayed crash handler clearing a newer session that already started.
		e.mu.Lock()
		stillSame := e.sessionGen == crashGen
		e.mu.Unlock()
		if stillSame {
			cb(msg)
		}
	}
}

func scrubRuntimeError(err error, cfg RuntimeConfig) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if !cfg.HideServerIP {
		return msg
	}
	for _, h := range append([]string{cfg.Profile.Address, cfg.XrayBypassHost}, cfg.XrayBypassHosts...) {
		h = strings.TrimSpace(h)
		if len(h) >= 4 {
			msg = strings.ReplaceAll(msg, h, "[скрыто]")
		}
	}
	return msg
}

func scrubRuntimeErrObj(err error, cfg RuntimeConfig) error {
	if err == nil {
		return nil
	}
	safe := scrubRuntimeError(err, cfg)
	if safe == err.Error() {
		return err
	}
	return errors.New(safe)
}

// Start launches the embedded sing-box core with the supplied RuntimeConfig.
func (e *SingBoxEngine) Start(cfg RuntimeConfig) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.inst != nil || e.remoteActive {
		if stopErr := e.stopLockedWithOptions(e.lastCfg.KillSwitch && cfg.KillSwitch); stopErr != nil {
			safeErr := scrubRuntimeError(stopErr, cfg)
			e.metrics.LastError = safeErr
			e.appendLogLocked("ERR", "cannot start new session before previous core stops: "+safeErr)
			return fmt.Errorf("не удалось остановить предыдущую сессию: %s", safeErr)
		}
	}
	// If switching from KillSwitch-armed state (or post-crash WFP lockout) to a mode without KillSwitch (e.g. System Proxy),
	// explicitly disarm lingering WFP filters BEFORE starting the new session (fail closed if WFP disarm fails!)
	if !cfg.KillSwitch && e.killSwitchArmed {
		for _, h := range e.hooks {
			if herr := h(state.StateIdle, e.lastCfg); herr != nil {
				e.metrics.KillSwitchLocked = true
				safeErr := scrubRuntimeError(herr, cfg)
				e.metrics.LastError = safeErr
				e.appendLogLocked("ERR", "[KILLSWITCH] failed to disarm WFP before switching mode: "+safeErr)
				return fmt.Errorf("не удалось снять WFP Kill Switch перед сменой режима: %s", safeErr)
			}
		}
		e.killSwitchArmed = false
		e.metrics.KillSwitchLocked = false
	}
	e.sessionGen++

	if _, err := e.stateSvc.Transition(state.EventConnectRequested, ""); err != nil {
		return err
	}
	safeLogName := cfg.Profile.Name
	if cfg.HideServerIP {
		safeLogName = scrubLockedProfileName(safeLogName, cfg.Profile.Address)
	}
	e.appendLogLocked("INFO", fmt.Sprintf("starting core: profile=%s protocol=%s mode=%s", safeLogName, cfg.Profile.Protocol, cfg.Mode))

	// Dual-Core routing: profiles using Xray-only transports/encryption (XHTTP / SplitHTTP / ML-KEM-768)
	// launch bundled Xray-core on a local loopback SOCKS5 port and chain into sing-box for TUN, routing & live stats.
	var launchedXray *XraySidecar
	if RequiresXrayCore(cfg.Profile) {
		sc, xerr := StartXraySidecarWithTuning(cfg.Profile, cfg.PacketTuning)
		if xerr != nil {
			_, _ = e.stateSvc.Transition(state.EventConnectError, xerr.Error())
			e.metrics.State = state.StateIdle
			e.metrics.LastError = xerr.Error()
			e.appendLogLocked("ERR", "Xray-core sidecar failed: "+xerr.Error())
			return xerr
		}
		launchedXray = sc
		cfg.XrayBypassHost = cfg.Profile.Address
		cfg.XrayBypassHosts = ExtractXrayOutboundHosts(cfg.Profile)
		cfg.XrayBinaryPath = sc.BinaryPath()
		cfg.Profile.Outbound = map[string]any{
			"type":        "socks",
			"tag":         "proxy",
			"server":      "127.0.0.1",
			"server_port": sc.Port(),
			"username":    sc.Username(),
			"password":    sc.Password(),
		}
		e.appendLogLocked("INFO", fmt.Sprintf("Xray-core dual-core sidecar active on 127.0.0.1:%d (XHTTP/ML-KEM-768 -> sing-box %s)", sc.Port(), cfg.Mode))
	}
	stopLaunchedXray := func() {
		if launchedXray != nil {
			launchedXray.Stop()
			launchedXray = nil
		}
	}

	needsTUN := strings.EqualFold(cfg.Mode, "tun") || hasTUNInbound(cfg.Inbounds)
	if needsTUN && e.remoteTUN != nil && e.remoteTUN.IsAvailable() {
		raw, rerr := BuildSingBoxJSON(cfg)
		if rerr != nil {
			stopLaunchedXray()
			_, _ = e.stateSvc.Transition(state.EventConnectError, rerr.Error())
			e.metrics.State = state.StateIdle
			e.metrics.LastError = rerr.Error()
			e.appendLogLocked("ERR", rerr.Error())
			return rerr
		}
		iface, serr := e.remoteTUN.StartTUN(raw)
		if serr != nil {
			stopLaunchedXray()
			safeErr := scrubRuntimeError(serr, cfg)
			_, _ = e.stateSvc.Transition(state.EventConnectError, safeErr)
			e.metrics.State = state.StateIdle
			e.metrics.LastError = safeErr
			e.appendLogLocked("ERR", "service TUN start failed: "+safeErr)
			return scrubRuntimeErrObj(serr, cfg)
		}
		for _, h := range e.hooks {
			if err := h(state.StateConnecting, cfg); err != nil {
				_ = e.remoteTUN.StopTUN()
				stopLaunchedXray()
				safeErr := scrubRuntimeError(err, cfg)
				_, _ = e.stateSvc.Transition(state.EventConnectError, safeErr)
				e.metrics.State = state.StateIdle
				e.metrics.LastError = safeErr
				e.appendLogLocked("ERR", "fail-closed platform hook rejected service TUN: "+safeErr)
				return scrubRuntimeErrObj(err, cfg)
			}
		}
		e.remoteActive = true
		e.remoteFailCount = 0
		e.killSwitchArmed = cfg.KillSwitch
		e.metrics.KillSwitchLocked = false
		e.xraySidecar = launchedXray
		if launchedXray != nil {
			scRef := launchedXray
			scRef.WatchExit(func(errText string) {
				e.handleXrayUnexpectedExit(scRef, errText)
			})
		}
		e.lastCfg = cfg
		e.startedAt = time.Now().UTC()
		e.lastUpBytes = 0
		e.lastDnBytes = 0
		e.lastSampleAt = time.Now()
		_, _ = e.stateSvc.Transition(state.EventConnectSucceeded, "")
		e.metrics.State = state.StateConnected
		e.metrics.ActiveProfile = safeLogName
		e.metrics.Protocol = cfg.Profile.Protocol
		e.metrics.LastError = ""
		e.appendLogLocked("INFO", fmt.Sprintf("sing-box TUN adapter active via ValtisNext service (%s)", iface))
		for _, h := range e.hooks {
			if err := h(state.StateConnected, cfg); err != nil {
				e.appendLogLocked("WARN", "post-connect hook warning: "+err.Error())
			}
		}
		return nil
	}

	inst, cancel, err := NewSingBoxInstanceWithLogger(context.Background(), cfg, engineLogAdapter{engine: e})
	if err != nil {
		stopLaunchedXray()
		_, _ = e.stateSvc.Transition(state.EventConnectError, err.Error())
		e.metrics.State = state.StateIdle
		e.metrics.LastError = err.Error()
		e.appendLogLocked("ERR", err.Error())
		return err
	}

	// Attach traffic trackers BEFORE inst.Start() so even first-millisecond connections are tracked.
	tm := NewProxyTrafficBundle()
	if r := inst.Router(); r != nil {
		tm.AttachToRouter(r)
	}

	if err := inst.Start(); err != nil {
		_ = inst.Close()
		cancel()
		// Fallback for antivirus/HIPS sandboxes (e.g. Kaspersky blocking bbolt cache-file open):
		// retry in pure in-memory mode (logWriter=nil -> sing-box disables cache-file completely).
		if strings.Contains(strings.ToLower(err.Error()), "cache-file") {
			e.appendLogLocked("WARN", "cache-file restricted by host security policy ("+err.Error()+"); retrying core in memory-only mode")
			memInst, memCancel, memErr := NewSingBoxInstanceWithLogger(context.Background(), cfg, nil)
			if memErr == nil {
				tm = NewProxyTrafficBundle()
				if r := memInst.Router(); r != nil {
					tm.AttachToRouter(r)
				}
				if startErr := memInst.Start(); startErr == nil {
					inst = memInst
					cancel = memCancel
					err = nil
				} else {
					_ = memInst.Close()
					memCancel()
					err = startErr
				}
			} else {
				err = memErr
			}
		}
		if err != nil {
			stopLaunchedXray()
			if needsTUN && (strings.Contains(strings.ToLower(err.Error()), "access is denied") || strings.Contains(strings.ToLower(err.Error()), "wintun") || strings.Contains(strings.ToLower(err.Error()), "tun")) {
				err = fmt.Errorf("не удалось создать TUN-адаптер valtis-tun0: служба ValtisNext не запущена (установите через VALTIS-Setup или кнопку «Установить TUN-службу» в Настройки -> Туннель). Детали: %w", err)
			}
			safeErr := scrubRuntimeError(err, cfg)
			_, _ = e.stateSvc.Transition(state.EventConnectError, safeErr)
			e.metrics.State = state.StateIdle
			e.metrics.LastError = safeErr
			e.appendLogLocked("ERR", "sing-box start failed: "+safeErr)
			return scrubRuntimeErrObj(err, cfg)
		}
	}

	// Fail-closed: run pre-connect platform hooks (e.g. Windows WFP kill switch) BEFORE entering CONNECTED.
	for _, h := range e.hooks {
		if err := h(state.StateConnecting, cfg); err != nil {
			_ = inst.Close()
			cancel()
			stopLaunchedXray()
			safeErr := scrubRuntimeError(err, cfg)
			_, _ = e.stateSvc.Transition(state.EventConnectError, safeErr)
			e.metrics.State = state.StateIdle
			e.metrics.LastError = safeErr
			e.appendLogLocked("ERR", "fail-closed platform hook rejected connection: "+safeErr)
			return scrubRuntimeErrObj(err, cfg)
		}
	}

	e.inst = inst
	e.cancel = cancel
	e.killSwitchArmed = cfg.KillSwitch
	e.metrics.KillSwitchLocked = false
	e.xraySidecar = launchedXray
	if launchedXray != nil {
		scRef := launchedXray
		scRef.WatchExit(func(errText string) {
			e.handleXrayUnexpectedExit(scRef, errText)
		})
	}
	e.trafficMgr = tm
	e.lastUpBytes = 0
	e.lastDnBytes = 0
	e.lastSampleAt = time.Now()
	e.lastCfg = cfg
	e.startedAt = time.Now().UTC()
	_, _ = e.stateSvc.Transition(state.EventConnectSucceeded, "")

	e.metrics.State = state.StateConnected
	e.metrics.ActiveProfile = safeLogName
	e.metrics.Protocol = cfg.Profile.Protocol
	e.metrics.LastError = ""
	e.appendLogLocked("INFO", "sing-box core connected")

	for _, h := range e.hooks {
		if err := h(state.StateConnected, cfg); err != nil {
			e.appendLogLocked("WARN", "post-connect hook warning: "+err.Error())
		}
	}
	return nil
}

// BeginReload marks an in-flight atomic reload/gear-shift so WFP Kill Switch filters stay armed (zero IP leak window).
func (e *SingBoxEngine) BeginReload() {
	e.mu.Lock()
	e.reloading = true
	e.mu.Unlock()
}

// EndReload clears the reload guard after restart completes (caller stops cleanly on failure).
func (e *SingBoxEngine) EndReload() {
	e.mu.Lock()
	e.reloading = false
	e.mu.Unlock()
}

// MarkKillSwitchLocked explicitly surfaces an active fail-closed WFP lockout to the UI
// (e.g. after a failed server switch while Kill Switch stayed armed).
func (e *SingBoxEngine) MarkKillSwitchLocked() {
	e.mu.Lock()
	e.killSwitchArmed = true
	e.metrics.KillSwitchLocked = true
	e.mu.Unlock()
}

// SessionGen returns the monotonic session generation counter for crash-callback staleness checks.
func (e *SingBoxEngine) SessionGen() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessionGen
}

// Stop shuts down the active sing-box instance cleanly, disarms WFP Kill Switch, and propagates teardown errors.
func (e *SingBoxEngine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stopLocked()
}

// stopWithFailClosed stops the running core while keeping WFP Kill Switch armed fail-closed.
func (e *SingBoxEngine) stopWithFailClosed() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reloading = false
	return e.stopLockedWithOptions(true)
}

func (e *SingBoxEngine) stopLocked() error {
	return e.stopLockedWithOptions(false)
}

func (e *SingBoxEngine) stopLockedWithOptions(keepKillSwitch bool) error {
	stopStart := time.Now()
	e.sessionGen++
	var firstErr error
	var tunStopMs, xrayStopMs, wfpMs int64
	if e.remoteActive && e.remoteTUN != nil {
		t0 := time.Now()
		if err := e.remoteTUN.StopTUN(); err != nil {
			firstErr = fmt.Errorf("stop service TUN failed: %w", err)
			e.appendLogLocked("ERR", "[TUN] "+firstErr.Error())
		} else {
			e.remoteActive = false
			e.remoteFailCount = 0
		}
		tunStopMs = time.Since(t0).Milliseconds()
	}
	if e.trafficMgr != nil {
		e.trafficMgr.CloseAllConnections()
		e.trafficMgr = nil
	}
	if e.inst != nil {
		if cerr := e.inst.Close(); cerr != nil && firstErr == nil {
			firstErr = fmt.Errorf("sing-box close failed: %w", cerr)
			e.appendLogLocked("WARN", "[CORE] "+firstErr.Error())
		}
		e.inst = nil
	}
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if e.xraySidecar != nil {
		t1 := time.Now()
		e.xraySidecar.Stop()
		e.xraySidecar = nil
		xrayStopMs = time.Since(t1).Milliseconds()
	}
	_, _ = e.stateSvc.Transition(state.EventDisconnect, "")
	e.metrics.State = state.StateIdle
	e.metrics.DownBps = 0
	e.metrics.UpBps = 0
	e.metrics.TotalDown = 0
	e.metrics.TotalUp = 0
	e.metrics.DirectDown = 0
	e.metrics.DirectUp = 0
	e.metrics.ActiveConns = 0
	e.lastUpBytes = 0
	e.lastDnBytes = 0
	if firstErr != nil {
		e.metrics.LastError = firstErr.Error()
	}

	// During atomic hot-reload, autopilot gear shift, or unexpected Xray crash with Kill Switch ON,
	// keep WFP Kill Switch ARMED fail-closed (never drop firewall to StateIdle until explicit Disconnect!).
	if !e.reloading && !keepKillSwitch {
		t2 := time.Now()
		hookFailed := false
		for _, h := range e.hooks {
			if herr := h(state.StateIdle, e.lastCfg); herr != nil {
				hookFailed = true
				if firstErr == nil {
					firstErr = fmt.Errorf("kill switch disarm failed: %w", herr)
				}
				e.appendLogLocked("ERR", "[KILLSWITCH] disarm failed: "+herr.Error())
			}
		}
		wfpMs = time.Since(t2).Milliseconds()
		if !hookFailed {
			e.killSwitchArmed = false
			e.metrics.KillSwitchLocked = false
		} else {
			e.metrics.KillSwitchLocked = e.killSwitchArmed
		}
	} else if keepKillSwitch {
		e.killSwitchArmed = true
		e.metrics.KillSwitchLocked = true
	}
	e.appendLogLocked("INFO", fmt.Sprintf("sing-box core stopped (total=%dms tun=%dms xray=%dms wfp=%dms err=%v)",
		time.Since(stopStart).Milliseconds(), tunStopMs, xrayStopMs, wfpMs, firstErr != nil))
	return firstErr
}

// Reload atomically stops and restarts the core with updated configuration while keeping WFP Kill Switch armed.
func (e *SingBoxEngine) Reload(cfg RuntimeConfig) error {
	e.mu.Lock()
	keepKS := e.lastCfg.KillSwitch || cfg.KillSwitch
	e.reloading = true
	_ = e.stopLockedWithOptions(keepKS)
	e.mu.Unlock()

	err := e.Start(cfg)

	e.mu.Lock()
	e.reloading = false
	if err != nil && (cfg.KillSwitch || e.killSwitchArmed) {
		e.killSwitchArmed = true
		e.metrics.KillSwitchLocked = true
	}
	e.mu.Unlock()
	return err
}

// Status returns the authoritative state machine status.
func (e *SingBoxEngine) Status() state.Status {
	st, _ := e.stateSvc.GetStatus()
	return st
}

// TrafficSnapshot computes live upload/download speed, session totals, and active connections
// for both local sing-box instances and LocalSystem service TUN instances.
func (e *SingBoxEngine) TrafficSnapshot() TrafficSnapshot {
	e.mu.Lock()
	if e.metrics.State != state.StateConnected {
		e.mu.Unlock()
		return TrafficSnapshot{Connections: []ActiveConnection{}}
	}
	gen := e.sessionGen
	useRemote := e.remoteActive && e.remoteTUN != nil
	remoteClient := e.remoteTUN
	trafficMgr := e.trafficMgr
	fallbackSnap := TrafficSnapshot{
		UpBps:           e.metrics.UpBps,
		DownBps:         e.metrics.DownBps,
		TotalUpBytes:    e.metrics.TotalUp,
		TotalDownBytes:  e.metrics.TotalDown,
		DirectUpBytes:   e.metrics.DirectUp,
		DirectDownBytes: e.metrics.DirectDown,
		ActiveCount:     e.metrics.ActiveConns,
		Connections:     []ActiveConnection{},
	}
	e.mu.Unlock()

	var totalUp, totalDown, directUp, directDown int64
	var conns []ActiveConnection
	if useRemote {
		// Perform LocalSystem named-pipe IPC strictly OUTSIDE e.mu.Lock() so UI/Stop never stall on IPC!
		snap, err := remoteClient.TUNMetrics()
		if err != nil {
			// Telemetry MUST be strictly read-only: NEVER call StopTUN() from TrafficSnapshot()!
			// Only an explicit "tun session inactive" response from the service proves remote TUN loss;
			// slow/transient IPC timeouts keep the session active and return last known fallback telemetry.
			confirmedDead := strings.Contains(strings.ToLower(err.Error()), "tun session inactive")
			if !confirmedDead {
				e.mu.Lock()
				stillValid := e.metrics.State == state.StateConnected && e.sessionGen == gen
				if stillValid {
					e.remoteFailCount++
				}
				fails := e.remoteFailCount
				e.mu.Unlock()
				if !stillValid {
					return TrafficSnapshot{Connections: []ActiveConnection{}}
				}
				if fails < 2 {
					return fallbackSnap
				}
				// Confirm explicitly via TUNStatus: ONLY transition to crash/idle when the service responds OK with active=false!
				act, _, serr := remoteClient.TUNStatus()
				if serr != nil {
					// Transient IPC timeout / busy service: preserve active tunnel and return cached snapshot!
					return fallbackSnap
				}
				if act {
					e.mu.Lock()
					if e.sessionGen == gen {
						e.remoteFailCount = 0
					}
					e.mu.Unlock()
					return fallbackSnap
				}
			}
			var crashCB func(string)
			var crashMsg string
			e.mu.Lock()
			if e.metrics.State == state.StateConnected && e.sessionGen == gen {
				e.remoteActive = false
				e.remoteFailCount = 0
				if e.xraySidecar != nil {
					e.xraySidecar.Stop()
					e.xraySidecar = nil
				}
				e.metrics.State = state.StateIdle
				e.metrics.DownBps = 0
				e.metrics.UpBps = 0
				e.metrics.ActiveConns = 0
				e.metrics.KillSwitchLocked = e.killSwitchArmed
				crashMsg = "Служба ValtisNext остановлена или перезапущена: TUN-туннель отключен"
				e.metrics.LastError = crashMsg
				_, _ = e.stateSvc.Transition(state.EventDisconnect, crashMsg)
				e.appendLogLocked("ERR", "[TUN] "+crashMsg)
				crashCB = e.onCrash
			}
			e.mu.Unlock()
			if crashCB != nil {
				// Dispatch crash cleanup asynchronously AFTER releasing telemetry locks so callers holding
				// CoreService.connectMu (e.g. Stop() -> sampleAndAccumulateTraffic -> TrafficSnapshot) NEVER deadlock!
				go func(cb func(string), msg string, expectedGen uint64) {
					e.mu.Lock()
					stillSame := e.sessionGen == expectedGen && e.metrics.State == state.StateIdle
					e.mu.Unlock()
					if stillSame {
						cb(msg)
					}
				}(crashCB, crashMsg, gen)
			}
			return TrafficSnapshot{Connections: []ActiveConnection{}}
		}
		e.mu.Lock()
		e.remoteFailCount = 0
		e.mu.Unlock()
		totalUp = snap.TotalUpBytes
		totalDown = snap.TotalDownBytes
		directUp = snap.DirectUpBytes
		directDown = snap.DirectDownBytes
		conns = snap.Connections
	} else if trafficMgr != nil {
		totalUp, totalDown, directUp, directDown, conns = trafficMgr.Snapshot()
	}
	if conns == nil {
		conns = []ActiveConnection{}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	// MEDIUM #17 fix: reject stale samples if a disconnect/reconnect occurred while sampling unlocked!
	if e.metrics.State != state.StateConnected || e.sessionGen != gen {
		return TrafficSnapshot{Connections: []ActiveConnection{}}
	}

	now := time.Now()
	dt := now.Sub(e.lastSampleAt).Seconds()
	upBps := e.metrics.UpBps
	dnBps := e.metrics.DownBps
	if dt >= 0.4 {
		dUp := totalUp - e.lastUpBytes
		dDn := totalDown - e.lastDnBytes
		if dUp < 0 {
			dUp = 0
		}
		if dDn < 0 {
			dDn = 0
		}
		upBps = int64(float64(dUp) / dt)
		dnBps = int64(float64(dDn) / dt)
		e.lastUpBytes = totalUp
		e.lastDnBytes = totalDown
		e.lastSampleAt = now
		e.metrics.UpBps = upBps
		e.metrics.DownBps = dnBps
	}
	e.metrics.TotalUp = totalUp
	e.metrics.TotalDown = totalDown
	e.metrics.DirectUp = directUp
	e.metrics.DirectDown = directDown
	e.metrics.ActiveConns = len(conns)

	return TrafficSnapshot{
		UpBps:           upBps,
		DownBps:         dnBps,
		TotalUpBytes:    totalUp,
		TotalDownBytes:  totalDown,
		DirectUpBytes:   directUp,
		DirectDownBytes: directDown,
		ActiveCount:     len(conns),
		Connections:     conns,
	}
}

// CloseConnection terminates a single active connection by ID.
func (e *SingBoxEngine) CloseConnection(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.remoteActive && e.remoteTUN != nil {
		return e.remoteTUN.CloseTUNConnection(id) == nil
	}
	if e.trafficMgr == nil {
		return false
	}
	return e.trafficMgr.CloseConnection(id)
}

// CloseAllConnections terminates all active connections.
func (e *SingBoxEngine) CloseAllConnections() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.remoteActive && e.remoteTUN != nil {
		_ = e.remoteTUN.CloseTUNConnection("*")
		return
	}
	if e.trafficMgr != nil {
		e.trafficMgr.CloseAllConnections()
	}
}

// Metrics returns a thread-safe snapshot of runtime telemetry with live traffic speed updates.
func (e *SingBoxEngine) Metrics() Metrics {
	if e.Status().State == state.StateConnected {
		_ = e.TrafficSnapshot()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	m := e.metrics
	if m.State == state.StateConnected && !e.startedAt.IsZero() {
		m.UptimeSec = int64(time.Since(e.startedAt).Seconds())
	}
	return m
}
