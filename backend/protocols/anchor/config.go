package anchor

import (
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"strings"
)

const (
	TypeName         = "valtis-anchor"
	MaxPaddingBudget = 0.15
	DefaultSeed      = int64(42)
	LowBatteryCutoff = 20
)

// Config configures the VALTIS-ANCHOR sing-box CustomOutbound.
// Seed is read from Config.Seed (or --seed) and passed into rand.New(rand.NewSource(seed))
// inside KeepAliveScheduler and TransportSession padding sampler.
type Config struct {
	Server           string  `json:"server"`
	ServerPort       uint16  `json:"server_port"`
	ServerPublicKey  string  `json:"server_public_key"`
	Transport        string  `json:"transport"` // "tcp" | "quic"
	Seed             int64   `json:"seed"`
	BudgetPadding    float64 `json:"budget_padding"` // default 0.06, forced to 0 in battery mode
	BatteryMode      bool    `json:"battery_mode"`
	BatteryPercent   int     `json:"battery_percent"` // 0 = unknown; 1..19 auto-enables battery mode
	Cascade          bool    `json:"cascade"`
	HandshakeTimeout int     `json:"handshake_timeout_ms,omitempty"`
}

// RegisterFlags binds --seed, --budget-padding, and --battery-mode onto a FlagSet.
func (c *Config) RegisterFlags(fs *flag.FlagSet) {
	fs.Int64Var(&c.Seed, "seed", DefaultSeed, "Deterministic PRNG seed for ANCHOR keep-alive jitter and padding")
	fs.Float64Var(&c.BudgetPadding, "budget-padding", 0.06, "Max light padding overhead in normal mode (0.00..0.15)")
	fs.BoolVar(&c.BatteryMode, "battery-mode", false, "Force low-power mode (0% shaping overhead, relaxed keep-alive)")
}

// EffectiveBatterySaver returns true when --battery-mode is set or battery is below 20%.
func (c *Config) EffectiveBatterySaver() bool {
	return c.BatteryMode || (c.BatteryPercent > 0 && c.BatteryPercent < LowBatteryCutoff)
}

// NormalizeAndValidate checks ANCHOR configuration invariants.
func (c *Config) NormalizeAndValidate() error {
	c.Server = strings.TrimSpace(c.Server)
	if c.Server == "" {
		return errors.New("anchor: server address is required")
	}
	if c.ServerPort == 0 {
		c.ServerPort = 443
	}
	c.Transport = strings.ToLower(strings.TrimSpace(c.Transport))
	if c.Transport == "" {
		c.Transport = "tcp"
	}
	if c.Transport != "tcp" && c.Transport != "quic" {
		return fmt.Errorf("anchor: unsupported transport %q (expected tcp or quic)", c.Transport)
	}
	if c.BudgetPadding < 0 || c.BudgetPadding > MaxPaddingBudget {
		return fmt.Errorf("anchor: budget_padding %.3f out of range [0.00, %.2f]", c.BudgetPadding, MaxPaddingBudget)
	}
	if c.HandshakeTimeout <= 0 {
		c.HandshakeTimeout = 3000
	}
	if _, err := c.DecodeServerPublicKey(); err != nil {
		return err
	}
	return nil
}

// DecodeServerPublicKey decodes the 32-byte server static X25519 Noise_NK public key.
func (c *Config) DecodeServerPublicKey() ([]byte, error) {
	raw := strings.TrimSpace(c.ServerPublicKey)
	if raw == "" {
		return nil, errors.New("anchor: server_public_key is required")
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.StdEncoding, base64.RawStdEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("anchor: server_public_key must be 32-byte base64/base64url X25519 key")
}
