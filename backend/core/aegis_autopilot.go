package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"

	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/state"
)

// AegisAutopilotEvent records one live wave detection or automatic gear shift event.
type AegisAutopilotEvent struct {
	Timestamp string `json:"timestamp"`
	Wave      string `json:"wave"`
	FromGear  string `json:"fromGear"`
	ToGear    string `json:"toGear"`
	SNIDonor  string `json:"sniDonor"`
	Switched  bool   `json:"switched"`
	Reason    string `json:"reason"`
}

// AegisAutopilotStatus is the UI-bound live snapshot of the background VALTIS-Aegis Wave Autopilot.
type AegisAutopilotStatus struct {
	Enabled        bool                  `json:"enabled"`
	Running        bool                  `json:"running"`
	Mode           string                `json:"mode"`
	ActiveGear     string                `json:"activeGear"`
	SNIDonor       string                `json:"sniDonor"`
	LastWave       string                `json:"lastWave"`
	LastProbeAt    string                `json:"lastProbeAt,omitempty"`
	LastRTTMs      int                   `json:"lastRttMs"`
	AutoShiftCount int                   `json:"autoShiftCount"`
	RecentEvents   []AegisAutopilotEvent `json:"recentEvents"`
}

// AegisAutopilotProbeFunc probes the live active tunnel and emits a TelemetrySample for Wave Detector.
type AegisAutopilotProbeFunc func(ctx context.Context, cfg aegis.Config, proxyPort int) aegis.TelemetrySample

// aegisProxyTransport describes an authoritative loopback proxy inbound for fail-closed probing.
// Direct OS dialing is intentionally forbidden so teardown races can never leak probe traffic over the ISP NIC.
type aegisProxyTransport struct {
	Scheme   string // "socks5" or "http"
	Port     int
	Username string
	Password string
}

func (t aegisProxyTransport) Valid() bool {
	return (t.Scheme == "socks5" || t.Scheme == "http") && t.Port > 0 && t.Port <= 65535
}

type aegisAutopilotState struct {
	mu             sync.Mutex
	gen            uint64
	endpointRev    uint64
	gearbox        *aegis.Gearbox
	enabled        bool
	running        bool
	reloadInFlight bool
	shiftInFlight  bool
	pendingRestart bool
	cancel         context.CancelFunc
	done           chan struct{}
	sessionCtx     context.Context
	sessionCancel  context.CancelFunc
	profileID      string
	profileURI     string
	proxy          aegisProxyTransport
	cfg            aegis.Config
	lastWave       aegis.WaveType
	lastProbeAt    time.Time
	lastRTTMs      int
	autoShifts     int
	events         []AegisAutopilotEvent
	probeFn        AegisAutopilotProbeFunc
	minInterval    time.Duration
	maxInterval    time.Duration
	maxDwellCap    time.Duration
	probeURL       string
	networkType    string
}

func (s *CoreService) ensureAegisAutopilot() *aegisAutopilotState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.aegisAP == nil {
		s.aegisAP = &aegisAutopilotState{
			enabled:     true,
			lastWave:    aegis.WaveNone,
			minInterval: 90 * time.Second,
			maxInterval: 240 * time.Second,
			maxDwellCap: 5 * time.Second,
			probeURL:    "",
			networkType: "wifi",
		}
	}
	return s.aegisAP
}

// SetAegisAutopilotHooks allows tests to inject deterministic live tunnel probes and fast intervals
// without exposing func parameters to Wails bindings.
func SetAegisAutopilotHooks(s *CoreService, probeFn AegisAutopilotProbeFunc, minInterval, maxInterval, maxDwell time.Duration) {
	ap := s.ensureAegisAutopilot()
	ap.mu.Lock()
	defer ap.mu.Unlock()
	ap.probeFn = probeFn
	if minInterval > 0 {
		ap.minInterval = minInterval
	}
	if maxInterval >= minInterval && maxInterval > 0 {
		ap.maxInterval = maxInterval
	}
	if maxDwell >= 0 {
		ap.maxDwellCap = maxDwell
	}
}

// GetAegisAutopilotStatus returns the live Wave Detector autopilot status and recent shift history.
func (s *CoreService) GetAegisAutopilotStatus() AegisAutopilotStatus {
	ap := s.ensureAegisAutopilot()
	s.mu.Lock()
	s.ensureAegisLocked()
	gb := s.aegisGearbox
	cfg := s.aegisCfg
	s.mu.Unlock()

	ap.mu.Lock()
	defer ap.mu.Unlock()
	events := append([]AegisAutopilotEvent(nil), ap.events...)
	lastAt := ""
	if !ap.lastProbeAt.IsZero() {
		lastAt = ap.lastProbeAt.UTC().Format(time.RFC3339)
	}
	activeGear := string(cfg.ActiveGear)
	sni := cfg.SNI
	if gb != nil {
		activeGear = string(gb.ActiveGear())
		sni = gb.CurrentSNIDonor()
	}
	return AegisAutopilotStatus{
		Enabled:        ap.enabled,
		Running:        ap.running,
		Mode:           cfg.Mode,
		ActiveGear:     activeGear,
		SNIDonor:       sni,
		LastWave:       string(ap.lastWave),
		LastProbeAt:    lastAt,
		LastRTTMs:      ap.lastRTTMs,
		AutoShiftCount: ap.autoShifts,
		RecentEvents:   events,
	}
}

