package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/probe"
	"valtis-next/backend/protocols/registry"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

// ProbeProgress reports live batch-probe progress for the UI progress bar.
type ProbeProgress struct {
	BatchID     uint64   `json:"batchId,omitempty"`
	RunToken    string   `json:"runToken,omitempty"`
	Running     bool     `json:"running"`
	Done        int      `json:"done"`
	Total       int      `json:"total"`
	CurrentName string   `json:"currentName"`
	TUNActive   bool     `json:"tunActive,omitempty"`
	TUNAdapters []string `json:"tunAdapters,omitempty"`
}

func (s *CoreService) ensureProbeEngine() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.probeOrch == nil {
		cfg := probe.DefaultSettings()
		if s.loadedProbeSettings != nil {
			cfg = *s.loadedProbeSettings
		}
		cfg.Seed = s.settings.Seed
		s.probeOrch = probe.NewOrchestrator(cfg)
	}
	if s.quickPinger == nil {
		s.quickPinger = probe.NewQuickPinger(
			probe.DefaultQuickConcurrency,
			probe.DefaultQuickTimeout,
			probe.DefaultQuickCacheTTL,
		)
	}
	if s.urlTestCache == nil {
		s.urlTestCache = probe.NewQuickTTLCache(probe.DefaultQuickCacheTTL)
	}
	if s.fullProber == nil {
		s.fullProber = probe.NewFullProber(
			probe.DefaultFullLayerTimeout,
			probe.DefaultFullProbes,
			s.settings.Seed,
		)
	}
	if s.fullCancels == nil {
		s.fullCancels = make(map[string]context.CancelFunc)
	}
	if s.probeMon == nil {
		s.probeMon = probe.NewHealthMonitor(
			s.probeOrch,
			func() []probe.TargetSpec {
				s.mu.RLock()
				profs := append([]Profile(nil), s.profiles...)
				s.mu.RUnlock()
				out := make([]probe.TargetSpec, 0, len(profs))
				for _, p := range profs {
					out = append(out, profileToProbeTarget(p, s.protoRegistry))
				}
				return out
			},
			func(ev probe.HealthTransitionEvent) {
				s.mu.Lock()
				s.probeEvents = append(s.probeEvents, ev)
				if len(s.probeEvents) > 50 {
					s.probeEvents = s.probeEvents[len(s.probeEvents)-50:]
				}
				s.mu.Unlock()
				if s.engine != nil {
					s.engine.AppendLog("WARN", fmt.Sprintf("Health degrade [%s]: %s -> %s (%s)", ev.LocationID, ev.FromHealth, ev.ToHealth, ev.Reason))
				}
				go s.handleActiveDegradation(ev)
			},
		)
	}
}

func (s *CoreService) emitProbeEvent(name string, payload any) {
	s.mu.RLock()
	fn := s.eventEmit
	s.mu.RUnlock()
	if fn != nil {
		fn(name, payload)
	}
}

func (s *CoreService) applyQuickLatency(qr probe.QuickResult) {
	if qr.Status == probe.QuickStatusUnknown {
		return
	}
	s.mu.Lock()
	for i := range s.profiles {
		if s.profiles[i].ID == qr.LocationID {
			if qr.Status == probe.QuickStatusOK && qr.LatencyMs > 0 {
				s.profiles[i].LatencyMs = qr.LatencyMs
			} else if qr.Status == probe.QuickStatusTimeout || qr.Status == probe.QuickStatusError {
				s.profiles[i].LatencyMs = -1
			}
			break
		}
	}
	s.mu.Unlock()
}

// GetPingModeCatalog returns all 8 supported ping and availability modes with honest explanations and Top-5 badges.
func (s *CoreService) GetPingModeCatalog() []probe.PingModeInfo {
	return probe.PingModeCatalog()
}

// GetPingOrderCatalog returns all selectable batch ping execution orders (default: top_down).
func (s *CoreService) GetPingOrderCatalog() []probe.PingOrderInfo {
	return probe.PingOrderCatalog()
}

