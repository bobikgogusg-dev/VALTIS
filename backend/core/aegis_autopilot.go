package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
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

type aegisAutopilotState struct {
	mu           sync.Mutex
	gen          uint64
	endpointRev  uint64
	gearbox      *aegis.Gearbox
	enabled      bool
	running      bool
	cancel       context.CancelFunc
	done         chan struct{}
	profileID    string
	proxyPort    int
	cfg          aegis.Config
	lastWave     aegis.WaveType
	lastProbeAt  time.Time
	lastRTTMs    int
	autoShifts   int
	events       []AegisAutopilotEvent
	probeFn      AegisAutopilotProbeFunc
	minInterval  time.Duration
	maxInterval  time.Duration
	maxDwellCap  time.Duration
	probeURL     string
	networkType  string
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
	ap.mu.Lock()
	ap.enabled = enabled
	ap.mu.Unlock()
	if !enabled {
		s.stopAegisAutopilot()
	} else if s.engine != nil && s.engine.Status().State == state.StateConnected {
		s.mu.RLock()
		activeID := s.activeProfileID
		var prof *Profile
		for i := range s.profiles {
			if s.profiles[i].ID == activeID {
				cp := s.profiles[i]
				prof = &cp
				break
			}
		}
		port := s.resolveActiveLocalProxyPortLocked()
		s.mu.RUnlock()
		if prof != nil && isAegisProfile(*prof) {
			s.startAegisAutopilot(*prof, port)
		}
	}
	return s.GetAegisAutopilotStatus()
}

// TriggerAegisAutopilotProbeNow runs one immediate live wave probe against the active tunnel
// and executes automatic gear shift if a TSPU/GFW wave is detected.
// xhigh #2 fix: ALWAYS validates the authoritative active Aegis profile and resolves its live proxy transport!
func (s *CoreService) TriggerAegisAutopilotProbeNow() (aegis.ShiftDecision, error) {
	if s.engine == nil || s.engine.Status().State != state.StateConnected {
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: туннель не подключен")
	}
	ap := s.ensureAegisAutopilot()

	// Lock order everywhere: s.mu -> ap.mu (strictly acyclic!)
	s.mu.Lock()
	s.ensureAegisLocked()
	activeID := s.activeProfileID
	port := s.resolveActiveLocalProxyPortLocked()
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
	if port == 0 {
		s.mu.Unlock()
		return aegis.ShiftDecision{}, errors.New("aegis autopilot: активный транспорт SOCKS5/TUN недоступен для пробы (прямой выход запрещен)")
	}
	ap.mu.Lock()
	if ap.gearbox == nil || ap.gearbox != s.aegisGearbox || ap.profileID != activeProf.ID {
		// xhigh R6 #2 fix: construct a fresh verified gearbox bound strictly to activeProf (fail-closed on error!)
		freshGB, gerr := aegis.NewGearbox(cfg)
		if gerr != nil {
			ap.mu.Unlock()
			s.mu.Unlock()
			return aegis.ShiftDecision{}, fmt.Errorf("aegis autopilot: ошибка инициализации gearbox: %w", gerr)
		}
		freshGB.Start(true)
		s.aegisGearbox = freshGB
		ap.gearbox = freshGB
		ap.profileID = activeProf.ID
		ap.proxyPort = port
		ap.cfg = cfg
	}
	curGen := ap.gen
	curRev := ap.endpointRev
	curGB := ap.gearbox
	ap.mu.Unlock()
	s.mu.Unlock()

	dec := s.runAegisAutopilotCycle(context.Background(), activeProf.ID, cfg, port, curGen, curRev, curGB)
	return dec, nil
}

func isAegisProfile(p Profile) bool {
	return strings.EqualFold(p.Protocol, aegis.TypeName) || strings.EqualFold(p.Protocol, aegis.TypeAlias)
}

