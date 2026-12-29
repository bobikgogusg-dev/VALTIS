package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"valtis-next/backend/i18n"
	"valtis-next/backend/leaks"
	"valtis-next/backend/pool"
	"valtis-next/backend/state"
	"valtis-next/backend/subscription"
	"valtis-next/backend/telemetry"
	"valtis-next/backend/update"
)

const ClientVersion = "1.5.1"

func (s *CoreService) ensurePatchModules() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.leakGuard == nil {
		s.leakGuard = leaks.NewGuard(leaks.DefaultPolicy())
	}
	if s.updater == nil {
		ch := ""
		pub := ""
		if s.providerMgr != nil {
			if cfg := s.providerMgr.ActiveConfig(); cfg != nil {
				ch = cfg.UpdateChannel
				pub = cfg.PublicKey
			}
		}
		s.updater = update.NewUpdater(ClientVersion, ch, pub, s.settings.Seed)
	}
	if s.crashRep == nil {
		s.crashRep = telemetry.NewReporter(ClientVersion)
		if s.loadedCrashOptIn != nil {
			s.crashRep.SetOptIn(*s.loadedCrashOptIn)
		}
	}
	if s.serverPool == nil {
		s.serverPool = pool.New(s.pingEngine)
	}
	if s.subRefresh == nil {
		s.subRefresh = subscription.NewRefresher(subscription.DefaultRefreshHours, s.settings.Seed)
	}
}

// SetLanguage switches backend error localization ("ru" | "en").
func (s *CoreService) SetLanguage(lang string) string {
	return i18n.SetLang(lang)
}

// GetLanguage returns the currently active backend localization ("ru" | "en").
func (s *CoreService) GetLanguage() string {
	return i18n.GetLang()
}

// GetLeakPolicy returns active DNS / IPv6 / WebRTC leak protection policy.
func (s *CoreService) GetLeakPolicy() leaks.Policy {
	s.ensurePatchModules()
	return s.leakGuard.Policy()
}

// UpdateLeakPolicy updates leak protection policy.
func (s *CoreService) UpdateLeakPolicy(p leaks.Policy) leaks.Policy {
	s.ensurePatchModules()
	s.leakGuard.UpdatePolicy(p)
	return s.leakGuard.Policy()
}

// RunLeakCheck executes DNS, IPv6, and WebRTC leak protection checks.
func (s *CoreService) RunLeakCheck() (leaks.Report, error) {
	s.ensurePatchModules()
	connected := s.engine != nil && s.engine.Status().State == state.StateConnected
	return s.leakGuard.Evaluate(context.Background(), connected)
}

// CheckForUpdates checks update_channel from Provider Config using Ed25519 signature verification.
func (s *CoreService) CheckForUpdates() (update.CheckResult, error) {
	s.ensureFeatures()
	s.ensurePatchModules()
	if s.providerMgr != nil {
		if cfg := s.providerMgr.ActiveConfig(); cfg != nil {
			s.updater.SetChannel(cfg.UpdateChannel, cfg.PublicKey)
		}
	}
	return s.updater.Check()
}

// GetCrashReportState returns opt-in toggle and exact scrubbed crash report preview.
func (s *CoreService) GetCrashReportState() telemetry.State {
	s.ensurePatchModules()
	return s.crashRep.State()
}

// SetCrashReportOptIn enables or disables privacy-first opt-in crash reporting.
func (s *CoreService) SetCrashReportOptIn(enabled bool) telemetry.State {
	s.ensurePatchModules()
	s.crashRep.SetOptIn(enabled)
	return s.crashRep.State()
}

// PreviewCrashReport returns the exact scrubbed JSON payload that will be sent when user clicks Send.
func (s *CoreService) PreviewCrashReport() (string, error) {
	s.ensurePatchModules()
	return s.crashRep.PreviewJSON()
}

// SendCrashReport transmits the scrubbed crash report manually (only if opt-in is enabled).
func (s *CoreService) SendCrashReport(endpointURL string) error {
	s.ensurePatchModules()
	return s.crashRep.SendReport(endpointURL)
}