// GetPingLoadCatalog returns all selectable batch ping load/concurrency profiles (default, blocks, medium, all_at_once).
func (s *CoreService) GetPingLoadCatalog() []probe.PingLoadInfo {
	return probe.PingLoadCatalog()
}

// GetSpikeActionCatalog returns all selectable ping spike handling policies with (i) explanations.
func (s *CoreService) GetSpikeActionCatalog() []probe.SpikeActionInfo {
	return probe.SpikeActionCatalog()
}

// GetProbeSettings returns active probe configuration.
func (s *CoreService) GetProbeSettings() probe.Settings {
	s.ensureProbeEngine()
	return s.probeOrch.Settings()
}

// UpdateProbeSettings saves updated probe settings (mode, order, custom Cloudflare URL, interval, layers bitmask, auto-disable)
// and persists them atomically to DPAPI storage.
func (s *CoreService) UpdateProbeSettings(cfg probe.Settings) probe.Settings {
	s.ensureProbeEngine()
	if s.providerMgr != nil {
		if pcfg := s.providerMgr.ActiveConfig(); pcfg != nil {
			allowICMP := true
			if len(pcfg.AllowedPingTypes) > 0 {
				allowICMP = false
				for _, t := range pcfg.AllowedPingTypes {
					if strings.EqualFold(t, "icmp") {
						allowICMP = true
						break
					}
				}
			}
			cfg = cfg.ApplyProviderOverride(pcfg.PingEndpoint, allowICMP)
		}
	}
	prev := s.probeOrch.Settings()
	updated := s.probeOrch.UpdateSettings(cfg)
	if prev.QuickPingMode != updated.QuickPingMode ||
		prev.CustomPingURL != updated.CustomPingURL ||
		prev.ProviderEndpoint != updated.ProviderEndpoint ||
		prev.PingOrder != updated.PingOrder ||
		prev.SpikeAction != updated.SpikeAction ||
		prev.SpikeDeltaMs != updated.SpikeDeltaMs ||
		prev.SpikeRatio != updated.SpikeRatio {
		s.urlTestCache.Clear()
		s.quickPinger.InvalidateAll()
		s.probeOrch.InvalidateAll()
	}
	s.mu.Lock()
	cp := updated
	s.loadedProbeSettings = &cp
	s.saveToDiskLocked()
	s.mu.Unlock()
	return updated
}

func (s *CoreService) resolveProviderPingEndpoint() string {
	if s.providerMgr != nil {
		if pcfg := s.providerMgr.ActiveConfig(); pcfg != nil {
			if ep := strings.TrimSpace(pcfg.PingEndpoint); ep != "" {
				return ep
			}
		}
	}
	if s.probeOrch != nil {
		if ep := strings.TrimSpace(s.probeOrch.Settings().ProviderEndpoint); ep != "" {
			return ep
		}
	}
	return ""
}

// StartQuickPingAll launches a non-blocking, cancellable batch ping using the user's persisted
// QuickPingMode (default: cloudflare_204) and PingOrder (default: top_down).
func (s *CoreService) StartQuickPingAll(force bool) ProbeProgress {
	s.ensureProbeEngine()
	return s.StartQuickPingWithMode(string(s.probeOrch.Settings().QuickPingMode), force, "")
}

// StartQuickPingWithMode launches a non-blocking, cancellable batch ping or availability check
// across ALL profiles using the specified mode and correlated client runToken.
func (s *CoreService) StartQuickPingWithMode(modeRaw string, force bool, runToken string) ProbeProgress {
	return s.startQuickPingScoped("", modeRaw, force, runToken)
}

// StartQuickPingForSubscription launches a non-blocking, cancellable batch ping strictly for ONE subscription
// (pass "__manual__" for manual/non-subscription keys), triggered by the per-key ping button.
func (s *CoreService) StartQuickPingForSubscription(subID, modeRaw string, force bool, runToken string) ProbeProgress {
	return s.startQuickPingScoped(strings.TrimSpace(subID), modeRaw, force, runToken)
}

