package apex

import (
	"errors"
	"flag"
	"fmt"
	"strings"
)

const (
	TypeName          = "valtis-apex"
	ModeNative        = "native"
	ModeCompat        = "compat"
	DefaultSeed       = int64(42)
	MinFailureQuorum  = 3
	MinDwellMs        = 1500
	MaxDwellMs        = 5000
	MaxPaddingBudget  = 0.15
)

// Config configures the VALTIS-APEX sing-box CustomOutbound meta-controller.
// Seed is read explicitly from Config.Seed (or --seed) and passed into rand.New(rand.NewSource(seed))
// for deterministic anti-probing dwell delays, probe padding, and cooldown backoffs.
type Config struct {
	Mode          string   `json:"mode"`   // "native" | "compat"
	Ladder        []string `json:"ladder"` // ordered outbound tags/protocols
	CascadeTag    string   `json:"cascade_tag,omitempty"`
	Seed          int64    `json:"seed"`
	BudgetPadding float64  `json:"budget_padding"`
	BatteryMode   bool     `json:"battery_mode"`
	FailureQuorum int      `json:"failure_quorum,omitempty"`
}

// RegisterFlags binds --seed, --budget-padding, and --battery-mode onto a FlagSet.
func (c *Config) RegisterFlags(fs *flag.FlagSet) {
	fs.Int64Var(&c.Seed, "seed", DefaultSeed, "Deterministic PRNG seed for APEX anti-probing switch hysteresis")
	fs.Float64Var(&c.BudgetPadding, "budget-padding", 0.10, "Max padding overhead propagated to child transports (0.00..0.15)")
	fs.BoolVar(&c.BatteryMode, "battery-mode", false, "Propagate low-power mode to ANCHOR tier")
}

// DefaultLadder returns the canonical fallback ladder for native or compat mode.
func DefaultLadder(mode string) []string {
	if mode == ModeCompat {
		return []string{"vless-reality", "hysteria2"}
	}
	return []string{"valtis-ghost", "valtis-anchor", "vless-reality", "hysteria2", "cascade"}
}

// NormalizeAndValidate enforces mode, ladder, quorum, and budget invariants.
func (c *Config) NormalizeAndValidate() error {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode == "" {
		c.Mode = ModeNative
	}
	if c.Mode != ModeNative && c.Mode != ModeCompat {
		return fmt.Errorf("apex: unsupported mode %q (expected native or compat)", c.Mode)
	}
	if c.BudgetPadding < 0 || c.BudgetPadding > MaxPaddingBudget {
		return fmt.Errorf("apex: budget_padding %.3f out of [0.00, %.2f]", c.BudgetPadding, MaxPaddingBudget)
	}
	if c.FailureQuorum < MinFailureQuorum {
		c.FailureQuorum = MinFailureQuorum
	}
	if len(c.Ladder) == 0 {
		c.Ladder = DefaultLadder(c.Mode)
	}
	if c.Mode == ModeCompat {
		filtered := make([]string, 0, len(c.Ladder))
		for _, tier := range c.Ladder {
			t := strings.ToLower(strings.TrimSpace(tier))
			if t == "valtis-ghost" || t == "valtis-anchor" || t == "ghost" || t == "anchor" {
				continue
			}
			if t != "" {
				filtered = append(filtered, t)
			}
		}
		if len(filtered) == 0 {
			return errors.New("apex: compat mode ladder has no standard transports")
		}
		c.Ladder = filtered
	}
	return nil
}