// SetAegisAutopilotEnabled enables or disables the background live Wave Detector autopilot.
func (s *CoreService) SetAegisAutopilotEnabled(enabled bool) AegisAutopilotStatus {
	ap := s.ensureAegisAutopilot()
	if !enabled {
		// M2 fix: atomically update enabled=false and detach ONLY the worker owned by this disable call
		// so a concurrent SetAegisAutopilotEnabled(true) cannot have its newly started worker killed!
		s.mu.Lock()
		ap.mu.Lock()
		ap.enabled = false
		ap.pendingRestart = false
		ap.gen++
		ap.endpointRev++
		cancel := ap.cancel
		done := ap.done
		ap.cancel = nil
		ap.done = nil
		ap.running = false
		ap.mu.Unlock()
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if done != nil {
			select {
			case <-done:
			case <-time.After(1500 * time.Millisecond):
			}
		}
		return s.GetAegisAutopilotStatus()
	}

	s.mu.RLock()
	ap.mu.Lock()
	ap.enabled = true
	reloadBusy := ap.reloadInFlight
	if reloadBusy {
		// M2 fix: remember restart intent so worker is started automatically once the in-flight reload settles!
		ap.pendingRestart = true
	}
	ap.mu.Unlock()
	var prof *Profile
	var tr aegisProxyTransport
	if !reloadBusy && s.engine != nil && s.engine.Status().State == state.StateConnected {
		activeID := s.activeProfileID
		for i := range s.profiles {
			if s.profiles[i].ID == activeID {
				cp := s.profiles[i]
				prof = &cp
				break
			}
		}
		tr = s.resolveActiveLocalProxyTransportLocked()
	}
	s.mu.RUnlock()

	if prof != nil && isAegisProfile(*prof) {
		s.startAegisAutopilot(*prof, tr)
	}
	return s.GetAegisAutopilotStatus()
}

// TriggerAegisAutopilotProbeNow runs one immediate live wave probe against the active tunnel
// and executes automatic gear shift if a TSPU/GFW wave is detected.
// Fail-closed: binds manual probe context to the tunnel session lifecycle and forbids unrestricted OS dialing.
func (s *CoreService) TriggerAegisAutopilotProbeNow() (aegis.ShiftDecision, error) {
	if s.engine == nil || s.engine.Status().State != state.StateConnected {
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: туннель не подключен")
	}
	ap := s.ensureAegisAutopilot()

	// Lock order everywhere: s.mu -> ap.mu (strictly acyclic!)
	s.mu.Lock()
	s.ensureAegisLocked()
	activeID := strings.TrimSpace(s.runningProfileID)
	if activeID == "" {
		activeID = strings.TrimSpace(s.activeProfileID)
	}
	tr := s.resolveActiveLocalProxyTransportLocked()
	var activeProf *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == activeID {
			cp := s.profiles[i]
			activeProf = &cp
			break
		}
	}
	if activeProf == nil || !isAegisProfile(*activeProf) {
		s.mu.Unlock()
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: активная локация не использует протокол VALTIS-Aegis")
	}
	cfg, perr := aegis.ParseURI(activeProf.RawURI)
	if perr != nil || cfg.Server == "" {
		s.mu.Unlock()
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: не удалось разобрать конфигурацию активной VALTIS-Aegis локации")
	}
	ap.mu.Lock()
	if ap.reloadInFlight || ap.shiftInFlight {
		ap.mu.Unlock()
		s.mu.Unlock()
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: выполняется переключение передачи, повторите через секунду")
	}
	if ap.probeFn == nil && !tr.Valid() {
		ap.mu.Unlock()
		s.mu.Unlock()
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: локальный прокси SOCKS5/HTTP недоступен (прямой выход через ОС запрещен)")
	}
	if ap.gearbox == nil || ap.gearbox != s.aegisGearbox || ap.profileID != activeProf.ID || ap.profileURI != activeProf.RawURI {
		// Construct a fresh verified gearbox bound strictly to activeProf (fail-closed on error!)
		freshGB, gerr := aegis.NewGearbox(cfg)
		if gerr != nil {
			ap.mu.Unlock()
			s.mu.Unlock()
			return aegis.ShiftDecision{}, fmt.Errorf("aegis autopilot: ошибка инициализации gearbox: %w", gerr)
		}
		freshGB.Start(true)
		if !s.isSubIPLockedLocked(activeProf.SubID) {
			s.aegisCfg = cfg
		}
		s.aegisGearbox = freshGB
		ap.gearbox = freshGB
		ap.profileID = activeProf.ID
		ap.profileURI = activeProf.RawURI
		ap.proxy = tr
		ap.cfg = cfg
	}
	if ap.sessionCtx == nil || ap.sessionCtx.Err() != nil {
		ap.sessionCtx, ap.sessionCancel = context.WithCancel(context.Background())
	}
	probeCtx := ap.sessionCtx
	curGen := ap.gen
	curRev := ap.endpointRev
	curGB := ap.gearbox
	ap.mu.Unlock()
	s.mu.Unlock()

	dec := s.runAegisAutopilotCycle(probeCtx, activeProf.ID, activeProf.RawURI, cfg, tr, curGen, curRev, curGB)
	return dec, nil
}