func (s *CoreService) startQuickPingScoped(subID, modeRaw string, force bool, runToken string) ProbeProgress {
	s.ensureProbeEngine()
	pSettings := s.probeOrch.Settings()
	mode := probe.NormalizeQuickPingMode(modeRaw)
	if strings.TrimSpace(modeRaw) == "" {
		mode = pSettings.QuickPingMode
	}
	order := pSettings.PingOrder
	loadMode := pSettings.PingLoadMode
	customURL := pSettings.CustomPingURL
	s.mu.Lock()
	if s.quickCancel != nil {
		s.quickCancel()
		s.quickCancel = nil
	}
	s.quickBatchSeq++
	batchID := s.quickBatchSeq
	token := strings.TrimSpace(runToken)
	if token == "" {
		token = fmt.Sprintf("b-%d", batchID)
	}
	var profs []Profile
	if subID == "" {
		profs = append([]Profile(nil), s.profiles...)
	} else if subID == "__manual__" {
		knownSubs := make(map[string]bool, len(s.subscriptions))
		for _, sub := range s.subscriptions {
			knownSubs[sub.ID] = true
		}
		for _, p := range s.profiles {
			if p.SubID == "" || !knownSubs[p.SubID] {
				profs = append(profs, p)
			}
		}
	} else {
		for _, p := range s.profiles {
			if p.SubID == subID {
				profs = append(profs, p)
			}
		}
	}
	lockedSubIDs := make(map[string]bool)
	for _, sub := range s.subscriptions {
		if sub.HideServerIP {
			lockedSubIDs[sub.ID] = true
		}
	}
	lockedIPs := make(map[string]bool)
	for _, p := range profs {
		if p.SubID != "" && lockedSubIDs[p.SubID] {
			lockedIPs[p.ID] = true
		}
	}
	subPingModes, subPingEndpoints, subPingLocked := s.collectSubPingOverridesLocked()
	// Only reuse recent (<=30m) live baselines produced by the EXACT same QuickPingMode
	// so switching modes (e.g. TCP 25ms -> CF Trace 140ms) never causes false ping spikes.
	prevLatencies := make(map[string]int, len(profs))
	if s.probeOrch != nil {
		nowBaseline := time.Now()
		for id, pr := range s.probeOrch.AllResults() {
			if pr.LatencyMs > 0 &&
				!pr.AvailabilityOnly &&
				pr.QuickMode == string(mode) &&
				pr.CacheSource != probe.CacheSourceBench &&
				(pr.QuickStatus == probe.QuickStatusOK || pr.QuickStatus == probe.QuickStatusDegraded) &&
				!pr.Timestamp.IsZero() && nowBaseline.Sub(pr.Timestamp) <= 30*time.Minute {
				prevLatencies[id] = pr.LatencyMs
			}
		}
	}
	reg := s.protoRegistry
	seed := s.settings.Seed
	if len(profs) == 0 {
		s.probeProg = ProbeProgress{BatchID: batchID, RunToken: token, Running: false, Done: 0, Total: 0}
		s.mu.Unlock()
		return ProbeProgress{BatchID: batchID, RunToken: token}
	}
	if force {
		s.quickPinger.InvalidateAll()
		s.urlTestCache.Clear()
		s.probeOrch.InvalidateAll()
	}
	activeTUNs := tunnel.DetectActiveExternalTUNAdapters()
	tunActive := len(activeTUNs) > 0
	ctx, cancel := context.WithCancel(context.Background())
	s.quickCancel = cancel
	total := len(profs)
	s.probeProg = ProbeProgress{
		BatchID:     batchID,
		RunToken:    token,
		Running:     true,
		Done:        0,
		Total:       total,
		TUNActive:   tunActive,
		TUNAdapters: activeTUNs,
	}
	s.mu.Unlock()
	providerEP := s.resolveProviderPingEndpoint()
	if tunActive {
		s.NotifyUser("warning", "Активен внешний TUN", fmt.Sprintf("Обнаружен %s: замеры пинга могут отличаться от прямого канала.", strings.Join(activeTUNs, ", ")))
	}

	var realProfs []Profile
	var fallbackTargets []probe.TargetSpec
	for _, p := range profs {
		if shouldUseRealURLTest(p) || mode == probe.QuickModeTCPOnly || mode == probe.QuickModeProtoHandshake {
			realProfs = append(realProfs, p)
		} else {
			fallbackTargets = append(fallbackTargets, profileToProbeTarget(p, reg))
		}
	}

	go func() {
		startedAt := time.Now()
		var doneMu sync.Mutex
		done := 0
		okCount := 0

		handleResult := func(qr probe.QuickResult) {
			// Check batch generation BEFORE mutating orchestrator/profile state so superseded runs never overwrite newer results!
			s.mu.RLock()
			if s.quickBatchSeq != batchID {
				s.mu.RUnlock()
				return
			}
			s.mu.RUnlock()

			_ = s.probeOrch.RecordQuickResult(qr)
			s.applyQuickLatency(qr)
			isOK := (qr.Status == probe.QuickStatusOK || qr.Status == probe.QuickStatusDegraded) && qr.LatencyMs >= 0
			if s.diagStats != nil && qr.Status != probe.QuickStatusUnknown {
				s.diagStats.RecordLatency(qr.LatencyMs, isOK)
			}
			if s.workingCache != nil && isOK {
				s.workingCache.MarkWorked("default", qr.LocationID)
			}
			doneMu.Lock()
			done++
			if isOK {
				okCount++
			}
			curDone := done
			doneMu.Unlock()

			s.mu.Lock()
			staleBatch := s.quickBatchSeq != batchID
			if !staleBatch {
				s.probeProg = ProbeProgress{
					BatchID:     batchID,
					RunToken:    token,
					Running:     curDone < total && ctx.Err() == nil,
					Done:        curDone,
					Total:       total,
					CurrentName: qr.Name,
					TUNActive:   tunActive,
					TUNAdapters: activeTUNs,
				}
			}
			s.mu.Unlock()
			if staleBatch {
				return
			}

			layer := qr.Method
			if layer == "" {
				layer = probe.LayerTCP
			}
			qrCopy := qr
			if s.isProfileIPLocked(qr.LocationID) {
				qrCopy.Target = ""
				qrCopy.ExitIP = ""
				qrCopy.CloudflareColo = ""
			}
			s.emitProbeEvent(probe.EventProbePartial, probe.ProbePartialEvent{
				BatchID:     batchID,
				RunToken:    token,
				LocationID:  qr.LocationID,
				Name:        qr.Name,
				Mode:        probe.ModeQuick,
				Layer:       layer,
				QuickResult: &qrCopy,
				Done:        curDone,
				Total:       total,
				Timestamp:   time.Now(),
			})
		}

		// 1. Real per-protocol ping or fast availability check in configured PingOrder (default top-down)
		if len(realProfs) > 0 {
			ownVPNActive := s.engine != nil && s.engine.Status().State == state.StateConnected
			timeout := DefaultURLTestTimeout
			if ownVPNActive || tunActive {
				timeout = ActiveVPNURLTestTimeout
			}
			probesPerNode := DefaultURLTestProbes
			retries := DefaultURLTestRetries
			if mode == probe.QuickModeAvailability {
				timeout = AvailabilityFastTimeout
				if ownVPNActive || tunActive {
					timeout = 2600 * time.Millisecond
				}
				probesPerNode = 1
				retries = 0
			}
			RunRealProxyURLTestBatchWithOpts(ctx, realProfs, URLTestOptions{
				Concurrency:      DefaultURLTestConcurrency,
				Timeout:          timeout,
				Probes:           probesPerNode,
				Retries:          retries,
				ProviderEndpoint: providerEP,
				CustomPingURL:    customURL,
				QuickMode:        mode,
				PingOrder:        order,
				LoadMode:         loadMode,
				Seed:             seed,
				Registry:         reg,
				Cache:            s.urlTestCache,
				Force:            force,
				OwnVPNActive:     ownVPNActive,
				LockedIPs:        lockedIPs,
				SubPingModes:     subPingModes,
				SubPingEndpoints: subPingEndpoints,
				SubPingLocked:    subPingLocked,
				PrevLatencies:    prevLatencies,
				SpikeSettings:    pSettings,
			}, handleResult)
		}
		// 2. TCP fallback for loopback/local test entries
		if len(fallbackTargets) > 0 {
			for qr := range s.quickPinger.PingAll(ctx, fallbackTargets, force) {
				handleResult(qr)
			}
		}

		cancelled := ctx.Err() != nil
		doneMu.Lock()
		finalDone := done
		finalOK := okCount
		doneMu.Unlock()
		if !cancelled && total > 0 && finalOK == 0 {
			s.NotifyUser("warning", "Локации не ответили", fmt.Sprintf("Ни один из %d узлов не прошел проверку (%s). Проверьте сеть или отключите другой VPN.", total, mode))
		}
		s.mu.Lock()
		isCurrentBatch := s.quickBatchSeq == batchID
		if isCurrentBatch {
			s.probeProg = ProbeProgress{
				BatchID:     batchID,
				RunToken:    token,
				Running:     false,
				Done:        finalDone,
				Total:       total,
				TUNActive:   tunActive,
				TUNAdapters: activeTUNs,
			}
			s.quickCancel = nil
		}
		s.mu.Unlock()
		if !isCurrentBatch {
			return
		}
		s.triggerTrayRefresh()

		if cancelled {
			s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
				BatchID:   batchID,
				RunToken:  token,
				Mode:      probe.ModeQuick,
				Timestamp: time.Now(),
			})
			return
		}
		s.emitProbeEvent(probe.EventProbeComplete, probe.ProbeCompleteEvent{
			BatchID:   batchID,
			RunToken:  token,
			Mode:      probe.ModeQuick,
			Done:      finalDone,
			Total:     total,
			ElapsedMs: time.Since(startedAt).Milliseconds(),
			Timestamp: time.Now(),
		})
	}()

	return ProbeProgress{Running: true, Done: 0, Total: total, TUNActive: tunActive, TUNAdapters: activeTUNs}
}

