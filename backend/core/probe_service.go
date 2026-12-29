package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/adapt"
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
			if qr.AvailabilityOnly {
				// Availability check confirms reachability without clobbering a prior accurate latency!
				if (qr.Status == probe.QuickStatusOK || qr.Status == probe.QuickStatusDegraded) && qr.LatencyMs > 0 {
					if s.profiles[i].LatencyMs <= 0 {
						s.profiles[i].LatencyMs = qr.LatencyMs
					}
				} else if isHardProtocolError(qr.ErrorCode) {
					s.profiles[i].LatencyMs = -1
				}
				break
			}
			if (qr.Status == probe.QuickStatusOK || qr.Status == probe.QuickStatusDegraded) && qr.LatencyMs > 0 {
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

// CustomPingValidationResult describes URL validation without mutating saved settings.
type CustomPingValidationResult struct {
	Valid         bool   `json:"valid"`
	NormalizedURL string `json:"normalizedUrl"`
	Error         string `json:"error,omitempty"`
}

// CustomPingTestResult reports a live 1-click test of a draft Custom URL / Cloudflare Worker BEFORE saving.
type CustomPingTestResult struct {
	OK               bool   `json:"ok"`
	URL              string `json:"url"`
	LatencyMs        int    `json:"latencyMs"`
	ConnectMs        int    `json:"connectMs,omitempty"`
	HTTPStatus       int    `json:"httpStatus,omitempty"`
	ConnectionReused bool   `json:"connectionReused,omitempty"`
	ResponseKind     string `json:"responseKind,omitempty"`
	Colo             string `json:"colo,omitempty"`
	RouteUsed        string `json:"routeUsed,omitempty"`
	ErrorCode        string `json:"errorCode,omitempty"`
	ErrorMessage     string `json:"errorMessage,omitempty"`
}

// ValidateCustomPingURL checks a draft custom HTTPS probe URL and returns exact validation feedback
// (auto-normalizing bare domains like "ping.example.workers.dev/204" -> "https://ping.example.workers.dev/204").
func (s *CoreService) ValidateCustomPingURL(rawURL string) CustomPingValidationResult {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return CustomPingValidationResult{Valid: true, NormalizedURL: ""}
	}
	cand := trimmed
	if !strings.Contains(cand, "://") {
		cand = "https://" + cand
	}
	clean, err := probe.ValidateProbeURL(cand, true, probe.IsLoopbackProbeURLAllowedForTest())
	if err != nil {
		return CustomPingValidationResult{Valid: false, NormalizedURL: "", Error: err.Error()}
	}
	return CustomPingValidationResult{Valid: true, NormalizedURL: clean}
}

