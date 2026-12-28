package ping

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"time"
)

const (
	TypeICMP       = "icmp"
	TypeTCP        = "tcp"
	TypeTLS        = "tls"
	TypeProtocol   = "protocol"
	TypeThroughput = "throughput"

	MinIntervalSec     = 5
	MaxIntervalSec     = 300
	DefaultIntervalSec = 30
	DefaultTimeoutMs   = 3000
	DefaultProbes      = 3
	MinJitterFraction  = 0.15
)

// AllPingTypes lists every supported probe type in VALTIS_NEXT.
var AllPingTypes = []string{TypeICMP, TypeTCP, TypeTLS, TypeProtocol, TypeThroughput}

// ErrPingTypeBlockedByProvider is returned when a provider remote config forbids the requested probe type.
var ErrPingTypeBlockedByProvider = errors.New("ping: probe type is blocked by provider policy")

// Config controls ping scheduling, probe type, endpoint, and provider-enforced restrictions.
// Every interval is jittered deterministically via Seed (Invariant #1 and #4: zero fixed heartbeats).
type Config struct {
	Type           string          `json:"type"`
	IntervalSec    int             `json:"intervalSec"`
	JitterFraction float64         `json:"jitterFraction"`
	TimeoutMs      int             `json:"timeoutMs"`
	Probes         int             `json:"probes"`
	Endpoint       string          `json:"endpoint"`
	ThroughputURL  string          `json:"throughputUrl"`
	SNIDonor       string          `json:"sniDonor"`
	Seed           int64           `json:"seed"`
	AllowedTypes   []string        `json:"allowedTypes"`
	LockedFields   map[string]bool `json:"lockedFields,omitempty"`
}

// DefaultConfig returns safe VALTIS_NEXT ping defaults with mandatory anti-heartbeat jitter.
func DefaultConfig() Config {
	return Config{
		Type:           TypeTCP,
		IntervalSec:    DefaultIntervalSec,
		JitterFraction: 0.25,
		TimeoutMs:      DefaultTimeoutMs,
		Probes:         DefaultProbes,
		Endpoint:       "",
		ThroughputURL:  "",
		SNIDonor:       "www.microsoft.com",
		Seed:           42,
		AllowedTypes:   append([]string(nil), AllPingTypes...),
		LockedFields:   map[string]bool{},
	}
}

// Normalize clamps fields to valid bounds and guarantees non-zero jitter.
func (c *Config) Normalize() {
	c.Type = strings.ToLower(strings.TrimSpace(c.Type))
	if !slices.Contains(AllPingTypes, c.Type) {
		c.Type = TypeTCP
	}
	if c.IntervalSec < MinIntervalSec {
		c.IntervalSec = MinIntervalSec
	}
	if c.IntervalSec > MaxIntervalSec {
		c.IntervalSec = MaxIntervalSec
	}
	if math.IsNaN(c.JitterFraction) || math.IsInf(c.JitterFraction, 0) || c.JitterFraction < MinJitterFraction {
		c.JitterFraction = MinJitterFraction
	}
	if c.JitterFraction > 0.50 {
		c.JitterFraction = 0.50
	}
	if c.TimeoutMs < 500 {
		c.TimeoutMs = 500
	}
	if c.TimeoutMs > 15000 {
		c.TimeoutMs = 15000
	}
	if c.Probes < 1 {
		c.Probes = DefaultProbes
	}
	if c.Probes > 9 {
		c.Probes = 9
	}
	if c.Seed == 0 {
		c.Seed = 42
	}
	if len(c.AllowedTypes) == 0 {
		c.AllowedTypes = append([]string(nil), AllPingTypes...)
	}
	if c.SNIDonor == "" {
		c.SNIDonor = "www.microsoft.com"
	}
}

// Validate checks whether the requested Type is permitted by provider AllowedTypes.
func (c Config) Validate() error {
	if !slices.Contains(AllPingTypes, strings.ToLower(strings.TrimSpace(c.Type))) {
		return fmt.Errorf("ping: unsupported type %q", c.Type)
	}
	if !c.IsTypeAllowed(c.Type) {
		return fmt.Errorf("%w: %s", ErrPingTypeBlockedByProvider, c.Type)
	}
	return nil
}

// IsTypeAllowed reports whether a given ping type is enabled under provider policy.
func (c Config) IsTypeAllowed(probeType string) bool {
	if len(c.AllowedTypes) == 0 {
		return true
	}
	want := strings.ToLower(strings.TrimSpace(probeType))
	for _, a := range c.AllowedTypes {
		if strings.ToLower(strings.TrimSpace(a)) == want {
			return true
		}
	}
	return false
}

// ApplyProviderPolicy merges provider constraints onto a base or user Config per Invariant #11.
func (c Config) ApplyProviderPolicy(allowedTypes []string, providerEndpoint string, locked map[string]bool) Config {
	out := c
	out.AllowedTypes = append([]string(nil), c.AllowedTypes...)
	out.LockedFields = nil
	out.Normalize()
	if len(allowedTypes) > 0 {
		clean := make([]string, 0, len(allowedTypes))
		for _, t := range allowedTypes {
			tl := strings.ToLower(strings.TrimSpace(t))
			if slices.Contains(AllPingTypes, tl) && !slices.Contains(clean, tl) {
				clean = append(clean, tl)
			}
		}
		if len(clean) > 0 {
			out.AllowedTypes = clean
		} else {
			// Fail-closed: non-empty unrecognized allowlist must not silently re-open all types (03m19)
			out.AllowedTypes = []string{TypeTCP}
		}
		if !out.IsTypeAllowed(out.Type) {
			out.Type = out.AllowedTypes[0]
		}
	} else {
		// Provider cleared restrictions: restore full default list
		out.AllowedTypes = append([]string(nil), AllPingTypes...)
	}
	if providerEndpoint != "" && (out.Endpoint == "" || (locked != nil && locked["ping_endpoint"])) {
		out.Endpoint = providerEndpoint
	}
	if len(locked) > 0 {
		out.LockedFields = make(map[string]bool, len(locked))
		for k, v := range locked {
			out.LockedFields[k] = v
		}
	} else {
		out.LockedFields = map[string]bool{}
	}
	return out
}

// NextInterval returns a deterministically jittered delay around IntervalSec so pings never emit
// a fixed-interval heartbeat pattern (Invariant #1 and #4).
func (c Config) NextInterval(rng *rand.Rand) time.Duration {
	cp := c
	cp.Normalize()
	if rng == nil {
		// Non-fixed fallback seed when caller omits stateful rng (never a constant heartbeat!)
		rng = rand.New(rand.NewSource(cp.Seed ^ time.Now().UnixNano()))
	}
	base := float64(cp.IntervalSec) * float64(time.Second)
	span := base * cp.JitterFraction
	offset := (rng.Float64()*2.0 - 1.0) * span
	d := time.Duration(base + offset)
	if d < time.Duration(MinIntervalSec)*time.Second {
		d = time.Duration(MinIntervalSec) * time.Second
	}
	return d
}