// CancelQuickPing cancels any active Quick ping immediately (< 100ms); unfinished locations remain unknown.
func (s *CoreService) CancelQuickPing() bool {
	s.mu.Lock()
	cancel := s.quickCancel
	s.quickCancel = nil
	s.probeProg.Running = false
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
			Mode:      probe.ModeQuick,
			Timestamp: time.Now(),
		})
		return true
	}
	return false
}

// StartFullProbe launches a non-blocking, cancellable streaming Full probe for one location:
// TCP -> TLS -> Protocol -> optional ICMP (never runs Data probe automatically).
// Manual user actions bypass rate limit; 60s cache is used unless force=true.
func (s *CoreService) StartFullProbe(profileID string, force bool) error {
	s.ensureProbeEngine()
	s.mu.Lock()
	var target *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == profileID {
			cp := s.profiles[i]
			target = &cp
			break
		}
	}
	if target == nil {
		s.mu.Unlock()
		return errors.New("probe: profile not found")
	}
	if prevCancel, exists := s.fullCancels[profileID]; exists && prevCancel != nil {
		prevCancel()
	}
	if force {
		s.quickPinger.InvalidateAll()
	}
	ctx, cancel := context.WithCancel(context.Background())
	// Track unique cancel ownership via closure identity pointer so an older finished goroutine
	// NEVER deletes a newer FullProbe cancel entry for the same profileID!
	var ownCancel context.CancelFunc
	ownCancel = cancel
	s.fullCancels[profileID] = ownCancel
	reg := s.protoRegistry
	includeICMP := s.probeOrch.Settings().HasLayer(probe.LayerBitICMP)
	s.mu.Unlock()

	spec := profileToProbeTarget(*target, reg)
	totalSteps := 3
	if includeICMP {
		totalSteps = 4
	}

	go func() {
		startedAt := time.Now()
		collected := make([]probe.LayerResult, 0, totalSteps)
		step := 0

		for lr := range s.fullProber.ProbeStream(ctx, spec, includeICMP, force) {
			if ctx.Err() != nil {
				break
			}
			step++
			collected = append(collected, lr)
			lrCopy := lr
			s.emitProbeEvent(probe.EventProbePartial, probe.ProbePartialEvent{
				LocationID:  spec.LocationID,
				Name:        spec.Name,
				Mode:        probe.ModeFull,
				Layer:       lr.Layer,
				Step:        step,
				TotalSteps:  totalSteps,
				LayerResult: &lrCopy,
				Timestamp:   time.Now(),
			})
		}

		cancelled := ctx.Err() != nil
		s.mu.Lock()
		if cur, ok := s.fullCancels[profileID]; ok && fmt.Sprintf("%p", cur) == fmt.Sprintf("%p", ownCancel) {
			delete(s.fullCancels, profileID)
		}
		s.mu.Unlock()

		if cancelled {
			s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
				LocationID: profileID,
				Mode:       probe.ModeFull,
				Timestamp:  time.Now(),
			})
			return
		}

		res := s.probeOrch.RecordFullLayers(spec, collected)
		s.mu.Lock()
		for i := range s.profiles {
			if s.profiles[i].ID == profileID {
				if res.ProtocolWorking && res.LatencyMs > 0 {
					s.profiles[i].LatencyMs = res.LatencyMs
				} else if res.Health == probe.HealthRed {
					s.profiles[i].LatencyMs = -1
				}
				break
			}
		}
		s.mu.Unlock()

		resCopy := res
		s.emitProbeEvent(probe.EventProbeComplete, probe.ProbeCompleteEvent{
			LocationID:  profileID,
			Mode:        probe.ModeFull,
			FinalHealth: res.Health,
			Result:      &resCopy,
			ElapsedMs:   time.Since(startedAt).Milliseconds(),
			Timestamp:   time.Now(),
		})
	}()

	return nil
}