// resolveActiveLocalProxyPortLocked returns ONLY a confirmed active loopback SOCKS5 port (>0),
// or -1 ONLY when tunnelEng confirms pure TUN is actively running (NEVER returns -1 when tunnelEng == nil!).
func (s *CoreService) resolveActiveLocalProxyPortLocked() int {
	if s.tunnelEng != nil {
		st := s.tunnelEng.Status()
		if !st.Active {
			return 0
		}
		if p, ok := st.ActivePorts["socks5"]; ok && p > 0 {
			return p
		}
		if st.ActiveMode == "tun" {
			return -1
		}
		return 0
	}
	// Without a tunnel engine, allow only explicit connected non-TUN loopback proxy port (for unit tests); never allow direct OS dial (-1)!
	if s.engine != nil && s.engine.Status().State == state.StateConnected && !strings.EqualFold(s.settings.Mode, "tun") && s.settings.MixedPort > 0 {
		return s.settings.MixedPort
	}
	return 0
}

// startAegisAutopilot starts the jittered background Wave Detector loop when a VALTIS-Aegis profile is connected.
func (s *CoreService) startAegisAutopilot(prof Profile, proxyPort int) {
	if !isAegisProfile(prof) {
		s.stopAegisAutopilot()
		return
	}
	ap := s.ensureAegisAutopilot()
	// Fail-closed if profile URI or Gearbox construction fails (never substitute previous global Aegis config!)
	parsedCfg, err := aegis.ParseURI(prof.RawURI)
	if err != nil || parsedCfg.Server == "" {
		s.stopAegisAutopilot()
		return
	}
	newGB, gerr := aegis.NewGearbox(parsedCfg)
	if gerr != nil {
		s.stopAegisAutopilot()
		return
	}
	newGB.Start(true)

	// xhigh R6 #3 fix: validate authoritative active profile under s.mu -> ap.mu BEFORE reserving counters or cancelling any worker!
	s.mu.Lock()
	ap.mu.Lock()
	if s.activeProfileID == "" || s.activeProfileID != prof.ID {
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
	ap.cancel = nil
	ap.done = nil
	ap.running = false
	ap.mu.Unlock()
	s.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
		if prevDone != nil {
			select {
			case <-prevDone:
			case <-time.After(1500 * time.Millisecond):
			}
		}
	}

	// Atomically publish new gearbox + generation + endpointRev under s.mu -> ap.mu with exact nonempty active-profile match!
	s.mu.Lock()
	s.ensureAegisLocked()
	ap.mu.Lock()
	if ap.gen != reservedGen || ap.endpointRev != reservedRev || s.activeProfileID == "" || s.activeProfileID != prof.ID {
		ap.mu.Unlock()
		s.mu.Unlock()
		return
	}
	s.aegisCfg = parsedCfg
	s.aegisGearbox = newGB
	ap.gearbox = newGB
	ap.profileID = prof.ID
	ap.proxyPort = proxyPort
	ap.cfg = parsedCfg
	if !ap.enabled {
		ap.mu.Unlock()
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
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

	go s.aegisAutopilotLoop(ctx, done, seed, myGen)
}

func (s *CoreService) updateAegisAutopilotEndpoint(prof Profile, proxyPort int) {
	ap := s.ensureAegisAutopilot()
	parsedCfg, err := aegis.ParseURI(prof.RawURI)
	if err != nil {
		return
	}
	s.mu.Lock()
	ap.mu.Lock()
	ap.endpointRev++
	ap.profileID = prof.ID
	ap.proxyPort = proxyPort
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
	ap.proxyPort = 0
	ap.cfg = aegis.Config{}
	ap.gearbox = nil
	cancel := ap.cancel
	done := ap.done
	ap.cancel = nil
	ap.done = nil
	ap.running = false
	ap.mu.Unlock()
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
	defer close(done)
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

		if s.engine == nil || s.engine.Status().State != state.StateConnected {
			return
		}

		ap.mu.Lock()
		if !ap.enabled || ap.gen != myGen {
			ap.mu.Unlock()
			return
		}
		profID := ap.profileID
		cfg := ap.cfg
		port := ap.proxyPort
		myRev := ap.endpointRev
		myGB := ap.gearbox
		ap.mu.Unlock()

		_ = s.runAegisAutopilotCycle(ctx, profID, cfg, port, myGen, myRev, myGB)
	}
}

