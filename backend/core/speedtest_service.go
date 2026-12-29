package core

import (
	"context"
	"errors"
	"strings"

	"valtis-next/backend/speedtest"
	"valtis-next/backend/state"
)

func (s *CoreService) ensureSpeedRunner() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.speedRunner == nil {
		s.speedRunner = speedtest.NewRunner(speedtest.DefaultConfig())
	}
}

// RunFullSpeedTest executes 10 MB download + 5 MB upload + 10 ping probes through the active VPN tunnel (if connected).
func (s *CoreService) RunFullSpeedTest() (speedtest.Result, error) {
	s.ensureSpeedRunner()
	s.ensureDiagnostics()
	proxyURL := ""
	if s.engine != nil && s.engine.Status().State == state.StateConnected {
		// Uses active HTTP/SOCKS5 inbound with auth when in proxy/mixed mode, or empty (OS TUN) when in TUN mode (13m2)!
		proxyURL = s.activeLocalSubscriptionProxyURL()
	}
	s.mu.Lock()
	if s.speedCancel != nil {
		s.speedCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.speedRunSeq++
	mySeq := s.speedRunSeq
	s.speedCancel = cancel
	proto := s.settings.PreferredProto
	srvName := "Direct"
	targetID := strings.TrimSpace(s.runningProfileID)
	if targetID == "" {
		targetID = strings.TrimSpace(s.activeProfileID)
	}
	for _, p := range s.profiles {
		if p.ID == targetID {
			if locked, reason := s.isSubSpeedTestLockedLocked(p.SubID); locked {
				cancel()
				if s.speedRunSeq == mySeq {
					s.speedCancel = nil
				}
				s.mu.Unlock()
				return speedtest.Result{}, errors.New(reason)
			}
			proto = p.Protocol
			srvName = p.Name
			if s.isSubIPLockedLocked(p.SubID) {
				srvName = scrubLockedProfileName(srvName, p.Address)
			}
			break
		}
	}
	s.mu.Unlock()

	res, err := s.speedRunner.Run(ctx, proto, srvName, proxyURL)
	s.mu.Lock()
	if s.speedRunSeq == mySeq {
		s.speedCancel = nil
	}
	s.mu.Unlock()
	if err == nil && s.diagStats != nil {
		s.diagStats.RecordSpeed(res.DownloadMbps)
	}
	return res, err
}

// CancelFullSpeedTest aborts an active Download/Upload speed test immediately.
func (s *CoreService) CancelFullSpeedTest() bool {
	s.mu.Lock()
	cancel := s.speedCancel
	s.speedCancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// GetSpeedTestHistory returns the last 5 full speed test results (newest first).
func (s *CoreService) GetSpeedTestHistory() []speedtest.Result {
	s.ensureSpeedRunner()
	return s.speedRunner.History()
}