// CancelFullProbe cancels an in-flight Full probe for one location (< 100ms).
func (s *CoreService) CancelFullProbe(profileID string) bool {
	s.mu.Lock()
	cancel, ok := s.fullCancels[profileID]
	if ok {
		delete(s.fullCancels, profileID)
	}
	s.mu.Unlock()
	if ok && cancel != nil {
		cancel()
		s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
			LocationID: profileID,
			Mode:       probe.ModeFull,
			Timestamp:  time.Now(),
		})
		return true
	}
	return false
}

// CancelAllProbes cancels both Quick ping and all in-flight Full probes immediately.
func (s *CoreService) CancelAllProbes() bool {
	any := s.CancelQuickPing()
	s.mu.Lock()
	ids := make([]string, 0, len(s.fullCancels))
	for id := range s.fullCancels {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		if s.CancelFullProbe(id) {
			any = true
		}
	}
	return any
}

// RunSpeedTest performs an explicit on-demand 100 KB download speed test for one location.
// NEVER triggered automatically by Quick ping or Full probe.
func (s *CoreService) RunSpeedTest(profileID string) (probe.LayerResult, error) {
	s.ensureProbeEngine()
	s.mu.RLock()
	var target *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == profileID {
			cp := s.profiles[i]
			target = &cp
			break
		}
	}
	reg := s.protoRegistry
	cfg := s.probeOrch.Settings()
	s.mu.RUnlock()
	if target == nil {
		return probe.LayerResult{}, errors.New("probe: profile not found")
	}

	spec := profileToProbeTarget(*target, reg)
	endpoint := cfg.ProviderEndpoint
	if spec.DataURL != "" {
		endpoint = spec.DataURL
	}
	startedAt := time.Now()
	dataRes := probe.RunSpeedTest(context.Background(), cfg.DataProbeKB, endpoint, probe.DefaultSpeedTestTimeout, nil)
	if s.diagStats != nil && dataRes.Success {
		s.diagStats.RecordSpeed(dataRes.ThroughputMbps)
	}
	merged := s.probeOrch.MergeDataLayer(spec, dataRes)

	lrCopy := dataRes
	s.emitProbeEvent(probe.EventProbePartial, probe.ProbePartialEvent{
		LocationID:  profileID,
		Name:        spec.Name,
		Mode:        probe.ModeSpeed,
		Layer:       probe.LayerData,
		LayerResult: &lrCopy,
		Timestamp:   time.Now(),
	})
	mCopy := merged
	s.emitProbeEvent(probe.EventProbeComplete, probe.ProbeCompleteEvent{
		LocationID:  profileID,
		Mode:        probe.ModeSpeed,
		FinalHealth: merged.Health,
		Result:      &mCopy,
		ElapsedMs:   time.Since(startedAt).Milliseconds(),
		Timestamp:   time.Now(),
	})
	return dataRes, nil
}

