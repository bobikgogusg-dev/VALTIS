package probe

import "fmt"

// Health classifies a location into GREEN, YELLOW, or RED strictly requiring Protocol workability.
type Health string

const (
	HealthGreen  Health = "GREEN"
	HealthYellow Health = "YELLOW"
	HealthRed    Health = "RED"
)

// Score evaluates location health according to strict protocol-first rules:
//   - GREEN  = Protocol.Success && Latency < 100ms && SuccessRate >= 95%
//   - YELLOW = Protocol.Success && (Latency >= 100ms || SuccessRate 70..95%)
//     (working 400-800ms routes stay YELLOW, NEVER RED/AutoDisabled!)
//   - RED    = !Protocol.Success || SuccessRate < 70% || consecutiveFails >= 3
func Score(protoOK bool, latencyMs int, successRatePct float64, consecutiveFails int) (Health, string) {
	if !protoOK {
		return HealthRed, "protocol_fail"
	}
	if consecutiveFails >= 3 {
		return HealthRed, "3_consecutive_failures"
	}
	if successRatePct < 70.0 {
		return HealthRed, fmt.Sprintf("low_success_rate_%.0f%%", successRatePct)
	}
	if latencyMs < 100 && successRatePct >= 95.0 {
		return HealthGreen, "healthy"
	}
	if latencyMs > 300 {
		return HealthYellow, fmt.Sprintf("high_latency_%dms", latencyMs)
	}
	if latencyMs >= 100 {
		return HealthYellow, fmt.Sprintf("elevated_latency_%dms", latencyMs)
	}
	return HealthYellow, fmt.Sprintf("degraded_success_rate_%.0f%%", successRatePct)
}
