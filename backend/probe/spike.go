package probe

import (
	"fmt"
	"strings"
)

// SpikeAction controls how VALTIS reacts when a sudden latency spike is detected.
type SpikeAction string

const (
	SpikeActionRecheck SpikeAction = "recheck"   // Default: run 1 quick confirmation probe and mark result
	SpikeActionMark    SpikeAction = "mark_only" // Mark spike immediately without extra traffic
	SpikeActionOff     SpikeAction = "off"       // Ignore latency spikes

	DefaultSpikeDeltaMs = 80
	MinSpikeDeltaMs     = 20
	MaxSpikeDeltaMs     = 2000

	DefaultSpikeRatio = 2.0
	MinSpikeRatio     = 1.2
	MaxSpikeRatio     = 10.0

	minRatioSpikeAbsDeltaMs = 25 // Prevents false positives on tiny latencies (e.g. 5ms -> 12ms)
)

// SpikeActionInfo describes a ping spike handling mode for Settings and (i) info dialogs.
type SpikeActionInfo struct {
	ID          SpikeAction `json:"id"`
	Name        string      `json:"name"`
	Recommended bool        `json:"recommended"`
	Summary     string      `json:"summary"`
	Details     string      `json:"details"`
}

// NormalizeSpikeAction clamps unknown values to the recommended auto-recheck mode.
func NormalizeSpikeAction(raw string) SpikeAction {
	switch SpikeAction(strings.ToLower(strings.TrimSpace(raw))) {
	case SpikeActionRecheck:
		return SpikeActionRecheck
	case SpikeActionMark:
		return SpikeActionMark
	case SpikeActionOff:
		return SpikeActionOff
	default:
		return SpikeActionRecheck
	}
}

// SpikeActionCatalog returns all selectable ping spike handling policies with clear explanations.
func SpikeActionCatalog() []SpikeActionInfo {
	return []SpikeActionInfo{
		{
			ID:          SpikeActionRecheck,
			Name:        "Перепроверять и помечать",
			Recommended: true,
			Summary:     "Делает 1 быструю перепроверку: сглаживает разовый выброс или подтверждает реальный скачок.",
			Details:     "Если задержка резко выросла относительно прошлого пинга или разброса проб, VALTIS сразу делает 1 повторный замер по тому же туннелю. Если скачок был случайным (например, переключение вышки LTE), показывается нормальный пинг с мягкой пометкой «перепроверено». Если высокий пинг подтвердился, локация помечается оранжевым бейджем «Скачок».",
		},
		{
			ID:          SpikeActionMark,
			Name:        "Только помечать",
			Recommended: false,
			Summary:     "Сразу ставит бейдж «Скачок» без дополнительных сетевых запросов.",
			Details:     "Экономит трафик и время: при резком скачке задержки VALTIS не делает повторный запрос, а сразу выделяет локацию бейджем «Скачок» с разницей в миллисекундах и подробной подсказкой при наведении.",
		},
		{
			ID:          SpikeActionOff,
			Name:        "Выключено",
			Recommended: false,
			Summary:     "Не отслеживать и не помечать скачки задержки.",
			Details:     "Показывает только итоговую цифру задержки без сравнения с прошлыми замерами, без меток нестабильности и без автоперепроверки.",
		},
	}
}

// SpikeDetection holds the deterministic result of evaluating a latency sample against baseline and jitter.
type SpikeDetection struct {
	Detected   bool
	Source     string // "baseline" | "intra_probe"
	BaselineMs int
	PeakMs     int
	DeltaMs    int
	Reason     string
}

// SpikeRecheckOutcome is the final state after running 1 confirmation recheck probe.
type SpikeRecheckOutcome struct {
	FinalMs   int
	Recovered bool
	PeakMs    int
	DeltaMs   int
	Reason    string
}

