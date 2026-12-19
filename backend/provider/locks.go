package provider

import (
	"fmt"
	"strings"

	"valtis-next/backend/packet"
)

// LockInfo describes why a setting is locked by the active provider remote config.
type LockInfo struct {
	Key    string `json:"key"`
	Value  any    `json:"value"`
	Reason string `json:"reason"`
}

// BuildPacketPolicy converts provider locked_settings and packet defaults into a concrete
// base TuningConfig + enforced Constraints + UI-visible lock explanations.
func BuildPacketPolicy(cfg *RemoteConfig) (*packet.TuningConfig, packet.Constraints, []LockInfo) {
	cons := packet.DefaultConstraints()
	if cfg == nil {
		return nil, cons, nil
	}
	base := packet.DefaultTuningConfig()
	if cfg.PacketDefaults != nil {
		base = *cfg.PacketDefaults
	}
	if cfg.PacketConstraints != nil {
		cons = *cfg.PacketConstraints
		if cons.Locked == nil {
			cons.Locked = map[string]bool{}
		}
		if cons.LockReasons == nil {
			cons.LockReasons = map[string]string{}
		}
	}

	brandName := cfg.Brand.Name
	if brandName == "" {
		brandName = "провайдер"
	}

	locks := make([]LockInfo, 0, len(cfg.LockedSettings))
	for rawKey, val := range cfg.LockedSettings {
		k := strings.ToLower(strings.TrimSpace(rawKey))
		reason := fmt.Sprintf("Зафиксировано политикой провайдера %s", brandName)
		if r := cons.LockReasons[k]; r != "" {
			reason = r
		}
		switch k {
		case "mtu":
			if f, ok := asFloat(val); ok {
				base.MTU = int(f)
				cons.Locked["mtu"] = true
				cons.LockReasons["mtu"] = reason
			}
		case "padding_budget":
			if f, ok := asFloat(val); ok {
				base.PaddingBudget = f
				cons.Locked["padding_budget"] = true
				cons.LockReasons["padding_budget"] = reason
			}
		case "jitter_budget_ms":
			if f, ok := asFloat(val); ok {
				base.JitterBudgetMs = int(f)
				cons.Locked["jitter_budget_ms"] = true
				cons.LockReasons["jitter_budget_ms"] = reason
			}
		case "fragmentation":
			if s, ok := val.(string); ok {
				base.Fragmentation = s
				cons.Locked["fragmentation"] = true
				cons.LockReasons["fragmentation"] = reason
			}
		case "utls_fingerprint":
			if s, ok := val.(string); ok {
				base.UTLSFingerprint = s
				cons.Locked["utls_fingerprint"] = true
				cons.LockReasons["utls_fingerprint"] = reason
			}
		case "tcp_mss_clamping":
			if s, ok := val.(string); ok {
				base.TCPMSSClamping = s
				cons.Locked["tcp_mss_clamping"] = true
				cons.LockReasons["tcp_mss_clamping"] = reason
			}
		case "sni_pool":
			cons.Locked["sni_pool"] = true
			cons.AllowUserSNIExtend = false
			cons.LockReasons["sni_pool"] = reason
		default:
			cons.Locked[k] = true
			cons.LockReasons[k] = reason
		}
		locks = append(locks, LockInfo{Key: k, Value: val, Reason: reason})
	}
	base.Normalize()
	return &base, cons, locks
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}
