package probe

import "time"

// Wails event channel names for real-time streaming probe updates.
const (
	EventProbePartial   = "probe:partial"
	EventProbeComplete  = "probe:complete"
	EventProbeCancelled = "probe:cancelled"
)

// ProbeMode identifies which speed/depth tier produced a result.
type ProbeMode string

const (
	ModeQuick ProbeMode = "quick"
	ModeFull  ProbeMode = "full"
	ModeSpeed ProbeMode = "speed"
)

// ProbePartialEvent streams each finished quick-ping location or full-probe layer to the UI immediately.
type ProbePartialEvent struct {
	BatchID     uint64       `json:"batchId,omitempty"`
	RunToken    string       `json:"runToken,omitempty"`
	LocationID  string       `json:"locationId"`
	Name        string       `json:"name,omitempty"`
	Mode        ProbeMode    `json:"mode"`
	Layer       LayerName    `json:"layer,omitempty"`
	Step        int          `json:"step,omitempty"`
	TotalSteps  int          `json:"totalSteps,omitempty"`
	LayerResult *LayerResult `json:"layerResult,omitempty"`
	QuickResult *QuickResult `json:"quickResult,omitempty"`
	ProbeResult *ProbeResult `json:"probeResult,omitempty"`
	Done        int          `json:"done,omitempty"`
	Total       int          `json:"total,omitempty"`
	Timestamp   time.Time    `json:"timestamp"`
}

// ProbeCompleteEvent signals completion of a quick batch or full single-location probe.
type ProbeCompleteEvent struct {
	BatchID     uint64       `json:"batchId,omitempty"`
	RunToken    string       `json:"runToken,omitempty"`
	LocationID  string       `json:"locationId,omitempty"`
	Mode        ProbeMode    `json:"mode"`
	FinalHealth Health       `json:"finalHealth,omitempty"`
	Result      *ProbeResult `json:"result,omitempty"`
	Done        int          `json:"done,omitempty"`
	Total       int          `json:"total,omitempty"`
	ElapsedMs   int64        `json:"elapsedMs"`
	Timestamp   time.Time    `json:"timestamp"`
}

// ProbeCancelledEvent signals clean user cancellation (< 100ms); cancelled locations become unknown, not fail.
type ProbeCancelledEvent struct {
	BatchID    uint64    `json:"batchId,omitempty"`
	RunToken   string    `json:"runToken,omitempty"`
	LocationID string    `json:"locationId,omitempty"`
	Mode       ProbeMode `json:"mode"`
	Timestamp  time.Time `json:"timestamp"`
}