func isAegisProfile(p Profile) bool {
	return strings.EqualFold(p.Protocol, aegis.TypeName) || strings.EqualFold(p.Protocol, aegis.TypeAlias)
}

// resolveActiveLocalProxyTransportLocked returns ONLY a confirmed active loopback SOCKS5 or HTTP proxy
// (with configured tunnel credentials if any). Pure TUN without a loopback proxy returns an invalid
// transport so live probing fails closed and can NEVER escape over the ordinary OS route during teardown.
func (s *CoreService) resolveActiveLocalProxyTransportLocked() aegisProxyTransport {
	if s.tunnelEng != nil {
		st := s.tunnelEng.Status()
		if !st.Active {
			return aegisProxyTransport{}
		}
		tcfg := s.tunnelEng.Config()
		user := strings.TrimSpace(tcfg.Username)
		pass := tcfg.Password
		if p, ok := st.ActivePorts["socks5"]; ok && p > 0 && p <= 65535 {
			return aegisProxyTransport{Scheme: "socks5", Port: p, Username: user, Password: pass}
		}
		if p, ok := st.ActivePorts["http"]; ok && p > 0 && p <= 65535 {
			return aegisProxyTransport{Scheme: "http", Port: p, Username: user, Password: pass}
		}
		return aegisProxyTransport{}
	}
	// Without a tunnel engine, allow only explicit connected non-TUN loopback proxy port (for unit tests); never allow direct OS dial!
	if s.engine != nil && s.engine.Status().State == state.StateConnected && !strings.EqualFold(s.settings.Mode, "tun") && s.settings.MixedPort > 0 && s.settings.MixedPort <= 65535 {
		return aegisProxyTransport{Scheme: "socks5", Port: s.settings.MixedPort}
	}
	return aegisProxyTransport{}
}

// profileURIMatchesLocked checks under s.mu that profID is the authoritative active profile AND its stored RawURI matches expectedURI.
func (s *CoreService) profileURIMatchesLocked(profID, expectedURI string) bool {
	if profID == "" || s.activeProfileID == "" || s.activeProfileID != profID {
		return false
	}
	for i := range s.profiles {
		if s.profiles[i].ID == profID {
			return s.profiles[i].RawURI == expectedURI
		}
	}
	return false
}