// ProbeLocation runs a synchronous Full probe for one location (used by legacy callers / tests).
func (s *CoreService) ProbeLocation(profileID string, bypassCache bool) (probe.ProbeResult, error) {
	s.ensureProbeEngine()
	s.mu.RLock()
	var target *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == profileID {
			cp := s.profiles[i]
			target = &cp
			break
		}
	}
	reg := s.protoRegistry
	includeICMP := s.probeOrch.Settings().HasLayer(probe.LayerBitICMP)
	s.mu.RUnlock()

	if target == nil {
		return probe.ProbeResult{}, errors.New("probe: profile not found")
	}

	spec := profileToProbeTarget(*target, reg)
	collected := make([]probe.LayerResult, 0, 4)
	for lr := range s.fullProber.ProbeStream(context.Background(), spec, includeICMP, bypassCache) {
		collected = append(collected, lr)
	}
	res := s.probeOrch.RecordFullLayers(spec, collected)

	s.mu.Lock()
	for i := range s.profiles {
		if s.profiles[i].ID == profileID {
			if res.ProtocolWorking && res.LatencyMs > 0 {
				s.profiles[i].LatencyMs = res.LatencyMs
			} else if res.Health == probe.HealthRed {
				s.profiles[i].LatencyMs = -1
			}
			break
		}
	}
	s.mu.Unlock()
	return res, nil
}

