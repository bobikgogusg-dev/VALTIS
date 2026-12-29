package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/state"
)

// BackgroundRefreshStatus describes the live background subscription auto-refresh loop state.
type BackgroundRefreshStatus struct {
	Running         bool   `json:"running"`
	Enabled         bool   `json:"enabled"`
	IntervalHours   int    `json:"intervalHours"`
	LastRunUnix     int64  `json:"lastRunUnix,omitempty"`
	NextRunUnix     int64  `json:"nextRunUnix,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	RefreshedWhileV bool   `json:"refreshedWhileVpnConnected,omitempty"`
	SucceededCount  int    `json:"succeededCount,omitempty"`
	TotalCount      int    `json:"totalCount,omitempty"`
}

type bgSubRefreshState struct {
	mu              sync.Mutex
	running         bool
	passActive      bool
	cancel          context.CancelFunc
	wakeCh          chan struct{}
	doneCh          chan struct{}
	lastRunUnix     int64
	nextRunUnix     int64
	lastError       string
	refreshedWhileV bool
	succeededCount  int
	totalCount      int
}

func (s *CoreService) ensureBGState() *bgSubRefreshState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bgSub == nil {
		s.bgSub = &bgSubRefreshState{
			wakeCh: make(chan struct{}, 1),
		}
	}
	return s.bgSub
}

// StartBackgroundSubRefresh launches the jittered background subscription refresher goroutine.
// Operates safely while VPN is connected (routing strictly via active tunnel when in proxy/mixed mode),
// never uses fixed heartbeats (Invariant #4), never drops an active connection, and preserves all user customizations.
func (s *CoreService) StartBackgroundSubRefresh() {
	s.ensureAutomation()
	bg := s.ensureBGState()

	bg.mu.Lock()
	if bg.running {
		bg.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})
	bg.cancel = cancel
	bg.running = true
	bg.doneCh = doneCh
	if bg.wakeCh == nil {
		bg.wakeCh = make(chan struct{}, 1)
	}
	bg.mu.Unlock()

	go func() {
		defer close(doneCh)
		s.runBackgroundSubRefreshLoop(ctx, bg)
	}()
}

// StopBackgroundSubRefresh cancels any in-flight refresh HTTP request and waits cleanly for shutdown.
func (s *CoreService) StopBackgroundSubRefresh() {
	s.mu.RLock()
	bg := s.bgSub
	s.mu.RUnlock()
	if bg == nil {
		return
	}
	bg.mu.Lock()
	cancel := bg.cancel
	doneCh := bg.doneCh
	bg.cancel = nil
	bg.doneCh = nil
	bg.running = false
	bg.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
		}
	}
}

// NotifyBackgroundSubRefreshConfigChanged wakes the background loop immediately when automation settings change.
func (s *CoreService) NotifyBackgroundSubRefreshConfigChanged() {
	s.mu.RLock()
	bg := s.bgSub
	s.mu.RUnlock()
	if bg == nil || bg.wakeCh == nil {
		return
	}
	select {
	case bg.wakeCh <- struct{}{}:
	default:
	}
}

// GetBackgroundRefreshStatus reports live background subscription auto-refresh state for UI.
func (s *CoreService) GetBackgroundRefreshStatus() BackgroundRefreshStatus {
	s.ensureAutomation()
	cfg := s.autoMgr.Config()
	st := BackgroundRefreshStatus{
		Enabled:       cfg.SubAutoUpdate,
		IntervalHours: cfg.SubIntervalHours,
	}
	s.mu.RLock()
	bg := s.bgSub
	s.mu.RUnlock()
	if bg != nil {
		bg.mu.Lock()
		st.Running = bg.running
		st.LastRunUnix = bg.lastRunUnix
		st.NextRunUnix = bg.nextRunUnix
		st.LastError = bg.lastError
		st.RefreshedWhileV = bg.refreshedWhileV
		st.SucceededCount = bg.succeededCount
		st.TotalCount = bg.totalCount
		bg.mu.Unlock()
	}
	return st
}

// TriggerBackgroundSubRefreshNow executes one immediate non-disruptive single-flight refresh pass across all saved subscriptions.
func (s *CoreService) TriggerBackgroundSubRefreshNow() (BackgroundRefreshStatus, error) {
	s.ensureAutomation()
	bg := s.ensureBGState()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	err := s.runOneBackgroundSubRefreshPass(ctx, bg, true, false)
	return s.GetBackgroundRefreshStatus(), err
}

// TriggerAutoRefreshOnOpen refreshes subscriptions on app launch while strictly obeying per-subscription
// owner locks (LockAutoRefresh) and per-subscription AutoUpdateEnabled=false overrides.
func (s *CoreService) TriggerAutoRefreshOnOpen() (BackgroundRefreshStatus, error) {
	s.ensureAutomation()
	bg := s.ensureBGState()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	err := s.runOneBackgroundSubRefreshPass(ctx, bg, false, true)
	return s.GetBackgroundRefreshStatus(), err
}

func (s *CoreService) nextEffectiveSubRefreshDelay(lastFailed bool) (time.Duration, bool) {
	cfg := s.autoMgr.Config()
	subs := s.GetSubscriptions()
	if len(subs) == 0 {
		return s.autoMgr.NextSubRefreshDelay(lastFailed), cfg.SubAutoUpdate
	}
	now := time.Now()
	anyEnabled := false
	haveMin := false
	minWait := time.Duration(0)
	for _, sub := range subs {
		enabled, subInterval := s.isSubAutoRefreshDue(sub, cfg.SubAutoUpdate, cfg.SubIntervalHours)
		if !enabled {
			continue
		}
		anyEnabled = true
		if subInterval < time.Hour {
			subInterval = time.Hour
		}
		var rem time.Duration
		if sub.UpdatedAt <= 0 {
			rem = 0
		} else {
			elapsed := now.Sub(time.Unix(sub.UpdatedAt, 0))
			if elapsed >= subInterval {
				rem = 0
			} else {
				rem = subInterval - elapsed
			}
		}
		if !haveMin || rem < minWait {
			minWait = rem
			haveMin = true
		}
	}
	if !anyEnabled {
		return s.autoMgr.NextSubRefreshDelay(lastFailed), false
	}
	if lastFailed {
		return s.autoMgr.NextSubRefreshDelay(true), true
	}
	if minWait == 0 {
		s.mu.RLock()
		seed := s.settings.Seed
		s.mu.RUnlock()
		jitterSec := 90 + int(seed%120)
		if jitterSec < 60 {
			jitterSec = 90
		}
		return time.Duration(jitterSec) * time.Second, true
	}
	return minWait, true
}

func (s *CoreService) runBackgroundSubRefreshLoop(ctx context.Context, bg *bgSubRefreshState) {
	lastFailed := false
	for {
		s.ensureAutomation()
		delay, anyEnabled := s.nextEffectiveSubRefreshDelay(lastFailed)
		if !anyEnabled {
			delay = 6 * time.Hour
		}

		bg.mu.Lock()
		bg.nextRunUnix = time.Now().Add(delay).Unix()
		bg.mu.Unlock()

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-bg.wakeCh:
			timer.Stop()
			lastFailed = false
			continue
		case <-timer.C:
		}

		_, stillEnabled := s.nextEffectiveSubRefreshDelay(false)
		if !stillEnabled {
			lastFailed = false
			continue
		}
		if err := s.runOneBackgroundSubRefreshPass(ctx, bg, false, false); err != nil {
			if ctx.Err() != nil {
				return
			}
			lastFailed = true
		} else {
			lastFailed = false
		}
	}
}

func (s *CoreService) hasStaleSubscription(maxAge time.Duration) bool {
	subs := s.GetSubscriptions()
	if len(subs) == 0 {
		return false
	}
	cfg := s.autoMgr.Config()
	now := time.Now()
	for _, sub := range subs {
		enabled, subInterval := s.isSubAutoRefreshDue(sub, cfg.SubAutoUpdate, cfg.SubIntervalHours)
		if !enabled {
			continue
		}
		ageLimit := subInterval
		if ageLimit <= 0 {
			ageLimit = maxAge
		}
		if sub.UpdatedAt <= 0 || now.Sub(time.Unix(sub.UpdatedAt, 0)) >= ageLimit {
			return true
		}
	}
	return false
}

func (s *CoreService) runOneBackgroundSubRefreshPass(ctx context.Context, bg *bgSubRefreshState, manual bool, onOpen bool) error {
	bg.mu.Lock()
	if bg.passActive {
		bg.mu.Unlock()
		return errors.New("обновление подписок уже выполняется")
	}
	bg.passActive = true
	bg.mu.Unlock()
	defer func() {
		bg.mu.Lock()
		bg.passActive = false
		bg.mu.Unlock()
	}()

	subs := s.GetSubscriptions()
	if len(subs) == 0 {
		return nil
	}
	cfg := s.autoMgr.Config()
	vpnConnected := s.engine != nil && s.engine.Status().State == state.StateConnected
	if s.engine != nil {
		s.engine.AppendLog("INFO", fmt.Sprintf("[SUB-BG] Фоновое обновление %d подписок (vpnConnected=%v, manual=%v, onOpen=%v)", len(subs), vpnConnected, manual, onOpen))
	}

	var firstErr error
	succeeded := 0
	runningPolicyChanged := false
	for _, sub := range subs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !manual {
			enabled, subInterval := s.isSubAutoRefreshDue(sub, cfg.SubAutoUpdate, cfg.SubIntervalHours)
			if !enabled {
				continue
			}
			// On app-open refresh we still respect LockAutoRefresh / AutoUpdateEnabled=false above,
			// while bypassing the periodic interval wait.
			if !onOpen && sub.UpdatedAt > 0 && subInterval > 0 && time.Since(time.Unix(sub.UpdatedAt, 0)) < subInterval {
				continue
			}
		}
		// Snapshot monotonic refresh revision BEFORE fetching so concurrent manual updates or deletions
		// within the same Unix second are detected atomically at commit time!
		s.mu.RLock()
		beforeSeq := s.getSubRefreshSeqLocked(sub.ID)
		s.mu.RUnlock()

		opts := s.buildFetchOptions()
		freshSub, freshProfs, err := FetchSubscriptionContext(ctx, sub.URL, opts)
		if err != nil {
			safeErr := errors.New(sanitizeNetworkError(err, sub.URL))
			if firstErr == nil {
				firstErr = safeErr
			}
			if s.engine != nil {
				s.engine.AppendLog("WARN", fmt.Sprintf("[SUB-BG] Не удалось обновить %q (сохранен кэш): %v", sub.Name, safeErr))
			}
			continue
		}
		if len(freshProfs) == 0 {
			if firstErr == nil {
				firstErr = fmt.Errorf("подписка %q вернула пустой список (сохранен кэш)", sub.Name)
			}
			continue
		}
		// Atomically commit ONLY if the subscription still exists and has the same refresh revision!
		applied, prevSubSnapshot, runSubID := s.replaceSubscriptionProfilesIfFresh(sub.ID, beforeSeq, *freshSub, freshProfs)
		if !applied {
			continue
		}
		// Invalidate stale probe cache for this subscription so replaced/locked nodes never expose old IPs!
		s.mu.RLock()
		var subProfIDs []string
		for _, pr := range s.profiles {
			if pr.SubID == sub.ID {
				subProfIDs = append(subProfIDs, pr.ID)
			}
		}
		s.mu.RUnlock()
		s.invalidateProbeCacheForProfiles(subProfIDs)

		if vpnConnected && runSubID == sub.ID && ownerPolicyChanged(prevSubSnapshot, *freshSub) {
			runningPolicyChanged = true
		}
		succeeded++
	}
	if runningPolicyChanged {
		s.hotReloadIfConnected()
	}

	bg.mu.Lock()
	bg.lastRunUnix = time.Now().Unix()
	bg.refreshedWhileV = vpnConnected
	bg.succeededCount = succeeded
	bg.totalCount = len(subs)
	if firstErr != nil {
		bg.lastError = firstErr.Error()
	} else {
		bg.lastError = ""
	}
	bg.mu.Unlock()

	if succeeded > 0 {
		s.emitProbeEvent("valtis:state-refresh", nil)
		s.triggerTrayRefresh()
		if s.autoMgr != nil && s.autoMgr.Config().NotifyOnSubUpdate {
			detail := fmt.Sprintf("Обновлено подписок: %d из %d", succeeded, len(subs))
			if vpnConnected {
				detail += " (в фоне без разрыва VPN)"
			}
			s.NotifyUser("subscription", "Подписка обновлена", detail)
		}
	}
	return firstErr
}

func ownerPolicyChanged(prev, next Subscription) bool {
	if prev.HideServerIP != next.HideServerIP || prev.LockTSPU != next.LockTSPU || prev.RoutingProfile != next.RoutingProfile {
		return true
	}
	if (prev.OwnerPolicy == nil) != (next.OwnerPolicy == nil) {
		return true
	}
	if prev.OwnerPolicy != nil && next.OwnerPolicy != nil {
		a, b := *prev.OwnerPolicy, *next.OwnerPolicy
		if a.LockRouting != b.LockRouting || a.RoutingProfile != b.RoutingProfile ||
			a.LockDNS != b.LockDNS || a.DNSMode != b.DNSMode || a.CustomDNS != b.CustomDNS ||
			a.LockTunnel != b.LockTunnel || a.TunnelMode != b.TunnelMode {
			return true
		}
	}
	return false
}

func (s *CoreService) activeLocalSubscriptionProxyURL() string {
	if s.engine == nil || s.engine.Status().State != state.StateConnected {
		return ""
	}
	s.mu.RLock()
	tEng := s.tunnelEng
	runMode := strings.ToLower(strings.TrimSpace(s.runningTunnelMode))
	s.mu.RUnlock()

	if tEng != nil {
		st := tEng.Status()
		bindHost := strings.TrimSpace(st.Config.BindAddr)
		if bindHost == "" || bindHost == "0.0.0.0" || bindHost == "::" {
			bindHost = "127.0.0.1"
		}
		authPrefix := ""
		if u := strings.TrimSpace(st.Config.Username); u != "" {
			authPrefix = url.UserPassword(u, st.Config.Password).String() + "@"
		}
		// Prefer dedicated unauthenticated loopback sysproxy inbound if active (works regardless of BindAddr/AllowLAN auth)
		if sp := st.ActivePorts["http_sys"]; sp > 0 {
			return fmt.Sprintf("http://127.0.0.1:%d", sp)
		}
		// Prefer an active local HTTP/SOCKS5 inbound whenever listening (including Mixed mode and split routing)
		// so subscription refreshes ALWAYS exit through the VPN tunnel even if split routing defaults to direct!
		if hp := st.ActivePorts["http"]; hp > 0 {
			return fmt.Sprintf("http://%s%s:%d", authPrefix, bindHost, hp)
		}
		if sp := st.ActivePorts["socks5"]; sp > 0 {
			return fmt.Sprintf("socks5://%s%s:%d", authPrefix, bindHost, sp)
		}
		if runMode == "tun" || st.ActiveMode == "tun" {
			return ""
		}
	}
	return ""
}

// sanitizeCustomClientName trims and bounds custom client identity / User-Agent strings.
func sanitizeCustomClientName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	if len([]rune(s)) > 96 {
		s = string([]rune(s)[:96])
	}
	return s
}

// sanitizeMetadataText strips raw ASCII control bytes (preserving \n and \t) and bounds byte length against DOM/disk DoS.
func sanitizeMetadataText(raw string, maxBytes int) string {
	var b strings.Builder
	b.Grow(min(len(raw), maxBytes))
	for _, r := range raw {
		if r == '\r' {
			continue
		}
		if r < 0x20 && r != '\n' && r != '\t' {
			continue
		}
		if maxBytes > 0 && b.Len()+len(string(r)) > maxBytes {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