// stopAegisAutopilotIfProfileOwned cancels the autopilot worker ONLY if BOTH profID AND expectedURI match
// the authoritative active profile (M1 fix: even a stale invalid startup for the SAME ID with an older URI
// cannot cancel a newer valid worker!).
func (s *CoreService) stopAegisAutopilotIfProfileOwned(profID, expectedURI string) {
	if profID == "" {
		return
	}
	ap := s.ensureAegisAutopilot()
	s.mu.Lock()
	ap.mu.Lock()
	owned := s.profileURIMatchesLocked(profID, expectedURI) || (s.activeProfileID == "" && ap.profileID == profID && ap.profileURI == expectedURI)
	if !owned {
		ap.mu.Unlock()
		s.mu.Unlock()
		return
	}
	ap.gen++
	ap.endpointRev++
	ap.profileID = ""
	ap.profileURI = ""
	ap.proxy = aegisProxyTransport{}
	ap.cfg = aegis.Config{}
	ap.gearbox = nil
	ap.pendingRestart = false
	cancel := ap.cancel
	done := ap.done
	sessCancel := ap.sessionCancel
	ap.cancel = nil
	ap.done = nil
	ap.sessionCtx = nil
	ap.sessionCancel = nil
	ap.running = false
	ap.mu.Unlock()
	s.mu.Unlock()
	if sessCancel != nil {
		sessCancel()
	}
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

// startAegisAutopilot starts the jittered background Wave Detector loop when a VALTIS-Aegis profile is connected.
func (s *CoreService) startAegisAutopilot(prof Profile, tr aegisProxyTransport) {
	if !isAegisProfile(prof) {
		s.stopAegisAutopilotIfProfileOwned(prof.ID, prof.RawURI)
		return
	}
	ap := s.ensureAegisAutopilot()
	// Fail-closed if profile URI or Gearbox construction fails (never substitute previous global Aegis config,
	// and never cancel another profile's or newer URI's authoritative worker!)
	parsedCfg, err := aegis.ParseURI(prof.RawURI)
	if err != nil || parsedCfg.Server == "" {
		s.stopAegisAutopilotIfProfileOwned(prof.ID, prof.RawURI)
		return
	}
	newGB, gerr := aegis.NewGearbox(parsedCfg)
	if gerr != nil {
		s.stopAegisAutopilotIfProfileOwned(prof.ID, prof.RawURI)
		return
	}
	newGB.Start(true)

	// Validate authoritative active profile, exact RawURI, and no in-flight reload BEFORE reserving counters or cancelling any worker!
	s.mu.Lock()
	ap.mu.Lock()
	if ap.reloadInFlight || !s.profileURIMatchesLocked(prof.ID, prof.RawURI) {
		ap.mu.Unlock()
		s.mu.Unlock()
		return
	}
	ap.gen++
	ap.endpointRev++
	reservedGen := ap.gen
	reservedRev := ap.endpointRev
	prevCancel := ap.cancel
	prevDone := ap.done
	prevSessCancel := ap.sessionCancel
	ap.cancel = nil
	ap.done = nil
	ap.sessionCtx = nil
	ap.sessionCancel = nil
	ap.running = false
	ap.mu.Unlock()
	s.mu.Unlock()

	if prevSessCancel != nil {
		prevSessCancel()
	}
	if prevCancel != nil {
		prevCancel()
		if prevDone != nil {
			select {
			case <-prevDone:
			case <-time.After(1500 * time.Millisecond):
			}
		}
	}

	// Atomically publish new gearbox + generation + endpointRev under s.mu -> ap.mu with exact active-profile & URI match!
	s.mu.Lock()
	s.ensureAegisLocked()
	ap.mu.Lock()
	if ap.gen != reservedGen || ap.endpointRev != reservedRev || ap.reloadInFlight || !s.profileURIMatchesLocked(prof.ID, prof.RawURI) {
		ap.mu.Unlock()
		s.mu.Unlock()
		return
	}
	// M3 fix: cancel any sessionCtx created by a concurrent manual probe between reservation and publication!
	interveningSessCancel := ap.sessionCancel
	sessCtx, sessCancel := context.WithCancel(context.Background())
	// Security (10m1): NEVER copy a hide-server-ip=1 subscription profile's server IP/keys into global s.aegisCfg!
	if !s.isSubIPLockedLocked(prof.SubID) {
		s.aegisCfg = parsedCfg
	}
	s.aegisGearbox = newGB
	ap.gearbox = newGB
	ap.profileID = prof.ID
	ap.profileURI = prof.RawURI
	ap.proxy = tr
	ap.cfg = parsedCfg
	ap.sessionCtx = sessCtx
	ap.sessionCancel = sessCancel
	ap.pendingRestart = false
	if !ap.enabled || (ap.probeFn == nil && !tr.Valid()) {
		ap.mu.Unlock()
		s.mu.Unlock()
		if interveningSessCancel != nil {
			interveningSessCancel()
		}
		return
	}
	ctx, cancel := context.WithCancel(sessCtx)
	done := make(chan struct{})
	myGen := reservedGen
	ap.cancel = cancel
	ap.done = done
	ap.running = true
	seed := parsedCfg.Seed
	if seed == 0 || seed == 42 {
		// Live sessions use CSPRNG seed so clients never share a fleet-wide identical probe schedule!
		seed = aegis.CryptoRandSeed()
	}
	ap.mu.Unlock()
	s.mu.Unlock()
	if interveningSessCancel != nil {
		interveningSessCancel()
	}

	go s.aegisAutopilotLoop(ctx, done, seed, myGen)
}

func (s *CoreService) updateAegisAutopilotEndpoint(prof Profile, tr aegisProxyTransport) {
	ap := s.ensureAegisAutopilot()
	parsedCfg, err := aegis.ParseURI(prof.RawURI)
	if err != nil {
		return
	}
	s.mu.Lock()
	ap.mu.Lock()
	// Refuse cross-profile endpoint updates unless gearbox/profile already belong to the same authoritative profile!
	if s.activeProfileID == "" || s.activeProfileID != prof.ID || ap.profileID != prof.ID || ap.gearbox == nil || ap.gearbox != s.aegisGearbox {
		ap.mu.Unlock()
		s.mu.Unlock()
		return
	}
	ap.endpointRev++
	ap.profileURI = prof.RawURI
	ap.proxy = tr
	ap.cfg = parsedCfg
	ap.mu.Unlock()
	s.mu.Unlock()
}

func (s *CoreService) stopAegisAutopilot() {
	s.mu.RLock()
	ap := s.aegisAP
	s.mu.RUnlock()
	if ap == nil {
		return
	}
	ap.mu.Lock()
	ap.gen++
	ap.endpointRev++
	ap.profileID = ""
	ap.profileURI = ""
	ap.proxy = aegisProxyTransport{}
	ap.cfg = aegis.Config{}
	ap.gearbox = nil
	ap.pendingRestart = false
	cancel := ap.cancel
	done := ap.done
	sessCancel := ap.sessionCancel
	ap.cancel = nil
	ap.done = nil
	ap.sessionCtx = nil
	ap.sessionCancel = nil
	ap.running = false
	ap.mu.Unlock()
	if sessCancel != nil {
		sessCancel()
	}
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func (s *CoreService) aegisAutopilotLoop(ctx context.Context, done chan struct{}, seed int64, myGen uint64) {
	defer func() {
		// M11 fix: always clear ap.running on worker exit when this generation is still current!
		ap := s.ensureAegisAutopilot()
		ap.mu.Lock()
		if ap.gen == myGen {
			ap.running = false
			ap.cancel = nil
			ap.done = nil
		}
		ap.mu.Unlock()
		close(done)
	}()
	rng := rand.New(rand.NewSource(seed ^ 0x5A17))

	for {
		ap := s.ensureAegisAutopilot()
		ap.mu.Lock()
		minI := ap.minInterval
		maxI := ap.maxInterval
		ap.mu.Unlock()
		if minI <= 0 {
			minI = 14 * time.Second
		}
		if maxI <= minI {
			maxI = minI + 15*time.Second
		}
		// Deterministic non-fixed jittered interval (Invariant #4: ZERO fixed heartbeats!)
		span := int64(maxI - minI)
		wait := minI + time.Duration(rng.Int63n(span+1))

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		if s.engine == nil {
			return
		}
		curSt := s.engine.Status().State
		if curSt == state.StateConnecting {
			// Hot-reload in progress: do not permanently kill autopilot loop (10m5)!
			continue
		}
		if curSt != state.StateConnected {
			return
		}

		ap.mu.Lock()
		if !ap.enabled || ap.gen != myGen {
			ap.mu.Unlock()
			return
		}
		profID := ap.profileID
		profURI := ap.profileURI
		cfg := ap.cfg
		tr := ap.proxy
		myRev := ap.endpointRev
		myGB := ap.gearbox
		hasHook := ap.probeFn != nil
		ap.mu.Unlock()

		if !hasHook && !tr.Valid() {
			continue
		}
		_ = s.runAegisAutopilotCycle(ctx, profID, profURI, cfg, tr, myGen, myRev, myGB)
	}
}

func (s *CoreService) runAegisAutopilotCycle(ctx context.Context, profID, expectedURI string, cfg aegis.Config, tr aegisProxyTransport, myGen, myRev uint64, myGB *aegis.Gearbox) aegis.ShiftDecision {
	ap := s.ensureAegisAutopilot()
	ap.mu.Lock()
	probeFn := ap.probeFn
	probeURL := ap.probeURL
	dwellCap := ap.maxDwellCap
	netType := ap.networkType
	ap.mu.Unlock()

	var sample aegis.TelemetrySample
	if probeFn != nil {
		sample = probeFn(ctx, cfg, tr.Port)
	} else {
		var ok bool
		sample, ok = liveAegisTunnelProbe(ctx, tr, probeURL)
		if !ok {
			// M5 fix: never feed nonexistent or locally-failed probes into Gearbox.Observe() or record lastProbeAt!
			return aegis.ShiftDecision{}
		}
	}
	if sample.NetworkType == "" {
		sample.NetworkType = netType
	}

	// M4 fix: serialize shift cycles atomically under s.mu -> ap.mu using ap.shiftInFlight so concurrent
	// manual + background cycles can NEVER interleave Observe() or overwrite pendingGear during dwell!
	s.mu.Lock()
	s.ensureAegisLocked()
	ap.mu.Lock()
	if ctx.Err() != nil || ap.shiftInFlight || ap.reloadInFlight || ap.gen != myGen || ap.endpointRev != myRev || myGB == nil || ap.gearbox != myGB || s.aegisGearbox != myGB || s.activeProfileID != profID || ap.profileID != profID {
		ap.mu.Unlock()
		s.mu.Unlock()
		return aegis.ShiftDecision{}
	}
	if myGB.State() == aegis.StateIdle {
		myGB.Start(true)
	}
	dec := myGB.Observe(sample)
	ap.lastProbeAt = time.Now().UTC()
	ap.lastWave = dec.Wave
	ap.lastRTTMs = sample.RTTMs
	var targetGear aegis.GearID
	if dec.State == aegis.StateShifting {
		ap.shiftInFlight = true
		// M5 fix: resolve fallback gear and sync Gearbox.pendingGear immediately while holding locks!
		targetGear = pickConfiguredAegisGear(cfg, dec.FromGear, dec.ToGear)
		myGB.SetPendingGear(targetGear)
	}
	ap.mu.Unlock()
	s.mu.Unlock()

	if dec.State != aegis.StateShifting {
		if dec.Wave != aegis.WaveNone {
			s.appendAutopilotEvent(AegisAutopilotEvent{
				Timestamp: time.Now().UTC().Format(time.RFC3339),
				Wave:      string(dec.Wave),
				FromGear:  string(dec.FromGear),
				ToGear:    string(dec.ToGear),
				SNIDonor:  dec.SNIDonor,
				Switched:  false,
				Reason:    dec.Reason,
			})
		}
		return dec
	}
	defer func() {
		ap.mu.Lock()
		ap.shiftInFlight = false
		ap.mu.Unlock()
	}()

	// Helper: atomically roll back StateShifting on the owned gearbox if shift cannot complete.
	rollbackShiftIfOwned := func() {
		s.mu.Lock()
		ap.mu.Lock()
		owned := ap.gen == myGen && ap.endpointRev == myRev && ap.gearbox == myGB && s.aegisGearbox == myGB && myGB != nil && s.activeProfileID == profID
		if owned {
			_ = myGB.CommitShift(false, sample.NetworkType)
		}
		ap.mu.Unlock()
		s.mu.Unlock()
	}

	dwell := dec.Dwell
	if dwellCap > 0 && dwell > dwellCap {
		dwell = dwellCap
	}
	if dwellCap == 0 && probeFn != nil {
		dwell = 0
	}
	if dwell > 0 {
		t := time.NewTimer(dwell)
		select {
		case <-ctx.Done():
			t.Stop()
			rollbackShiftIfOwned()
			return dec
		case <-t.C:
		}
	}

	// Mutate active profile + global Aegis config to targetGear + rotated SNI and hot-reload tunnel.
	// Always roll back gearbox StateShifting on validation/encoding/parsing error!
	nextCfg := cfg
	nextCfg.ActiveGear = targetGear
	if dec.SNIDonor != "" {
		nextCfg.SNI = dec.SNIDonor
	}
	if nerr := nextCfg.NormalizeAndValidate(); nerr != nil {
		rollbackShiftIfOwned()
		return dec
	}
	nextURI, uerr := aegis.EncodeURI(nextCfg)
	if uerr != nil {
		rollbackShiftIfOwned()
		return dec
	}
	nextProf, perr := parseAegisURI(nextURI)
	if perr != nil {
		rollbackShiftIfOwned()
		return dec
	}

	ap.mu.Lock()
	stale := ctx.Err() != nil || ap.gen != myGen || ap.endpointRev != myRev
	ap.mu.Unlock()
	if stale {
		rollbackShiftIfOwned()
		return dec
	}

	postRev, reloadErr := s.reloadActiveProfileFenced(ctx, profID, expectedURI, myGen, myRev, myGB, nextCfg, nextURI, nextProf)
	if errors.Is(reloadErr, context.Canceled) {
		rollbackShiftIfOwned()
		return dec
	}

	s.mu.Lock()
	ap.mu.Lock()
	owned := ap.gen == myGen && ap.endpointRev == postRev && ap.gearbox == myGB && s.aegisGearbox == myGB && myGB != nil && s.activeProfileID == profID
	if !owned {
		ap.mu.Unlock()
		s.mu.Unlock()
		return dec
	}
	committed := myGB.CommitShift(reloadErr == nil, sample.NetworkType)
	if reloadErr == nil {
		committed.ToGear = targetGear
		committed.Switched = targetGear != dec.FromGear
		subProtected := false
		for _, pr := range s.profiles {
			if pr.ID == profID {
				expLocked, _ := s.isSubExportLockedLocked(pr.SubID)
				subProtected = s.isSubIPLockedLocked(pr.SubID) || expLocked
				break
			}
		}
		if !subProtected {
			s.aegisCfg.ActiveGear = targetGear
		}
		s.saveToDiskLocked()
		ap.cfg = nextCfg
		ap.profileURI = nextURI
		if targetGear != dec.FromGear {
			ap.autoShifts++
		}
	}
	// Atomically record event under the same ap.mu lock as autoShifts++ so status readers
	// never observe an incremented AutoShiftCount before its matching RecentEvents entry!
	ev := AegisAutopilotEvent{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Wave:      string(dec.Wave),
		FromGear:  string(dec.FromGear),
		ToGear:    string(targetGear),
		SNIDonor:  dec.SNIDonor,
		Switched:  reloadErr == nil && targetGear != dec.FromGear,
		Reason:    committed.Reason,
	}
	if reloadErr != nil {
		ev.Reason = fmt.Sprintf("переход %s -> %s не удался: %v", dec.FromGear, targetGear, reloadErr)
	}
	ap.events = append([]AegisAutopilotEvent{ev}, ap.events...)
	if len(ap.events) > 20 {
		ap.events = ap.events[:20]
	}
	ap.mu.Unlock()
	s.mu.Unlock()

	if reloadErr == nil && targetGear != dec.FromGear {
		msg := fmt.Sprintf("Авто-обход волны (%s): %s -> %s (SNI: %s)", dec.Wave, dec.FromGear, targetGear, dec.SNIDonor)
		s.engine.AppendLog("INFO", "[AEGIS-AUTOPILOT] "+msg)
		s.NotifyUser("info", "VALTIS-Aegis автопилот", msg)
	}
	return committed
}

// reloadActiveProfileFenced acquires connectMu, validates gen + endpointRev + gearbox + expectedURI under s.mu -> ap.mu,
// uses an atomic CAS state machine (0=pending -> 1=committing | 2=cancelled) so cancellation and commitment
// are 100% mutually exclusive, updates Address/Port alongside RawURI/Outbound (H3 fix), returns the authoritative
// post-reload endpointRev, rolls back safely on failure, and honors pendingRestart (M2 fix).
func (s *CoreService) reloadActiveProfileFenced(ctx context.Context, profID, expectedURI string, myGen, myRev uint64, myGB *aegis.Gearbox, nextCfg aegis.Config, nextURI string, nextProf Profile) (uint64, error) {
	type reloadOutcome struct {
		postRev uint64
		err     error
	}
	var commitState atomic.Int32 // 0=pending, 1=committing, 2=cancelled
	doneCh := make(chan reloadOutcome, 1)
	go func() {
		s.connectMu.Lock()
		defer s.connectMu.Unlock()

		if s.engine == nil || s.engine.Status().State != state.StateConnected {
			doneCh <- reloadOutcome{err: context.Canceled}
			return
		}
		ap := s.ensureAegisAutopilot()

		// Lock order strictly s.mu -> ap.mu!
		// M7 fix: verify exact original RawURI before staging so concurrent profile replacement is never overwritten!
		s.mu.Lock()
		ap.mu.Lock()
		stale := ctx.Err() != nil || ap.gen != myGen || ap.endpointRev != myRev || ap.gearbox != myGB || s.aegisGearbox != myGB || myGB == nil || s.activeProfileID != profID
		idx := -1
		if !stale {
			for i := range s.profiles {
				if s.profiles[i].ID == profID && isAegisProfile(s.profiles[i]) && (expectedURI == "" || s.profiles[i].RawURI == expectedURI) {
					idx = i
					break
				}
			}
		}
		if stale || idx < 0 || !commitState.CompareAndSwap(0, 1) {
			ap.mu.Unlock()
			s.mu.Unlock()
			doneCh <- reloadOutcome{err: context.Canceled}
			return
		}
		prevCfg := s.aegisCfg
		prevURI := s.profiles[idx].RawURI
		prevOutbound := s.profiles[idx].Outbound
		prevAddr := s.profiles[idx].Address
		prevPort := s.profiles[idx].Port
		expLocked, _ := s.isSubExportLockedLocked(s.profiles[idx].SubID)
		subProtected := s.isSubIPLockedLocked(s.profiles[idx].SubID) || expLocked
		// M3 fix: mark reloadInFlight so concurrent startup/manual probe cannot consume the uncommitted staged URI!
		ap.reloadInFlight = true
		// Never copy credentials/IPs from a protected subscription profile into global s.aegisCfg!
		if !subProtected {
			s.aegisCfg = nextCfg
		}
		s.profiles[idx].RawURI = nextURI
		s.profiles[idx].Outbound = nextProf.Outbound
		// H3 fix: update Address & Port to match the new gear (e.g. CDN / RU-Bridge) so Windows Kill Switch & Xray bypass stay accurate!
		if nextProf.Address != "" {
			s.profiles[idx].Address = nextProf.Address
		}
		if nextProf.Port > 0 {
			s.profiles[idx].Port = nextProf.Port
		}
		ap.mu.Unlock()
		s.mu.Unlock()

		_, err := s.startProfileLocked(profID, true)
		var restartProf *Profile
		var restartTr aegisProxyTransport
		s.mu.Lock()
		ap.mu.Lock()
		ap.reloadInFlight = false
		// On failed reload, perform profile-specific CAS rollback whenever our staged nextURI is still installed
		// (even if autopilot was disabled mid-reload!), and validate exact expected post-reload revision (+1) on success!
		if err != nil {
			for i := range s.profiles {
				if s.profiles[i].ID == profID && s.profiles[i].RawURI == nextURI {
					s.profiles[i].RawURI = prevURI
					s.profiles[i].Outbound = prevOutbound
					s.profiles[i].Address = prevAddr
					s.profiles[i].Port = prevPort
					if !subProtected {
						s.aegisCfg = prevCfg
					}
					s.saveToDiskLocked()
					break
				}
			}
		}
		// M2 fix: if user re-enabled autopilot while this reload was in flight, schedule restart with authoritative profile!
		if ap.pendingRestart && ap.enabled && !ap.running && s.engine != nil && s.engine.Status().State == state.StateConnected {
			ap.pendingRestart = false
			for i := range s.profiles {
				if s.profiles[i].ID == s.activeProfileID && isAegisProfile(s.profiles[i]) {
					cp := s.profiles[i]
					restartProf = &cp
					restartTr = s.resolveActiveLocalProxyTransportLocked()
					break
				}
			}
		}
		if err != nil {
			postRev := ap.endpointRev
			ap.mu.Unlock()
			s.mu.Unlock()
			if restartProf != nil {
				go s.startAegisAutopilot(*restartProf, restartTr)
			}
			doneCh <- reloadOutcome{postRev: postRev, err: err}
			return
		}
		stillOwned := ap.gen == myGen && ap.endpointRev == myRev+1 && ap.gearbox == myGB && s.aegisGearbox == myGB && s.activeProfileID == profID
		postRev := ap.endpointRev
		if stillOwned {
			s.saveToDiskLocked()
		}
		ap.mu.Unlock()
		s.mu.Unlock()
		if restartProf != nil {
			go s.startAegisAutopilot(*restartProf, restartTr)
		}
		if !stillOwned {
			doneCh <- reloadOutcome{postRev: postRev, err: context.Canceled}
			return
		}
		doneCh <- reloadOutcome{postRev: postRev, err: nil}
	}()

	select {
	case out := <-doneCh:
		return out.postRev, out.err
	case <-ctx.Done():
		if commitState.CompareAndSwap(0, 2) {
			return myRev, context.Canceled
		}
		out := <-doneCh
		return out.postRev, out.err
	}
}

func (s *CoreService) appendAutopilotEvent(ev AegisAutopilotEvent) {
	ap := s.ensureAegisAutopilot()
	ap.mu.Lock()
	defer ap.mu.Unlock()
	ap.events = append([]AegisAutopilotEvent{ev}, ap.events...)
	if len(ap.events) > 20 {
		ap.events = ap.events[:20]
	}
}

func isGearConfigured(cfg aegis.Config, g aegis.GearID) bool {
	switch g {
	case aegis.GearXHTTPCDN:
		return strings.TrimSpace(cfg.CDNDomain) != "" || strings.TrimSpace(cfg.CDNAddress) != ""
	case aegis.GearRUBridge:
		return strings.TrimSpace(cfg.BridgeAddress) != ""
	default:
		return strings.TrimSpace(cfg.Server) != ""
	}
}

func pickConfiguredAegisGear(cfg aegis.Config, current, desired aegis.GearID) aegis.GearID {
	if isGearConfigured(cfg, desired) {
		return desired
	}
	order := cfg.GearOrder
	if len(order) == 0 {
		order = aegis.DefaultGearOrder
	}
	for _, cand := range order {
		if cand != current && isGearConfigured(cfg, cand) {
			return cand
		}
	}
	return current
}

// liveAegisTunnelProbe executes a variable-size (>24 KB) transfer probe strictly through an active
// loopback proxy (SOCKS5 or HTTP, with tunnel auth credentials when configured).
// Direct OS dialing is strictly forbidden (H1 fail-closed). Returns (sample, true) ONLY when a real
// probe executed through the loopback proxy without local proxy misconfiguration or auth failure (M4/M5).
func liveAegisTunnelProbe(ctx context.Context, transport aegisProxyTransport, probeURL string) (aegis.TelemetrySample, bool) {
	if !transport.Valid() {
		return aegis.TelemetrySample{}, false
	}
	// Vary payload size (26..44 KB) across rotated HTTPS endpoints to prevent fixed 32 KB ML beacon signature
	sz := 26624 + int(aegis.CryptoRandSeed()%18432)
	if strings.TrimSpace(probeURL) == "" {
		endpoints := []string{
			fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", sz),
			"https://www.gstatic.com/generate_204",
			"https://cp.cloudflare.com/generate_204",
		}
		probeURL = endpoints[int(aegis.CryptoRandSeed()%int64(len(endpoints)))]
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var tr *http.Transport
	var localProxyErr atomic.Bool
	switch transport.Scheme {
	case "socks5":
		var auth *proxy.Auth
		if transport.Username != "" {
			auth = &proxy.Auth{User: transport.Username, Password: transport.Password}
		}
		dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", transport.Port), auth, &net.Dialer{Timeout: 3 * time.Second})
		if err != nil {
			return aegis.TelemetrySample{}, false
		}
		tr = &http.Transport{
			DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
				if cd, ok := dialer.(proxy.ContextDialer); ok {
					return cd.DialContext(dctx, network, addr)
				}
				return dialer.Dial(network, addr)
			},
			DisableKeepAlives: true,
		}
	case "http":
		proxyURL := &url.URL{
			Scheme: "http",
			Host:   fmt.Sprintf("127.0.0.1:%d", transport.Port),
		}
		if transport.Username != "" {
			proxyURL.User = url.UserPassword(transport.Username, transport.Password)
		}
		tr = &http.Transport{
			Proxy:       http.ProxyURL(proxyURL),
			DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			// M8 fix: classify HTTP CONNECT 407 by exact status code rather than English reason phrase text!
			OnProxyConnectResponse: func(_ context.Context, _ *url.URL, _ *http.Request, connectRes *http.Response) error {
				if connectRes != nil && connectRes.StatusCode == http.StatusProxyAuthRequired {
					localProxyErr.Store(true)
				}
				return nil
			},
			DisableKeepAlives: true,
		}
	default:
		return aegis.TelemetrySample{}, false
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return aegis.TelemetrySample{}, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil || localProxyErr.Load() {
			return aegis.TelemetrySample{}, false
		}
		msg := strings.ToLower(err.Error())
		// Never treat a local loopback proxy refusal or local proxy authentication error as a remote TSPU block!
		if (strings.Contains(msg, "127.0.0.1") && strings.Contains(msg, "refused")) ||
			strings.Contains(msg, "proxy authentication") ||
			strings.Contains(msg, "username/password authentication failed") ||
			strings.Contains(msg, "no acceptable authentication methods") {
			return aegis.TelemetrySample{}, false
		}
		switch {
		case strings.Contains(msg, "tls") || strings.Contains(msg, "reset") || strings.Contains(msg, "eof"):
			return aegis.TelemetrySample{TLSHandshakeReset: true}, true
		case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
			return aegis.TelemetrySample{SYNTimeout: true}, true
		default:
			return aegis.TelemetrySample{LossRatio: 0.5}, true
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusProxyAuthRequired {
		return aegis.TelemetrySample{}, false
	}

	limit := int64(sz + 4096)
	n, rerr := io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
	elapsed := time.Since(start)
	rttMs := int(elapsed.Milliseconds())
	if rttMs < 1 {
		rttMs = 1
	}

	if rerr != nil {
		if ctx.Err() != nil {
			return aegis.TelemetrySample{}, false
		}
		if n >= 10*1024 && n <= 32*1024 {
			return aegis.TelemetrySample{StalledBytes: n, RTTMs: rttMs}, true
		}
		return aegis.TelemetrySample{TLSHandshakeReset: true, RTTMs: rttMs}, true
	}
	if n >= 10*1024 && n < 24*1024 && resp.ContentLength >= 26*1024 {
		return aegis.TelemetrySample{StalledBytes: n, RTTMs: rttMs}, true
	}
	if elapsed > 4*time.Second && n >= 16*1024 {
		return aegis.TelemetrySample{LongFlowThrottled: true, RTTMs: rttMs}, true
	}
	return aegis.TelemetrySample{RTTMs: rttMs}, true
}