// GetServerPool returns pool nodes with live latency, success rate, and BestNow indicator
// (redacting locked-IP addresses/URIs on output while allowing internal health checks to reach real targets).
func (s *CoreService) GetServerPool() []pool.Node {
	s.ensureFeatures()
	s.ensurePatchModules()
	s.syncPoolNodes()
	return s.redactPoolNodes(s.serverPool.Nodes())
}

// RefreshServerPoolHealth probes all servers in the pool and recomputes the BestNow server.
func (s *CoreService) RefreshServerPoolHealth() []pool.Node {
	s.ensureFeatures()
	s.ensurePatchModules()
	s.syncPoolNodes()
	return s.redactPoolNodes(s.serverPool.HealthCheckAll())
}

func (s *CoreService) redactPoolNodes(nodes []pool.Node) []pool.Node {
	if len(nodes) == 0 {
		return nodes
	}
	s.mu.RLock()
	ipLockedIDs := make(map[string]bool, len(s.profiles))
	exportLockedIDs := make(map[string]bool, len(s.profiles))
	for _, p := range s.profiles {
		if s.isSubIPLockedLocked(p.SubID) {
			ipLockedIDs[p.ID] = true
			exportLockedIDs[p.ID] = true
		} else if locked, _ := s.isSubExportLockedLocked(p.SubID); locked {
			exportLockedIDs[p.ID] = true
		}
	}
	s.mu.RUnlock()
	out := make([]pool.Node, len(nodes))
	for i, n := range nodes {
		if ipLockedIDs[n.ID] {
			addrHost := n.Address
			if idx := strings.LastIndex(addrHost, ":"); idx > 0 {
				addrHost = addrHost[:idx]
			}
			n.Name = scrubLockedProfileName(n.Name, addrHost)
			n.URI = ""
			n.Address = "IP скрыт владельцем"
		} else if exportLockedIDs[n.ID] {
			n.URI = ""
		}
		out[i] = n
	}
	return out
}

func (s *CoreService) syncPoolNodes() {
	s.mu.RLock()
	profs := append([]Profile(nil), s.profiles...)
	s.mu.RUnlock()

	nodes := make([]pool.Node, 0, len(profs))
	for _, p := range profs {
		addr := ""
		if p.Address != "" && p.Port > 0 {
			addr = fmt.Sprintf("%s:%d", p.Address, p.Port)
		}
		nodes = append(nodes, pool.Node{
			ID:        p.ID,
			Name:      p.Name,
			URI:       p.RawURI,
			Address:   addr,
			Region:    p.Country,
			LatencyMs: float64(p.LatencyMs),
		})
	}
	s.serverPool.SetNodes(nodes)
}

// GetSubscriptionHealth returns self-healing subscription cache freshness / fallback status.
func (s *CoreService) GetSubscriptionHealth() subscription.Status {
	s.ensurePatchModules()
	return s.subRefresh.Status()
}

// SelfHealRefreshSubscriptions refreshes stored remote subscriptions with 15m failure backoff
// and automatic rollback if the upstream returns empty or invalid profiles.
func (s *CoreService) SelfHealRefreshSubscriptions(force bool) (subscription.Status, error) {
	s.ensurePatchModules()
	s.mu.RLock()
	subs := append([]Subscription(nil), s.subscriptions...)
	profs := append([]Profile(nil), s.profiles...)
	s.mu.RUnlock()

	if len(subs) == 0 {
		return s.subRefresh.Status(), nil
	}
	if len(profs) > 0 && s.subRefresh.Status().ProfileCount == 0 {
		entries := make([]subscription.Entry, 0, len(profs))
		for _, p := range profs {
			entries = append(entries, subscription.Entry{ID: p.ID, Name: p.Name, RawURI: p.RawURI, Address: p.Address})
		}
		s.subRefresh.SeedCache(entries, time.Now())
	}

	_, st, err := s.subRefresh.Refresh(subs[0].URL, force, func(_ string) ([]subscription.Entry, error) {
		updated, rerr := s.RefreshSubscriptions()
		if rerr != nil {
			return nil, rerr
		}
		entries := make([]subscription.Entry, 0, len(updated))
		for _, p := range updated {
			entries = append(entries, subscription.Entry{ID: p.ID, Name: p.Name, RawURI: p.RawURI, Address: p.Address})
		}
		return entries, nil
	})
	return st, err
}
