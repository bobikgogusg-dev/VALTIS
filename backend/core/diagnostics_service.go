package core

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"valtis-next/backend/diagnostics"
	"valtis-next/backend/probe"
)

func (s *CoreService) ensureDiagnostics() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.diagStats == nil {
		s.diagStats = diagnostics.NewStatsTracker()
	}
}

// ExportDiagnosticsZip writes valtis-logs-YYYY-MM-DD-HH-MM.zip with all secrets redacted and returns its path.
func (s *CoreService) ExportDiagnosticsZip() (string, error) {
	s.ensureDiagnostics()
	s.ensureProbeEngine()
	outDir := ""
	s.mu.RLock()
	if s.storagePath != "" {
		outDir = filepath.Dir(s.storagePath)
	}
	settings := s.settings
	s.mu.RUnlock()

	return diagnostics.ExportLogsZip(diagnostics.ExportInput{
		OutputDir:  outDir,
		ClientLogs: []string{fmt.Sprintf("mode=%s dns=%s proto=%s", settings.Mode, settings.DNSMode, settings.ProtocolMode)},
		ProbeLogs:  probe.RecentDebugLogs(),
		CoreLogs:   s.GetLogs(),
		ConfigSnapshot: map[string]any{
			"settings": settings,
			"routing":  s.GetRoutingState().ActiveProfile,
			"dns":      s.GetDNSConfig(),
			"split":    s.GetSplitTunnel(),
		},
	})
}

// RunConnectionDiagnostics checks DNS, TCP, TLS, Protocol, 100KB Speed, and External IP.
func (s *CoreService) RunConnectionDiagnostics() diagnostics.DiagReport {
	s.ensureDiagnostics()
	s.ensureProbeEngine()
	s.ensureDNSManager()

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	dnsCfg := s.GetDNSConfig()
	activeID := s.GetActiveProfileID()
	var activeProf *Profile
	for _, p := range s.GetProfiles() {
		if p.ID == activeID || (activeID == "" && activeProf == nil) {
			cp := p
			activeProf = &cp
			break
		}
	}

	var cachedProbe *probe.ProbeResult
	if activeProf != nil {
		if res, err := s.ProbeLocation(activeProf.ID, true); err == nil {
			cachedProbe = &res
			s.diagStats.RecordLatency(res.LatencyMs, res.ProtocolWorking)
		}
	}

	return diagnostics.RunDiagnostics(ctx, diagnostics.DiagHooks{
		CheckDNS: func(context.Context) (bool, bool, string) {
			lr, err := s.RunLeakCheck()
			leak := err != nil || lr.FailClosed || lr.DNS.Status == "leak_blocked"
			return !leak, leak, strings.ToUpper(string(dnsCfg.Mode))
		},
		CheckTCP: func(context.Context) (bool, string) {
			if cachedProbe == nil {
				return false, "no server"
			}
			for _, l := range cachedProbe.Layers {
				if l.Layer == probe.LayerTCP {
					if l.Success {
						return true, fmt.Sprintf("%dms", l.LatencyMs)
					}
					return false, l.ErrorCode
				}
			}
			return cachedProbe.LocationAlive, fmt.Sprintf("%dms", cachedProbe.LatencyMs)
		},
		CheckTLS: func(context.Context) (bool, string) {
			if cachedProbe == nil {
				return false, "no server"
			}
			for _, l := range cachedProbe.Layers {
				if l.Layer == probe.LayerTLS {
					if l.Success {
						return true, fmt.Sprintf("%dms", l.LatencyMs)
					}
					return false, l.ErrorCode
				}
			}
			return false, "not run"
		},
		CheckProtocol: func(context.Context) (bool, string, string) {
			if cachedProbe == nil {
				return false, "Protocol", "no server"
			}
			return cachedProbe.ProtocolWorking, strings.ToUpper(strings.TrimPrefix(cachedProbe.Protocol, "valtis-")), cachedProbe.ProtocolDetail
		},
		CheckSpeed: func(c context.Context) (bool, float64, string) {
			if activeProf != nil {
				s.mu.RLock()
				locked, reason := s.isSubSpeedTestLockedLocked(activeProf.SubID)
				s.mu.RUnlock()
				if locked {
					return false, 0, reason
				}
			}
			sp := probe.RunSpeedTest(c, 100, s.probeOrch.Settings().ProviderEndpoint, probe.DefaultSpeedTestTimeout, s.vpnAwareDataGetFunc())
			if sp.Success {
				s.diagStats.RecordSpeed(sp.ThroughputMbps)
			}
			return sp.Success, sp.ThroughputMbps, sp.Detail
		},
	})
}

// GetHealthDashboard returns 24-hour Health Dashboard metrics (uptime %, latency graph, switches, avg speed).
func (s *CoreService) GetHealthDashboard() diagnostics.DashboardSnapshot {
	s.ensureDiagnostics()
	s.ensureAutoSwitch()
	return s.diagStats.Snapshot(s.autoSwitch.SwitchCount())
}