// TestCustomPingURL tests a draft Custom URL / Worker immediately without overwriting saved settings.
// If profileID (or active/first profile) is available, tests through that real VPN tunnel; otherwise tests directly.
func (s *CoreService) TestCustomPingURL(rawURL string, profileID string) CustomPingTestResult {
	s.ensureProbeEngine()
	val := s.ValidateCustomPingURL(rawURL)
	if !val.Valid {
		return CustomPingTestResult{
			OK:           false,
			URL:          strings.TrimSpace(rawURL),
			LatencyMs:    -1,
			ErrorCode:    "invalid_probe_url",
			ErrorMessage: val.Error,
		}
	}
	if val.NormalizedURL == "" {
		return CustomPingTestResult{
			OK:           false,
			LatencyMs:    -1,
			ErrorCode:    "custom_url_missing",
			ErrorMessage: "Укажите публичный HTTPS URL (например https://your-ping.workers.dev/204).",
		}
	}

	s.mu.RLock()
	var target *Profile
	pid := strings.TrimSpace(profileID)
	explicitPID := pid != ""
	if pid == "" {
		pid = s.activeProfileID
	}
	var foundExplicit *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == pid {
			cp := s.profiles[i]
			foundExplicit = &cp
			if shouldUseRealURLTest(cp) && !isNativeValtisProtocol(cp.Protocol, s.protoRegistry) {
				target = &cp
			}
			break
		}
	}
	if target == nil && !explicitPID {
		for i := range s.profiles {
			if shouldUseRealURLTest(s.profiles[i]) && !isNativeValtisProtocol(s.profiles[i].Protocol, s.protoRegistry) {
				cp := s.profiles[i]
				target = &cp
				break
			}
		}
	}
	ownVPN := s.engine != nil && s.engine.Status().State == state.StateConnected
	reg := s.protoRegistry
	seed := s.settings.Seed
	lockedIPs := make(map[string]bool)
	for _, p := range s.profiles {
		if p.SubID != "" && s.isSubIPLockedLocked(p.SubID) {
			lockedIPs[p.ID] = true
		}
	}
	subPingModes, subPingEndpoints, subPingLocked := s.collectSubPingOverridesLocked()
	s.mu.RUnlock()

	// When caller passed an explicit profileID, NEVER silently switch to another server or direct host dial!
	if explicitPID {
		if foundExplicit == nil {
			return CustomPingTestResult{
				OK:           false,
				URL:          val.NormalizedURL,
				LatencyMs:    -1,
				ErrorCode:    "profile_not_found",
				ErrorMessage: "Выбранная локация не найдена.",
			}
		}
		if foundExplicit.SubID != "" && subPingLocked[foundExplicit.SubID] {
			return CustomPingTestResult{
				OK:           false,
				URL:          val.NormalizedURL,
				LatencyMs:    -1,
				ErrorCode:    "blocked_by_policy",
				ErrorMessage: "Владелец подписки заблокировал изменение URL проверки для этой локации.",
			}
		}
		if target == nil {
			return CustomPingTestResult{
				OK:           false,
				URL:          val.NormalizedURL,
				LatencyMs:    -1,
				ErrorCode:    "urltest_unsupported",
				ErrorMessage: "Выбранный протокол не поддерживает HTTP-проверку Custom URL (требуется VLESS/VMess/Trojan/SS/HY2/TUIC/WG/XHTTP).",
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()

	// If a real HTTP-capable VPN profile is available (and not under LockPing), test the draft URL through that VPN tunnel!
	if target != nil && !(target.SubID != "" && subPingLocked[target.SubID]) {
		var qr probe.QuickResult
		var got bool
		RunRealProxyURLTestBatchWithOpts(ctx, []Profile{*target}, URLTestOptions{
			Concurrency:      1,
			Timeout:          5500 * time.Millisecond,
			Probes:           1,
			Retries:          0,
			NoRetries:        true,
			CustomPingURL:    val.NormalizedURL,
			QuickMode:        probe.QuickModeCustomCF,
			PingOrder:        probe.PingOrderTopDown,
			Seed:             seed,
			Registry:         reg,
			Force:            true,
			OwnVPNActive:     ownVPN,
			LockedIPs:        lockedIPs,
			SubPingModes:     subPingModes,
			SubPingEndpoints: subPingEndpoints,
			SubPingLocked:    subPingLocked,
		}, func(r probe.QuickResult) {
			qr = r
			got = true
		})
		if got {
			// Require a verified HTTP 2xx response (never accept bare native_handshake with HTTPStatus==0 as URL OK!).
			ok := (qr.Status == probe.QuickStatusOK || qr.Status == probe.QuickStatusDegraded) &&
				qr.LatencyMs > 0 && qr.HTTPStatus >= 200 && qr.HTTPStatus < 300
			errCode := qr.ErrorCode
			if !ok && errCode == "" {
				errCode = "urltest_unsupported"
			}
			errMsg := ""
			if !ok {
				errMsg = describeCustomProbeError(errCode, qr.HTTPStatus)
			}
			return CustomPingTestResult{
				OK:               ok,
				URL:              val.NormalizedURL,
				LatencyMs:        qr.LatencyMs,
				ConnectMs:        qr.ConnectMs,
				HTTPStatus:       qr.HTTPStatus,
				ConnectionReused: qr.ConnectionReused,
				ResponseKind:     qr.ResponseKind,
				Colo:             qr.CloudflareColo,
				RouteUsed:        "VPN: " + target.Name,
				ErrorCode:        errCode,
				ErrorMessage:     errMsg,
			}
		}
	}

	// Only allow direct host probe when NO HTTP-capable VPN profiles exist at all (onboarding draft check),
	// clearly labeled as direct host check (not a VPN tunnel test).
	if target != nil && target.SubID != "" && subPingLocked[target.SubID] {
		return CustomPingTestResult{
			OK:           false,
			URL:          val.NormalizedURL,
			LatencyMs:    -1,
			ErrorCode:    "blocked_by_policy",
			ErrorMessage: "Активная подписка запрещает проверку сторонних URL политикой владельца.",
		}
	}

	// Fallback when no VPN profiles are imported yet: test directly over host dialer.
	dialFn := func(c context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(c, network, addr)
	}
	out, err := runWarmKeepAliveHTTPProbe(ctx, dialFn, val.NormalizedURL, 5500*time.Millisecond, expect200Or204, "VALTIS/1.5 CustomProbe", true)
	if err != nil {
		code := classifyURLTestError(err)
		httpSt := extractHTTPStatus(err)
		return CustomPingTestResult{
			OK:           false,
			URL:          val.NormalizedURL,
			LatencyMs:    -1,
			HTTPStatus:   httpSt,
			RouteUsed:    "Прямое соединение (нет профилей)",
			ErrorCode:    code,
			ErrorMessage: describeCustomProbeError(code, httpSt),
		}
	}
	return CustomPingTestResult{
		OK:               true,
		URL:              val.NormalizedURL,
		LatencyMs:        out.LatencyMs,
		ConnectMs:        out.ConnectMs,
		HTTPStatus:       out.HTTPStatus,
		ConnectionReused: out.ConnectionReused,
		ResponseKind:     out.ResponseKind,
		Colo:             out.CloudflareColo,
		RouteUsed:        "Прямое соединение (нет профилей)",
	}
}

func describeCustomProbeError(code string, httpStatus int) string {
	switch {
	case code == "custom_url_missing":
		return "Свой URL не задан."
	case code == "fakeip_dns_detected":
		return "Системный DNS вернул FakeIP (198.18.x.x) от другого VPN, а резервный DNS через туннель не ответил."
	case code == "html_captive_portal":
		return "Сервер вернул HTML-страницу вместо чистого HTTP 204 или JSON/text 200."
	case code == "body_too_large":
		return "Ответ сервера превышает 4 КБ (используйте легкий /204 или Worker)."
	case httpStatus >= 300 && httpStatus < 400:
		return fmt.Sprintf("Отклонен редирект HTTP %d (редиректы запрещены для защиты от подмены).", httpStatus)
	case httpStatus >= 400:
		return fmt.Sprintf("Сервер вернул HTTP %d (проверьте путь, например /204).", httpStatus)
	case code == "dns_fail":
		return "Ошибка DNS: домен не разрешился."
	case code == "tls_handshake_fail":
		return "Ошибка TLS/сертификата HTTPS на указанном адресе."
	case code == "timeout":
		return "Таймаут ожидания ответа от указанного URL."
	default:
		if code == "" {
			return "Не удалось получить ответ от URL."
		}
		return "Ошибка проверки: " + code
	}
}

// UpdateProbeSettings saves updated probe settings (mode, order, custom Cloudflare URL, interval, layers bitmask, auto-disable)
// and persists them atomically to DPAPI storage WITHOUT silently wiping an existing valid CustomPingURL if the draft is invalid.
func (s *CoreService) UpdateProbeSettings(cfg probe.Settings) probe.Settings {
	s.ensureProbeEngine()
	prev := s.probeOrch.Settings()
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()

	// Preserve previous valid CustomPingURL / ProviderEndpoint if caller submitted a non-empty invalid string!
	if rawCustom := strings.TrimSpace(cfg.CustomPingURL); rawCustom != "" {
		cand := rawCustom
		if !strings.Contains(cand, "://") {
			cand = "https://" + cand
		}
		if cleanCustom, err := probe.ValidateProbeURL(cand, true, allowLB); err == nil {
			cfg.CustomPingURL = cleanCustom
		} else {
			cfg.CustomPingURL = prev.CustomPingURL
		}
	}
	if rawProv := strings.TrimSpace(cfg.ProviderEndpoint); rawProv != "" {
		if cleanProv, err := probe.ValidateProbeURL(rawProv, false, allowLB); err == nil {
			cfg.ProviderEndpoint = cleanProv
		} else {
			cfg.ProviderEndpoint = prev.ProviderEndpoint
		}
	}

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
	return s.startQuickPingScoped("", "", modeRaw, force, runToken)
}

// StartQuickPingForSubscription launches a non-blocking, cancellable batch ping strictly for ONE subscription
// (pass "__manual__" for manual/non-subscription keys), triggered by the per-key ping button.
func (s *CoreService) StartQuickPingForSubscription(subID, modeRaw string, force bool, runToken string) ProbeProgress {
	return s.startQuickPingScoped(strings.TrimSpace(subID), "", modeRaw, force, runToken)
}

// StartQuickPingForProfile re-pings ONE single profile using the active Quick Ping mode (never overwriting with Full Probe).
func (s *CoreService) StartQuickPingForProfile(profileID, modeRaw string, force bool, runToken string) ProbeProgress {
	return s.startQuickPingScoped("", strings.TrimSpace(profileID), modeRaw, force, runToken)
}

func (s *CoreService) startQuickPingScoped(subID, profileID, modeRaw string, force bool, runToken string) ProbeProgress {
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
	if profileID != "" {
		for _, p := range s.profiles {
			if p.ID == profileID {
				profs = append(profs, p)
				break
			}
		}
	} else if subID == "" {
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
	// Only reuse recent (<=30m) live baselines produced by the EXACT same effective QuickPingMode & VPN state
	// so switching modes or toggling VPN never causes false ping spikes.
	activeTUNs := tunnel.DetectActiveExternalTUNAdapters()
	tunActive := len(activeTUNs) > 0
	ownVPNNow := s.engine != nil && s.engine.Status().State == state.StateConnected
	prevLatencies := make(map[string]int, len(profs))
	if s.probeOrch != nil {
		allPrev := s.probeOrch.AllResults()
		nowBaseline := time.Now()
		for _, p := range profs {
			pr, ok := allPrev[p.ID]
			if !ok {
				continue
			}
			effMode := mode
			if p.SubID != "" {
				if sm, exists := subPingModes[p.SubID]; exists && sm != "" {
					effMode = sm
				}
			}
			if pr.LatencyMs > 0 &&
				!pr.AvailabilityOnly &&
				pr.QuickMode == string(effMode) &&
				pr.OwnVPNActive == ownVPNNow &&
				pr.ExternalTUNActive == tunActive &&
				pr.CacheSource != probe.CacheSourceBench &&
				(pr.QuickStatus == probe.QuickStatusOK || pr.QuickStatus == probe.QuickStatusDegraded) &&
				!pr.Timestamp.IsZero() && nowBaseline.Sub(pr.Timestamp) <= 30*time.Minute {
				prevLatencies[p.ID] = pr.LatencyMs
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
		// Invalidate ONLY network TTL caches on force=true; NEVER erase orchestrator tracker history
		// (`consecutiveFails`, `lastGoodLatencyMs`, 5-min graph)!
		if subID == "" && profileID == "" {
			s.quickPinger.InvalidateAll()
			s.urlTestCache.Clear()
		} else {
			for _, p := range profs {
				s.quickPinger.InvalidateLocation(p.ID)
				s.urlTestCache.Delete(p.ID)
			}
		}
	}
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
	var unsupportedProfs []Profile
	partitionOpts := URLTestOptions{
		QuickMode:        mode,
		CustomPingURL:    customURL,
		ProviderEndpoint: providerEP,
		SubPingModes:     subPingModes,
		SubPingEndpoints: subPingEndpoints,
		SubPingLocked:    subPingLocked,
		LockedIPs:        lockedIPs,
	}
	for _, p := range profs {
		effMode, _, _ := partitionOpts.effectivePingForProfile(p)
		if shouldUseRealURLTest(p) || effMode == probe.QuickModeTCPOnly || effMode == probe.QuickModeProtoHandshake {
			realProfs = append(realProfs, p)
		} else {
			// NEVER bypass an HTTP URLTest / Custom URL / Availability mode or LockPing via bare directTCPProbe!
			// Only bare loopback unit-test targets when explicitly allowed fall back; real HTTP modes return urltest_unsupported.
			if probe.IsLoopbackProbeURLAllowedForTest() && probe.ClassifyHost(p.Address) == probe.HostKindLoopback &&
				effMode != probe.QuickModeCustomCF && effMode != probe.QuickModeAvailability && !subPingLocked[p.SubID] {
				fallbackTargets = append(fallbackTargets, profileToProbeTarget(p, reg))
			} else {
				unsupportedProfs = append(unsupportedProfs, p)
			}
		}
	}

	go func() {
		startedAt := time.Now()
		var doneMu sync.Mutex
		done := 0
		okCount := 0

		handleResult := func(qr probe.QuickResult) {
			isOK := (qr.Status == probe.QuickStatusOK || qr.Status == probe.QuickStatusDegraded) && qr.LatencyMs >= 0
			// Atomic generation check + state commit so superseded batches can NEVER overwrite newer results!
			s.mu.Lock()
			if s.quickBatchSeq != batchID {
				s.mu.Unlock()
				return
			}
			recorded := s.probeOrch.RecordQuickResult(qr)
			if qr.Status != probe.QuickStatusUnknown {
				for i := range s.profiles {
					if s.profiles[i].ID == qr.LocationID {
						if qr.AvailabilityOnly {
							if isOK && qr.LatencyMs > 0 && s.profiles[i].LatencyMs <= 0 {
								s.profiles[i].LatencyMs = qr.LatencyMs
							} else if isHardProtocolError(qr.ErrorCode) {
								s.profiles[i].LatencyMs = -1
							}
						} else if isOK && qr.LatencyMs > 0 {
							s.profiles[i].LatencyMs = qr.LatencyMs
						} else if (qr.Status == probe.QuickStatusTimeout || qr.Status == probe.QuickStatusError) && !probe.IsNonTransportProbeError(qr.ErrorCode) {
							s.profiles[i].LatencyMs = -1
						}
						break
					}
				}
			}
			doneMu.Lock()
			done++
			if isOK {
				okCount++
			}
			curDone := done
			doneMu.Unlock()

			ipLocked, rawAddr := s.profileIPRedactionInfoLocked(qr.LocationID)
			safeName := qr.Name
			if ipLocked {
				safeName = scrubLockedProfileName(qr.Name, rawAddr)
			}
			s.probeProg = ProbeProgress{
				BatchID:     batchID,
				RunToken:    token,
				Running:     curDone < total && ctx.Err() == nil,
				Done:        curDone,
				Total:       total,
				CurrentName: safeName,
				TUNActive:   tunActive,
				TUNAdapters: activeTUNs,
			}
			s.mu.Unlock()

			if s.diagStats != nil && qr.Status != probe.QuickStatusUnknown {
				s.diagStats.RecordLatency(qr.LatencyMs, isOK)
			}
			// Never promote bare TCP-only port checks into verified VPN workingCache!
			if s.workingCache != nil && isOK && qr.QuickMode != string(probe.QuickModeTCPOnly) {
				netKey := string(adapt.CollectFingerprint("").NetworkType)
				if netKey == "" {
					netKey = "default"
				}
				s.workingCache.MarkWorked(netKey, qr.LocationID)
			}

			layer := qr.Method
			if layer == "" {
				layer = probe.LayerTCP
			}
			qrCopy := qr
			recCopy := recorded
			if ipLocked {
				qrCopy.Name = safeName
				qrCopy.Target = ""
				qrCopy.ExitIP = ""
				qrCopy.CloudflareColo = ""
				recCopy = redactProbeResultForLockedIP(recCopy, rawAddr)
			}
			s.emitProbeEvent(probe.EventProbePartial, probe.ProbePartialEvent{
				BatchID:     batchID,
				RunToken:    token,
				LocationID:  qr.LocationID,
				Name:        safeName,
				Mode:        probe.ModeQuick,
				Layer:       layer,
				QuickResult: &qrCopy,
				ProbeResult: &recCopy,
				Done:        curDone,
				Total:       total,
				Timestamp:   time.Now(),
			})
		}

		// 1. Real per-protocol ping or fast availability check in configured PingOrder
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
					timeout = 4500 * time.Millisecond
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
		// 2. Profiles without a valid HTTP-capable outbound under HTTP modes return explicit urltest_unsupported (never fake TCP OK!)
		for _, up := range unsupportedProfs {
			effMode, effCustom, effProv := partitionOpts.effectivePingForProfile(up)
			res := makeURLTestErrorResult(up, modeMethodLabel(effMode, up.Protocol, effProv), "urltest_unsupported")
			res.QuickMode = string(effMode)
			res.EndpointKey = quickCacheEndpointKey(effMode, effCustom, effProv)
			res.AvailabilityOnly = effMode == probe.QuickModeAvailability
			res.TUNActive = tunActive
			res.ExternalTUNActive = tunActive
			handleResult(res)
		}
		// 3. Explicit unit-test loopback fallback only when allowed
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

	return ProbeProgress{
		BatchID:     batchID,
		RunToken:    token,
		Running:     true,
		Done:        0,
		Total:       total,
		TUNActive:   tunActive,
		TUNAdapters: activeTUNs,
	}
}

// CancelQuickPing cancels any active Quick ping immediately (< 100ms); unfinished locations remain unknown.
// Includes exact BatchID and RunToken so a delayed cancel event can NEVER abort a newer batch!
func (s *CoreService) CancelQuickPing() bool {
	s.mu.Lock()
	cancel := s.quickCancel
	batchID := s.probeProg.BatchID
	runToken := s.probeProg.RunToken
	s.quickCancel = nil
	s.probeProg.Running = false
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
			BatchID:   batchID,
			RunToken:  runToken,
			Mode:      probe.ModeQuick,
			Timestamp: time.Now(),
		})
		return true
	}
	return false
}

// StartFullProbe launches a non-blocking, cancellable streaming Full probe for one location.
func (s *CoreService) StartFullProbe(profileID string, force bool) error {
	return s.StartFullProbeWithToken(profileID, force, "")
}

// StartFullProbeWithToken launches a non-blocking, cancellable streaming Full probe bound to runToken,
// honoring configured LayersMask (TCP/TLS/Protocol/ICMP) and redacting locked IPs before logging.
func (s *CoreService) StartFullProbeWithToken(profileID string, force bool, runToken string) error {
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
		s.quickPinger.InvalidateLocation(profileID)
		s.urlTestCache.Delete(profileID)
		s.fullProber.InvalidateLocation(profileID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if s.fullProbeSeq == nil {
		s.fullProbeSeq = make(map[string]uint64)
	}
	if s.fullTokens == nil {
		s.fullTokens = make(map[string]string)
	}
	s.fullProbeSeq[profileID]++
	mySeq := s.fullProbeSeq[profileID]
	fullToken := strings.TrimSpace(runToken)
	if fullToken == "" {
		fullToken = fmt.Sprintf("full-%s-%d", profileID, mySeq)
	}
	s.fullCancels[profileID] = cancel
	s.fullTokens[profileID] = fullToken
	reg := s.protoRegistry
	layersMask := s.probeOrch.Settings().LayersMask
	ipLocked := s.isSubIPLockedLocked(target.SubID)
	s.mu.Unlock()

	spec := profileToProbeTarget(*target, reg)
	effMask := layersMask & (probe.LayerBitTCP | probe.LayerBitTLS | probe.LayerBitProtocol | probe.LayerBitICMP)
	if effMask == 0 {
		effMask = probe.LayerBitTCP | probe.LayerBitTLS | probe.LayerBitProtocol
	}
	totalSteps := 0
	for _, bit := range []uint32{probe.LayerBitTCP, probe.LayerBitTLS, probe.LayerBitProtocol, probe.LayerBitICMP} {
		if effMask&bit != 0 {
			totalSteps++
		}
	}
	redactLayer := func(lr probe.LayerResult) probe.LayerResult {
		if ipLocked {
			lr = redactLayerForLockedIP(lr, target.Address)
		}
		return lr
	}

	go func() {
		startedAt := time.Now()
		collected := make([]probe.LayerResult, 0, totalSteps)
		step := 0

		for lr := range s.fullProber.ProbeStreamWithMask(ctx, spec, effMask, force, ipLocked) {
			if ctx.Err() != nil {
				break
			}
			step++
			collected = append(collected, lr)
			lrCopy := redactLayer(lr)
			evName := spec.Name
			if ipLocked {
				evName = scrubLockedProfileName(evName, target.Address)
			}
			s.emitProbeEvent(probe.EventProbePartial, probe.ProbePartialEvent{
				RunToken:    fullToken,
				LocationID:  spec.LocationID,
				Name:        evName,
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
		isCurrentFull := s.fullProbeSeq[profileID] == mySeq
		if isCurrentFull {
			delete(s.fullCancels, profileID)
			delete(s.fullTokens, profileID)
		}
		s.mu.Unlock()
		if !isCurrentFull {
			return
		}

		if cancelled {
			s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
				RunToken:   fullToken,
				LocationID: profileID,
				Mode:       probe.ModeFull,
				Timestamp:  time.Now(),
			})
			return
		}

		// RecordFullLayers automatically preserves cached hits (no duplicate consecutiveFails) AND preserves a verified
		// working Quick URLTest result inside orchestrator so syncProbes() NEVER clobbers working Quick latency!
		priorRes := s.probeOrch.GetResult(profileID)
		res := s.probeOrch.RecordFullLayers(spec, collected)
		hasWorkingQuick := priorRes != nil && priorRes.Mode == probe.ModeQuick && priorRes.ProtocolWorking && priorRes.LatencyMs > 0
		s.mu.Lock()
		for i := range s.profiles {
			if s.profiles[i].ID == profileID {
				if res.ProtocolWorking && res.LatencyMs > 0 {
					if !hasWorkingQuick {
						s.profiles[i].LatencyMs = res.LatencyMs
					}
				} else if res.Health == probe.HealthRed && !hasWorkingQuick {
					s.profiles[i].LatencyMs = -1
				}
				break
			}
		}
		s.mu.Unlock()

		resCopy := res
		if ipLocked {
			resCopy = redactProbeResultForLockedIP(resCopy, target.Address)
		}
		s.emitProbeEvent(probe.EventProbeComplete, probe.ProbeCompleteEvent{
			RunToken:    fullToken,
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

// CancelFullProbe cancels an in-flight Full probe for one location (< 100ms) with its exact RunToken.
func (s *CoreService) CancelFullProbe(profileID string) bool {
	s.mu.Lock()
	cancel, ok := s.fullCancels[profileID]
	tok := s.fullTokens[profileID]
	if ok {
		delete(s.fullCancels, profileID)
		delete(s.fullTokens, profileID)
	}
	s.mu.Unlock()
	if ok && cancel != nil {
		cancel()
		s.emitProbeEvent(probe.EventProbeCancelled, probe.ProbeCancelledEvent{
			RunToken:   tok,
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

func (s *CoreService) vpnAwareDataGetFunc() func(context.Context, string, int64) (int, int64, error) {
	proxyRaw := s.activeLocalSubscriptionProxyURL()
	if proxyRaw == "" {
		return nil
	}
	pu, err := url.Parse(proxyRaw)
	if err != nil || pu == nil || pu.Host == "" {
		return nil
	}
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	speedClient := &http.Client{
		Timeout:   probe.DefaultSpeedTestTimeout,
		Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if _, verr := probe.ValidateProbeURL(r.URL.String(), false, allowLB); verr != nil {
				return verr
			}
			return nil
		},
	}
	return func(c context.Context, urlStr string, maxBytes int64) (int, int64, error) {
		return probe.RealDataProbeWithClient(c, urlStr, maxBytes, speedClient)
	}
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
	var speedLocked bool
	var speedLockReason string
	if target != nil && target.SubID != "" {
		speedLocked, speedLockReason = s.isSubSpeedTestLockedLocked(target.SubID)
	}
	s.mu.RUnlock()
	if target == nil {
		return probe.LayerResult{}, errors.New("probe: profile not found")
	}
	if speedLocked {
		return probe.LayerResult{}, errors.New(speedLockReason)
	}

	spec := profileToProbeTarget(*target, reg)
	endpoint := cfg.ProviderEndpoint
	if spec.DataURL != "" {
		endpoint = spec.DataURL
	}
	startedAt := time.Now()
	dataRes := probe.RunSpeedTest(context.Background(), cfg.DataProbeKB, endpoint, probe.DefaultSpeedTestTimeout, s.vpnAwareDataGetFunc())
	if s.diagStats != nil && dataRes.Success {
		s.diagStats.RecordSpeed(dataRes.ThroughputMbps)
	}
	merged := s.probeOrch.MergeDataLayer(spec, dataRes)

	ipLocked := s.isProfileIPLocked(profileID)
	evName := spec.Name
	mCopy := merged
	lrCopy := dataRes
	if ipLocked {
		evName = scrubLockedProfileName(evName, target.Address)
		mCopy = redactProbeResultForLockedIP(mCopy, target.Address)
		lrCopy = redactLayerForLockedIP(lrCopy, target.Address)
	}
	s.emitProbeEvent(probe.EventProbePartial, probe.ProbePartialEvent{
		LocationID:  profileID,
		Name:        evName,
		Mode:        probe.ModeSpeed,
		Layer:       probe.LayerData,
		LayerResult: &lrCopy,
		Timestamp:   time.Now(),
	})
	s.emitProbeEvent(probe.EventProbeComplete, probe.ProbeCompleteEvent{
		LocationID:  profileID,
		Mode:        probe.ModeSpeed,
		FinalHealth: merged.Health,
		Result:      &mCopy,
		ElapsedMs:   time.Since(startedAt).Milliseconds(),
		Timestamp:   time.Now(),
	})
	return lrCopy, nil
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
	if target == nil {
		s.mu.RUnlock()
		return probe.ProbeResult{}, errors.New("probe: profile not found")
	}
	reg := s.protoRegistry
	layersMask := s.probeOrch.Settings().LayersMask
	ipLocked := s.isSubIPLockedLocked(target.SubID)
	s.mu.RUnlock()

	spec := profileToProbeTarget(*target, reg)
	collected := make([]probe.LayerResult, 0, 4)
	for lr := range s.fullProber.ProbeStreamWithMask(context.Background(), spec, layersMask, bypassCache, ipLocked) {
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
	if ipLocked {
		res = redactProbeResultForLockedIP(res, target.Address)
	}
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
		if s.isProfileIPLocked(qr.LocationID) {
			r.Name = scrubLockedProfileName(r.Name, r.Target)
			r.Target = ""
			r.ExitIP = ""
			r.CloudflareColo = ""
		}
		results = append(results, r)
		done++
		s.mu.Lock()
		s.probeProg = ProbeProgress{Running: done < len(targets), Done: done, Total: len(targets), CurrentName: r.Name}
		s.mu.Unlock()
	}

	s.mu.Lock()
	s.probeProg = ProbeProgress{Running: false, Done: len(targets), Total: len(targets)}
	s.mu.Unlock()
	return results
}

func (s *CoreService) isProfileIPLockedLocked(profileID string) bool {
	for _, p := range s.profiles {
		if p.ID == profileID {
			return s.isSubIPLockedLocked(p.SubID)
		}
	}
	return false
}

func (s *CoreService) isProfileIPLocked(profileID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isProfileIPLockedLocked(profileID)
}

func (s *CoreService) profileIPRedactionInfoLocked(profileID string) (bool, string) {
	for _, p := range s.profiles {
		if p.ID == profileID {
			return s.isSubIPLockedLocked(p.SubID), p.Address
		}
	}
	return false, ""
}

func redactLayerForLockedIP(lr probe.LayerResult, rawAddr string) probe.LayerResult {
	if rawAddr != "" {
		lr.ErrorMsg = strings.ReplaceAll(lr.ErrorMsg, rawAddr, "<hidden>")
		lr.Detail = strings.ReplaceAll(lr.Detail, rawAddr, "<hidden>")
	}
	// Strip explicit SNI parentheticals from TLS layer detail when IP/endpoint is owner-locked.
	if lr.Layer == probe.LayerTLS && strings.HasPrefix(lr.Detail, "SNI ok (") {
		lr.Detail = "SNI ok"
	}
	return lr
}

func redactProbeResultForLockedIP(pr probe.ProbeResult, rawAddr string) probe.ProbeResult {
	pr.Name = scrubLockedProfileName(pr.Name, rawAddr)
	pr.Target = ""
	pr.ExitIP = ""
	pr.CloudflareColo = ""
	if rawAddr != "" {
		pr.ProtocolDetail = strings.ReplaceAll(pr.ProtocolDetail, rawAddr, "<hidden>")
	}
	if len(pr.Layers) > 0 {
		layers := make([]probe.LayerResult, len(pr.Layers))
		for i, l := range pr.Layers {
			layers[i] = redactLayerForLockedIP(l, rawAddr)
		}
		pr.Layers = layers
	}
	return pr
}

// GetAllProbeResults returns all cached ProbeResults keyed by Profile ID, redacting Target IPs,
// Names, Layer details, and ProtocolDetail for any subscription whose owner enforced hide-server-ip.
func (s *CoreService) GetAllProbeResults() map[string]probe.ProbeResult {
	s.ensureProbeEngine()
	raw := s.probeOrch.AllResults()
	s.mu.RLock()
	lockedAddr := make(map[string]string)
	for _, p := range s.profiles {
		if s.isSubIPLockedLocked(p.SubID) {
			lockedAddr[p.ID] = p.Address
		}
	}
	s.mu.RUnlock()
	out := make(map[string]probe.ProbeResult, len(raw))
	for id, pr := range raw {
		if addr, locked := lockedAddr[id]; locked {
			pr = redactProbeResultForLockedIP(pr, addr)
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