// DetectPingSpike checks whether curMs represents a genuine latency spike relative to prevMs
// (baseline jump) or intra-probe variance (rawProbes / jitterMs).
func DetectPingSpike(prevMs, curMs int, rawProbes []int, jitterMs int, cfg Settings) SpikeDetection {
	cfg.Normalize()
	if cfg.SpikeAction == SpikeActionOff || curMs <= 0 {
		return SpikeDetection{}
	}

	// 1. Sudden jump compared to previous known baseline for this location
	if prevMs > 0 && curMs > prevMs {
		delta := curMs - prevMs
		ratio := float64(curMs) / float64(prevMs)
		if delta >= cfg.SpikeDeltaMs || (delta >= minRatioSpikeAbsDeltaMs && ratio >= cfg.SpikeRatio) {
			return SpikeDetection{
				Detected:   true,
				Source:     "baseline",
				BaselineMs: prevMs,
				PeakMs:     curMs,
				DeltaMs:    delta,
				Reason:     fmt.Sprintf("Скачок пинга: %dms -> %dms (+%dms, x%.1f)", prevMs, curMs, delta, ratio),
			}
		}
	}

	// 2. Intra-probe spike (one probe jumped sharply above median or jitter exceeded threshold)
	if len(rawProbes) >= 2 {
		minP, maxP := rawProbes[0], rawProbes[0]
		for _, p := range rawProbes[1:] {
			if p > 0 && (minP <= 0 || p < minP) {
				minP = p
			}
			if p > maxP {
				maxP = p
			}
		}
		if minP > 0 && maxP > curMs {
			intraDelta := maxP - curMs
			if intraDelta >= cfg.SpikeDeltaMs || jitterMs >= cfg.SpikeDeltaMs {
				return SpikeDetection{
					Detected:   true,
					Source:     "intra_probe",
					BaselineMs: curMs,
					PeakMs:     maxP,
					DeltaMs:    intraDelta,
					Reason:     fmt.Sprintf("Нестабильный пинг (скачок внутри проб: медиана %dms, пик %dms, jitter %dms)", curMs, maxP, jitterMs),
				}
			}
		}
	}

	return SpikeDetection{}
}

// EvaluateSpikeRecheck decides whether a single confirmation recheck smoothed out a transient spike
// or confirmed sustained high latency.
func EvaluateSpikeRecheck(det SpikeDetection, initialMs, recheckMs int, recheckOK bool, cfg Settings) SpikeRecheckOutcome {
	cfg.Normalize()
	if !recheckOK || recheckMs <= 0 {
		return SpikeRecheckOutcome{
			FinalMs:   initialMs,
			Recovered: false,
			PeakMs:    max(det.PeakMs, initialMs),
			DeltaMs:   det.DeltaMs,
			Reason:    fmt.Sprintf("%s (перепроверка не улучшила результат)", det.Reason),
		}
	}

	base := det.BaselineMs
	peak := max(det.PeakMs, initialMs)

	// Check if the recheck dropped back into normal range relative to baseline (or confirmed healthy median on intra-probe spike)
	recovered := false
	if det.Source == "intra_probe" && base > 0 {
		newDelta := recheckMs - base
		newRatio := float64(recheckMs) / float64(base)
		if recheckMs < peak && newDelta < cfg.SpikeDeltaMs && !(newDelta >= minRatioSpikeAbsDeltaMs && newRatio >= cfg.SpikeRatio) {
			recovered = true
		}
	} else if base > 0 {
		newDelta := recheckMs - base
		newRatio := float64(recheckMs) / float64(base)
		if recheckMs < initialMs && newDelta < cfg.SpikeDeltaMs && !(newDelta >= minRatioSpikeAbsDeltaMs && newRatio >= cfg.SpikeRatio) {
			recovered = true
		}
	} else if recheckMs+cfg.SpikeDeltaMs <= initialMs {
		recovered = true
	}

	if recovered {
		delta := peak - recheckMs
		if base > 0 && peak > base {
			delta = peak - base
		}
		return SpikeRecheckOutcome{
			FinalMs:   recheckMs,
			Recovered: true,
			PeakMs:    peak,
			DeltaMs:   delta,
			Reason:    fmt.Sprintf("Разовый скачок %dms -> %dms после перепроверки (сглажен)", peak, recheckMs),
		}
	}

	// Confirmed spike: report the fresh recheck latency and keep PeakMs / DeltaMs consistent (peak jump from baseline)
	confirmedPeak := max(peak, recheckMs)
	confirmedDelta := det.DeltaMs
	if base > 0 && confirmedPeak > base {
		confirmedDelta = confirmedPeak - base
	}
	return SpikeRecheckOutcome{
		FinalMs:   recheckMs,
		Recovered: false,
		PeakMs:    confirmedPeak,
		DeltaMs:   confirmedDelta,
		Reason:    fmt.Sprintf("Скачок подтвержден перепроверкой (%dms -> %dms, пик %dms)", max(base, initialMs), recheckMs, confirmedPeak),
	}
}