// ProbeAllLocations executes fast parallel Quick pings across all saved locations and returns updated ProbeResults.
func (s *CoreService) ProbeAllLocations(bypassCache bool) []probe.ProbeResult {
	s.ensureProbeEngine()
	s.mu.RLock()
	profs := append([]Profile(nil), s.profiles...)
	reg := s.protoRegistry
	s.mu.RUnlock()

	targets := make([]probe.TargetSpec, 0, len(profs))
	for _, p := range profs {
		targets = append(targets, profileToProbeTarget(p, reg))
	}

	s.mu.Lock()
	s.probeProg = ProbeProgress{Running: true, Done: 0, Total: len(targets)}
	s.mu.Unlock()

	results := make([]probe.ProbeResult, 0, len(targets))
	done := 0
	for qr := range s.quickPinger.PingAll(context.Background(), targets, bypassCache) {
		r := s.probeOrch.RecordQuickResult(qr)
		s.applyQuickLatency(qr)
		results = append(results, r)
		done++
		s.mu.Lock()
		s.probeProg = ProbeProgress{Running: done < len(targets), Done: done, Total: len(targets), CurrentName: qr.Name}
		s.mu.Unlock()
	}

	s.mu.Lock()
	s.probeProg = ProbeProgress{Running: false, Done: len(targets), Total: len(targets)}
	s.mu.Unlock()
	return results
}

