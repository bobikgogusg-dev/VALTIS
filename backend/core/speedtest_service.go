package core

import (
	"context"
	"fmt"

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
	s.mu.Lock()
	if s.speedCancel != nil {
		s.speedCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.speedCancel = cancel
	proxyURL := ""
	proto := s.settings.PreferredProto
	srvName := "Direct"
	if s.engine != nil && s.engine.Status().State == state.StateConnected {
		port := s.settings.MixedPort
		if port <= 0 {
			port = 2080
		}
		proxyURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	for _, p := range s.profiles {
		if p.ID == s.activeProfileID {
			proto = p.Protocol
			srvName = p.Name
			break
		}
	}
	s.mu.Unlock()

	res, err := s.speedRunner.Run(ctx, proto, srvName, proxyURL)
	s.mu.Lock()
	s.speedCancel = nil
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