func (s *CoreService) runAegisAutopilotCycle(ctx context.Context, profID string, cfg aegis.Config, proxyPort int, myGen, myRev uint64, myGB *aegis.Gearbox) aegis.ShiftDecision {
	ap := s.ensureAegisAutopilot()
	ap.mu.Lock()
	probeFn := ap.probeFn
	probeURL := ap.probeURL
	dwellCap := ap.maxDwellCap
	netType := ap.networkType
	ap.mu.Unlock()

	var sample aegis.TelemetrySample
	if probeFn != nil {
		sample = probeFn(ctx, cfg, proxyPort)
	} else {
		sample = liveAegisTunnelProbe(ctx, proxyPort, probeURL)
	}
	if sample.NetworkType == "" {
		sample.NetworkType = netType
	}

	// xhigh R6 #2/#5 fix: hold BOTH s.mu -> ap.mu through ownership verification (including activeProfileID) AND myGB.Observe()!
	s.mu.Lock()
	s.ensureAegisLocked()
	ap.mu.Lock()
	if ctx.Err() != nil || ap.gen != myGen || ap.endpointRev != myRev || myGB == nil || ap.gearbox != myGB || s.aegisGearbox != myGB || s.activeProfileID != profID || ap.profileID != profID {
		ap.mu.Unlock()
		s.mu.Unlock()
		return aegis.ShiftDecision{}
	}
	if myGB.State() == aegis.StateIdle {
		myGB.Start(true)
	}
	dec := myGB.Observe(sample)
	ap.mu.Unlock()
	s.mu.Unlock()

	ap.mu.Lock()
	ap.lastProbeAt = time.Now().UTC()
	ap.lastWave = dec.Wave
	ap.lastRTTMs = sample.RTTMs
	ap.mu.Unlock()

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

	// Ensure target gear has configured server parameters (skip blank CDN / RU-Bridge cleanly)
	targetGear := pickConfiguredAegisGear(cfg, dec.FromGear, dec.ToGear)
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
			return dec
		case <-t.C:
		}
	}

	// Mutate active profile + global Aegis config to targetGear + rotated SNI and hot-reload tunnel
	nextCfg := cfg
	nextCfg.ActiveGear = targetGear
	if dec.SNIDonor != "" {
		nextCfg.SNI = dec.SNIDonor
	}
	_ = nextCfg.NormalizeAndValidate()
	nextURI, uerr := aegis.EncodeURI(nextCfg)
	if uerr != nil {
		return dec
	}
	nextProf, perr := parseAegisURI(nextURI)
	if perr != nil {
		return dec
	}

	// xhigh #5 & #6 fix: hold BOTH s.mu -> ap.mu through ownership verification AND rollback/commit!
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

	ap.mu.Lock()
	stale := ctx.Err() != nil || ap.gen != myGen || ap.endpointRev != myRev
	ap.mu.Unlock()
	if stale {
		rollbackShiftIfOwned()
		return dec
	}

	postRev, reloadErr := s.reloadActiveProfileFenced(ctx, profID, myGen, myRev, myGB, nextCfg, nextURI, nextProf.Outbound)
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
		s.aegisCfg.ActiveGear = targetGear
		s.saveToDiskLocked()
		ap.cfg = nextCfg
		if targetGear != dec.FromGear {
			ap.autoShifts++
		}
	}
	ap.mu.Unlock()
	s.mu.Unlock()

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
	s.appendAutopilotEvent(ev)

	if reloadErr == nil && targetGear != dec.FromGear {
		msg := fmt.Sprintf("Авто-обход волны (%s): %s -> %s (SNI: %s)", dec.Wave, dec.FromGear, targetGear, dec.SNIDonor)
		s.engine.AppendLog("INFO", "[AEGIS-AUTOPILOT] "+msg)
		s.NotifyUser("info", "VALTIS-Aegis автопилот", msg)
	}
	return committed
}

