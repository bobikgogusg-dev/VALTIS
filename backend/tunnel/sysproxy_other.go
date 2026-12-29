//go:build !windows && !darwin && !linux

package tunnel

import (
	"fmt"
	"strings"
	"sync"
)

// ProxySnapshot captures pre-existing OS proxy settings.
type ProxySnapshot struct {
	Enable        uint32
	Server        string
	Override      string
	AutoConfigURL string
	AutoDetect    bool
	RawFlags      uint32
}

// SystemProxyStore abstracts OS proxy settings.
type SystemProxyStore interface {
	Read() (ProxySnapshot, error)
	Write(snap ProxySnapshot) error
}

type noopProxyStore struct {
	cur ProxySnapshot
}

func (s *noopProxyStore) Read() (ProxySnapshot, error)  { return s.cur, nil }
func (s *noopProxyStore) Write(sn ProxySnapshot) error  { s.cur = sn; return nil }

// SystemProxyManager manages OS system proxy application and restoration on non-Windows platforms.
type SystemProxyManager struct {
	mu          sync.Mutex
	store       SystemProxyStore
	applied     bool
	appliedAddr string
	hasSnapshot bool
	snapshot    ProxySnapshot
}

func NewSystemProxyManager(store SystemProxyStore) *SystemProxyManager {
	if store == nil {
		store = &noopProxyStore{}
	}
	return &SystemProxyManager{store: store}
}

func (m *SystemProxyManager) Apply(proxyAddr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasSnapshot {
		if snap, err := m.store.Read(); err == nil {
			m.snapshot = snap
		}
		m.hasSnapshot = true
	}
	if err := m.store.Write(ProxySnapshot{Enable: 1, Server: proxyAddr}); err != nil {
		return fmt.Errorf("tunnel: failed to apply system proxy: %w", err)
	}
	m.applied = true
	m.appliedAddr = proxyAddr
	return nil
}

func (m *SystemProxyManager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.applied {
		return nil
	}
	if cur, rerr := m.store.Read(); rerr == nil {
		curSrv := strings.TrimSpace(cur.Server)
		appliedSrv := strings.TrimSpace(m.appliedAddr)
		if cur.Enable != 0 && curSrv != "" && appliedSrv != "" && !strings.EqualFold(curSrv, appliedSrv) {
			m.applied = false
			m.appliedAddr = ""
			m.hasSnapshot = false
			return nil
		}
	}
	if err := m.store.Write(m.snapshot); err != nil {
		return fmt.Errorf("tunnel: failed to restore system proxy: %w", err)
	}
	m.applied = false
	m.appliedAddr = ""
	m.hasSnapshot = false
	return nil
}

func (m *SystemProxyManager) IsApplied() (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied, m.appliedAddr
}

func (m *SystemProxyManager) VerifyLive(expectedAddr string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied && strings.EqualFold(strings.TrimSpace(m.appliedAddr), strings.TrimSpace(expectedAddr))
}

func ReadSystemProxyState() (bool, string, error) {
	return false, "", nil
}
