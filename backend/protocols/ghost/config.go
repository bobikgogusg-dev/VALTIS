package ghost

import (
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"strings"
)

const (
	TypeName         = "valtis-ghost"
	MaxPaddingBudget = 0.15
	DefaultSeed      = int64(42)
)

// ChainHop describes a cascade relay hop for end-to-end encrypted multi-hop routing.
type ChainHop struct {
	Address   string `json:"address"`
	Port      uint16 `json:"port"`
	PublicKey string `json:"public_key"`
}

// Config configures the VALTIS-GHOST sing-box CustomOutbound.
// Seed is read explicitly from config (or --seed) and passed into rand.New(rand.NewSource(seed))
// inside the GMM shaper, polymorphic rotation threshold generator, and SNI donor picker.
type Config struct {
	Server          string     `json:"server"`
	ServerPort      uint16     `json:"server_port"`
	PublicKey       string     `json:"public_key"`
	PSK             string     `json:"psk"`
	SNIDonors       []string   `json:"sni_donors"`
	Seed            int64      `json:"seed"`
	BudgetPadding   float64    `json:"budget_padding"`
	BatteryMode     bool       `json:"battery_mode"` // Accepted for CLI flag parity; no-op on GHOST per spec.
	PreferAESGCM    bool       `json:"prefer_aes_gcm"`
	UDPFirst        bool       `json:"udp_first"`
	Chain           []ChainHop `json:"chain,omitempty"`
	MTU             int        `json:"mtu,omitempty"`
	HandshakeTimout int        `json:"handshake_timeout_ms,omitempty"`
}

// RegisterFlags binds --seed, --budget-padding, and --battery-mode onto a FlagSet.
func (c *Config) RegisterFlags(fs *flag.FlagSet) {
	fs.Int64Var(&c.Seed, "seed", DefaultSeed, "Deterministic PRNG seed for GHOST shaping and donor selection")
	fs.Float64Var(&c.BudgetPadding, "budget-padding", 0.10, "Max padding + jitter overhead budget (0.00..0.15)")
	fs.BoolVar(&c.BatteryMode, "battery-mode", false, "Battery mode flag (no-op for GHOST; honored by ANCHOR)")
}

// NormalizeAndValidate enforces invariants (hard <= 15% padding budget, valid keys, explicit seed).
func (c *Config) NormalizeAndValidate() error {
	c.Server = strings.TrimSpace(c.Server)
	if c.Server == "" {
		return errors.New("ghost: server address is required")
	}
	if c.ServerPort == 0 {
		c.ServerPort = 443
	}
	if c.BudgetPadding < 0 || c.BudgetPadding > MaxPaddingBudget {
		return fmt.Errorf("ghost: budget_padding %.3f out of allowed range [0.00, %.2f]", c.BudgetPadding, MaxPaddingBudget)
	}
	if c.MTU <= 0 {
		c.MTU = 1380
	}
	if c.MTU < 576 || c.MTU > 1500 {
		return fmt.Errorf("ghost: invalid mtu %d", c.MTU)
	}
	if c.HandshakeTimout <= 0 {
		c.HandshakeTimout = 1200
	}
	if len(c.SNIDonors) == 0 {
		c.SNIDonors = []string{"www.microsoft.com", "www.cloudflare.com", "www.apple.com"}
	}
	if _, err := c.DecodePSK(); err != nil {
		return err
	}
	if _, err := c.DecodeServerPublicKey(); err != nil {
		return err
	}
	return nil
}

// DecodePSK decodes a 32-byte PSK from base64url/base64 or derives 32 bytes from raw secret text if >=16 bytes.
func (c *Config) DecodePSK() ([]byte, error) {
	raw := strings.TrimSpace(c.PSK)
	if raw == "" {
		return nil, errors.New("ghost: psk is required")
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(b) >= 16 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) >= 16 {
		return b, nil
	}
	if len(raw) >= 16 {
		return []byte(raw), nil
	}
	return nil, errors.New("ghost: psk must be at least 16 bytes")
}

// DecodeServerPublicKey decodes the 32-byte X25519 server public key.
func (c *Config) DecodeServerPublicKey() ([]byte, error) {
	raw := strings.TrimSpace(c.PublicKey)
	if raw == "" {
		return nil, errors.New("ghost: server public_key is required")
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.StdEncoding, base64.RawStdEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("ghost: server public_key must be 32-byte base64/base64url X25519 key")
}
