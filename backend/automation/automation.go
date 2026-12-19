package automation

import (
	"errors"
	"math/rand"
	"sync"
	"time"
)

// AutoConnectMode controls automatic VPN connection behavior.
type AutoConnectMode string

const (
	AutoConnectOff       AutoConnectMode = "off"
	AutoConnectOnLaunch  AutoConnectMode = "on"
	AutoConnectOnOSStart AutoConnectMode = "on_os_start"

	MinSubIntervalHours     = 1
	MaxSubIntervalHours     = 24
	DefaultSubIntervalHours = 12
	RetryOnErrorDelay       = 15 * time.Minute
)

// Config stores Auto-Connect, Auto-Update Subscription, and Notification preferences (Invariant #11/#14).
type Config struct {
	AutoConnect           AutoConnectMode `json:"autoConnect"`           // off | on | on_os_start
	SubAutoUpdate         bool            `json:"subAutoUpdate"`         // default true
	SubIntervalHours      int             `json:"subIntervalHours"`      // 1..24h, default 12h +/- 2h jitter
	NotifyOnDegrade       bool            `json:"notifyOnDegrade"`       // default true
	NotifyOnSubUpdate     bool            `json:"notifyOnSubUpdate"`     // default true
	NotifyOnConnectError  bool            `json:"notifyOnConnectError"`  // default true
	Seed                  int64           `json:"seed"`
	Locked                bool            `json:"locked,omitempty"`
}

// DefaultConfig returns safe automation defaults.
func DefaultConfig() Config {
	return Config{
		AutoConnect:          AutoConnectOff,
		SubAutoUpdate:        true,
		SubIntervalHours:     DefaultSubIntervalHours,
		NotifyOnDegrade:      true,
		NotifyOnSubUpdate:    true,
		NotifyOnConnectError: true,
		Seed:                 42,
	}
}

// Normalize clamps automation config values into valid bounds.
func (c *Config) Normalize() {
	switch c.AutoConnect {
	case AutoConnectOff, AutoConnectOnLaunch, AutoConnectOnOSStart:
	default:
		c.AutoConnect = AutoConnectOff
	}
	if c.SubIntervalHours < MinSubIntervalHours {
		c.SubIntervalHours = MinSubIntervalHours
	}
	if c.SubIntervalHours > MaxSubIntervalHours {
		c.SubIntervalHours = MaxSubIntervalHours
	}
	if c.Seed == 0 {
		c.Seed = 42
	}
}

// StartupRegistrar abstracts Windows HKCU\...\Run registration for deterministic testing.
type StartupRegistrar interface {
	Enable(appName, command string) error
	Disable(appName string) error
	IsEnabled(appName string) bool
}

// Manager coordinates auto-connect OS startup registration and jittered subscription refresh intervals.
type Manager struct {
	mu        sync.Mutex
	cfg       Config
	rng       *rand.Rand
	registrar StartupRegistrar
	execCmd   string
}

// NewManager creates an Automation Manager.
func NewManager(cfg Config, execCmd string, registrar StartupRegistrar) *Manager {
	cfg.Normalize()
	if registrar == nil {
		registrar = defaultStartupRegistrar()
	}
	return &Manager{
		cfg:       cfg,
		rng:       rand.New(rand.NewSource(cfg.Seed)),
		registrar: registrar,
		execCmd:   execCmd,
	}
}

// Config returns the active automation configuration.
func (m *Manager) Config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Update saves automation settings and synchronizes Windows HKCU Run startup registration.
func (m *Manager) Update(next Config) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Locked {
		return m.cfg, errors.New("automation: locked by provider policy")
	}
	next.Normalize()
	if next.AutoConnect == AutoConnectOnOSStart {
		if err := m.registrar.Enable("ValtisNext", m.execCmd); err != nil {
			return m.cfg, err
		}
	} else {
		_ = m.registrar.Disable("ValtisNext")
	}
	next.Locked = m.cfg.Locked
	m.cfg = next
	return m.cfg, nil
}

// ApplyProviderPolicy sets provider automation rules and optional lock (Invariant #11/#14).
func (m *Manager) ApplyProviderPolicy(cfg Config, locked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg.Normalize()
	cfg.Locked = locked
	m.cfg = cfg
}

// NextSubRefreshDelay computes deterministic jittered delay (base +/- up to 2h; never fixed-interval).
// On error, returns 15m backoff so the client never spams the subscription server.
func (m *Manager) NextSubRefreshDelay(lastErr bool) time.Duration {
	if lastErr {
		return RetryOnErrorDelay
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	base := time.Duration(m.cfg.SubIntervalHours) * time.Hour
	maxJitter := 2 * time.Hour
	if base/3 < maxJitter {
		maxJitter = base / 3
	}
	// Uniform in [-maxJitter, +maxJitter] using seeded deterministic PRNG (Invariant #1/#4)
	delta := time.Duration((m.rng.Float64()*2.0 - 1.0) * float64(maxJitter))
	d := base + delta
	if d < 30*time.Minute {
		d = 30 * time.Minute
	}
	return d
}

// IsOSStartupEnabled queries whether the Windows HKCU Run entry is currently active.
func (m *Manager) IsOSStartupEnabled() bool {
	m.mu.Lock()
	reg := m.registrar
	m.mu.Unlock()
	return reg.IsEnabled("ValtisNext")
}