// reloadActiveProfileFenced acquires connectMu, validates gen + endpointRev + gearbox under s.mu -> ap.mu,
// uses an atomic CAS state machine (0=pending -> 1=committing | 2=cancelled) so cancellation and commitment
// are 100% mutually exclusive, returns the authoritative post-reload endpointRev, and rolls back safely on failure.
func (s *CoreService) reloadActiveProfileFenced(ctx context.Context, profID string, myGen, myRev uint64, myGB *aegis.Gearbox, nextCfg aegis.Config, nextURI string, nextOutbound map[string]any) (uint64, error) {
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
		s.mu.Lock()
		ap.mu.Lock()
		stale := ctx.Err() != nil || ap.gen != myGen || ap.endpointRev != myRev || ap.gearbox != myGB || s.aegisGearbox != myGB || myGB == nil || s.activeProfileID != profID
		idx := -1
		if !stale {
			for i := range s.profiles {
				if s.profiles[i].ID == profID && isAegisProfile(s.profiles[i]) {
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
		s.aegisCfg = nextCfg
		s.profiles[idx].RawURI = nextURI
		s.profiles[idx].Outbound = nextOutbound
		ap.mu.Unlock()
		s.mu.Unlock()

		_, err := s.startProfileLocked(profID, true)
		s.mu.Lock()
		ap.mu.Lock()
		// xhigh R6 #4/#5 fix: on failed reload, perform profile-specific CAS rollback whenever our staged nextURI is still installed
		// (even if autopilot was disabled mid-reload!), and validate exact expected post-reload revision (+1) on success!
		if err != nil {
			for i := range s.profiles {
				if s.profiles[i].ID == profID && s.profiles[i].RawURI == nextURI {
					s.profiles[i].RawURI = prevURI
					s.profiles[i].Outbound = prevOutbound
					s.aegisCfg = prevCfg
					s.saveToDiskLocked()
					break
				}
			}
			postRev := ap.endpointRev
			ap.mu.Unlock()
			s.mu.Unlock()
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

// liveAegisTunnelProbe executes a variable-size (>24 KB) transfer probe through the active tunnel
// (either local SOCKS5 proxy when proxyPort > 0, OR native OS TUN when proxyPort == -1).
// Never treats local 127.0.0.1 connection refusal as remote TSPU WaveASNWhitelist!
func liveAegisTunnelProbe(ctx context.Context, proxyPort int, probeURL string) aegis.TelemetrySample {
	if proxyPort == 0 {
		return aegis.TelemetrySample{}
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
	if proxyPort > 0 {
		dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", proxyPort), nil, &net.Dialer{Timeout: 3 * time.Second})
		if err != nil {
			return aegis.TelemetrySample{}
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
	} else {
		// Pure TUN mode: dial cleanly through active OS TUN adapter
		tr = &http.Transport{
			DialContext:       (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			DisableKeepAlives: true,
		}
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return aegis.TelemetrySample{}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		msg := strings.ToLower(err.Error())
		// Never treat a local loopback proxy misconfiguration as a remote TSPU whitelist block!
		if proxyPort > 0 && strings.Contains(msg, "127.0.0.1") && strings.Contains(msg, "refused") {
			return aegis.TelemetrySample{}
		}
		switch {
		case strings.Contains(msg, "tls") || strings.Contains(msg, "reset") || strings.Contains(msg, "eof"):
			return aegis.TelemetrySample{TLSHandshakeReset: true}
		case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
			return aegis.TelemetrySample{SYNTimeout: true}
		default:
			return aegis.TelemetrySample{LossRatio: 0.5}
		}
	}
	defer resp.Body.Close()

	limit := int64(sz + 4096)
	n, rerr := io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
	elapsed := time.Since(start)
	rttMs := int(elapsed.Milliseconds())
	if rttMs < 1 {
		rttMs = 1
	}

	if rerr != nil {
		if n >= 10*1024 && n <= 32*1024 {
			return aegis.TelemetrySample{StalledBytes: n, RTTMs: rttMs}
		}
		return aegis.TelemetrySample{TLSHandshakeReset: true, RTTMs: rttMs}
	}
	if n >= 10*1024 && n < 24*1024 && resp.ContentLength >= 26*1024 {
		return aegis.TelemetrySample{StalledBytes: n, RTTMs: rttMs}
	}
	if elapsed > 4*time.Second && n >= 16*1024 {
		return aegis.TelemetrySample{LongFlowThrottled: true, RTTMs: rttMs}
	}
	return aegis.TelemetrySample{RTTMs: rttMs}
}