func (s *CoreService) isProfileIPLocked(profileID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.profiles {
		if p.ID == profileID {
			return s.isSubIPLockedLocked(p.SubID)
		}
	}
	return false
}

// GetAllProbeResults returns all cached ProbeResults keyed by Profile ID, redacting Target IPs
// for any subscription whose owner enforced hide-server-ip.
func (s *CoreService) GetAllProbeResults() map[string]probe.ProbeResult {
	s.ensureProbeEngine()
	raw := s.probeOrch.AllResults()
	out := make(map[string]probe.ProbeResult, len(raw))
	for id, pr := range raw {
		if s.isProfileIPLocked(id) {
			pr.Target = ""
			pr.ExitIP = ""
			pr.CloudflareColo = ""
		}
		out[id] = pr
	}
	return out
}

// InvalidateProbeCache clears quick/urltest/full/orchestrator probe caches and physical NIC cache
// (called on network change, subscription reload, or manual Force refresh).
func (s *CoreService) InvalidateProbeCache() {
	s.ensureProbeEngine()
	s.quickPinger.InvalidateAll()
	if s.urlTestCache != nil {
		s.urlTestCache.Clear()
	}
	s.fullProber.InvalidateAll()
	s.probeOrch.InvalidateAll()
}

// GetProbeDebugLogs returns recent structured probe diagnostic lines (also logged to %TEMP%/valtis-probe.log).
func (s *CoreService) GetProbeDebugLogs() []string {
	return probe.RecentDebugLogs()
}

// GetProbeProgress returns real-time batch probe progress for the UI progress bar.
func (s *CoreService) GetProbeProgress() ProbeProgress {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.probeProg
}

// GetProbeEvents returns recent GREEN -> YELLOW/RED health transition events.
func (s *CoreService) GetProbeEvents() []probe.HealthTransitionEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]probe.HealthTransitionEvent(nil), s.probeEvents...)
}

// StartHealthMonitor begins the jittered background health monitor (zero fixed-interval ticker).
func (s *CoreService) StartHealthMonitor() {
	s.ensureProbeEngine()
	s.probeMon.Start(context.Background())
}

// StopHealthMonitor stops the background health monitor cleanly.
func (s *CoreService) StopHealthMonitor() {
	s.CancelAllProbes()
	if s.probeMon != nil {
		s.probeMon.Stop()
	}
}

func profileToProbeTarget(p Profile, reg *registry.Registry) probe.TargetSpec {
	spec := probe.TargetSpec{
		LocationID: p.ID,
		Name:       p.Name,
		Protocol:   p.Protocol,
		Address:    p.Address,
		Port:       p.Port,
		RawURI:     p.RawURI,
	}

	if p.Outbound != nil {
		if tlsMap, ok := p.Outbound["tls"].(map[string]any); ok {
			if sni, _ := tlsMap["server_name"].(string); sni != "" {
				spec.SNI = sni
			}
		}
		if donors, ok := p.Outbound["sni_donors"].([]string); ok && len(donors) > 0 && spec.SNI == "" {
			spec.SNI = donors[0]
		}
		if pk, _ := p.Outbound["public_key"].(string); pk != "" {
			spec.PublicKey = pk
		} else if pk, _ := p.Outbound["server_public_key"].(string); pk != "" {
			spec.PublicKey = pk
		}
		if psk, _ := p.Outbound["psk"].(string); psk != "" {
			spec.PSK = psk
		}
	}
	if spec.SNI == "" && p.RawURI != "" {
		if u, err := url.Parse(p.RawURI); err == nil {
			if sni := strings.TrimSpace(u.Query().Get("sni")); sni != "" {
				spec.SNI = sni
			}
		}
	}
	if reg != nil {
		for _, cs := range reg.List() {
			if strings.EqualFold(cs.Name, p.Protocol) {
				cp := cs
				spec.CustomSpec = &cp
				break
			}
		}
	}
	return spec
}
