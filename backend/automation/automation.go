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

// Config stores Auto-Connect, Auto-Update Subscription, Startup Auto-Tasks, and Notification preferences (Invariant #11/#14).
type Config struct {
	LaunchOnOSStart      bool            `json:"launchOnOsStart"`      // Start VALTIS automatically with Windows/Linux/macOS
	StartMinimized       bool            `json:"startMinimized"`       // Start hidden in system tray
	AutoConnect          AutoConnectMode `json:"autoConnect"`          // off | on | on_os_start
	AutoRefreshOnOpen    bool            `json:"autoRefreshOnOpen"`    // Refresh subscriptions automatically when app opens
	AutoPingOnOpen       bool            `json:"autoPingOnOpen"`       // Run ping test automatically when app opens
	AutoPingAfterRefresh bool            `json:"autoPingAfterRefresh"` // Run ping test automatically right after subscription refresh
	SubAutoUpdate        bool            `json:"subAutoUpdate"`        // Background auto-refresh even while VPN is connected
	SubIntervalHours     int             `json:"subIntervalHours"`     // 1..24h, default 12h +/- 2h jitter
	NotifyOnDegrade      bool            `json:"notifyOnDegrade"`      // default true
	NotifyOnSubUpdate    bool            `json:"notifyOnSubUpdate"`    // default true
	NotifyOnConnectError bool            `json:"notifyOnConnectError"` // default true
	Seed                 int64           `json:"seed"`
	SchemaVer            int             `json:"schemaVer,omitempty"` // 2 = v1.5.0 startup auto-task defaults applied
	Locked               bool            `json:"locked,omitempty"`
}

// DefaultConfig returns safe automation defaults.
func DefaultConfig() Config {
	return Config{
		LaunchOnOSStart:      false,
		StartMinimized:       false,
		AutoConnect:          AutoConnectOff,
		AutoRefreshOnOpen:    false,
		AutoPingOnOpen:       true,
		AutoPingAfterRefresh: true,
		SubAutoUpdate:        true,
		SubIntervalHours:     DefaultSubIntervalHours,
		NotifyOnDegrade:      true,
		NotifyOnSubUpdate:    true,
		NotifyOnConnectError: true,
		Seed:                 42,
		SchemaVer:            2,
	}
}

// Normalize clamps automation config values into valid bounds.
func (c *Config) Normalize() {
	switch c.AutoConnect {
	case AutoConnectOff, AutoConnectOnLaunch, AutoConnectOnOSStart:
	default:
		c.AutoConnect = AutoConnectOff
	}
	if c.AutoConnect == AutoConnectOnOSStart {
		c.LaunchOnOSStart = true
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
	if c.SchemaVer < 2 {
		c.SchemaVer = 2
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

// Update saves automation settings and synchronizes OS startup registration.
func (m *Manager) Update(next Config) (Config, error) {
	return m.UpdateWithCmd(next, "")
}

// UpdateWithCmd atomically updates execCmd, config, and OS startup registration under m.mu without replacing the Manager pointer.
func (m *Manager) UpdateWithCmd(next Config, execCmd string) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Locked {
		return m.cfg, errors.New("automation: locked by provider policy")
	}
	// Preserve caller's explicit AutoPingOnOpen/AutoPingAfterRefresh booleans even when caller sends SchemaVer==0 (09m3).
	if next.SchemaVer == 0 {
		next.SchemaVer = 2
	}
	next.Normalize()
	if execCmd != "" {
		m.execCmd = execCmd
	}
	if next.LaunchOnOSStart || next.AutoConnect == AutoConnectOnOSStart {
		if err := m.registrar.Enable("ValtisNext", m.execCmd); err != nil {
			return m.cfg, err
		}
	} else {
		if err := m.registrar.Disable("ValtisNext"); err != nil {
			return m.cfg, err
		}
	}
	next.Locked = m.cfg.Locked
	m.cfg = next
	return m.cfg, nil
}

// ApplyProviderPolicy sets provider automation rules, synchronizes OS startup, and applies optional lock (Invariant #11/#14).
func (m *Manager) ApplyProviderPolicy(cfg Config, locked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cfg.SchemaVer == 0 {
		cfg.SchemaVer = 2
	}
	cfg.Normalize()
	if m.registrar != nil {
		if cfg.LaunchOnOSStart || cfg.AutoConnect == AutoConnectOnOSStart {
			if m.execCmd != "" {
				_ = m.registrar.Enable("ValtisNext", m.execCmd)
			}
		} else {
			_ = m.registrar.Disable("ValtisNext")
		}
	}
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
