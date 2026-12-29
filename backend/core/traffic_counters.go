package core

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

const (
	MaxCustomTrafficCounters = 3
	maxTrackedLocationStats  = 256
)

// LocationTrafficStat stores cumulative VPN-only tunnel bytes for one server location.
type LocationTrafficStat struct {
	ProfileID     string `json:"profileId"`
	Name          string `json:"name"`
	DownloadBytes int64  `json:"downloadBytes"`
	UploadBytes   int64  `json:"uploadBytes"`
	UpdatedAt     int64  `json:"updatedAt"`
}

// CustomTrafficCounter tracks cumulative tunnel traffic under a user-chosen label (up to 3 counters).
type CustomTrafficCounter struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DownloadBytes int64  `json:"downloadBytes"`
	UploadBytes   int64  `json:"uploadBytes"`
	Paused        bool   `json:"paused,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	ResetAt       int64  `json:"resetAt"`
}

// TrafficCountersStore is persisted inside the DPAPI-encrypted storage file.
type TrafficCountersStore struct {
	TotalDownloadBytes int64                          `json:"totalDownloadBytes"`
	TotalUploadBytes   int64                          `json:"totalUploadBytes"`
	TotalResetAt       int64                          `json:"totalResetAt"`
	Custom             []CustomTrafficCounter         `json:"custom"`
	PerLocation        map[string]LocationTrafficStat `json:"perLocation,omitempty"`
}

// TrafficCountersState is the live snapshot returned to React UI (Happ/Incy-style header widget).
type TrafficCountersState struct {
	UpBps                   int64                  `json:"upBps"`
	DownBps                 int64                  `json:"downBps"`
	SessionDownBytes        int64                  `json:"sessionDownBytes"`
	SessionUpBytes          int64                  `json:"sessionUpBytes"`
	DirectDownBytes         int64                  `json:"directDownBytes,omitempty"`
	DirectUpBytes           int64                  `json:"directUpBytes,omitempty"`
	ActiveProfileID         string                 `json:"activeProfileId,omitempty"`
	ActiveLocationDownBytes int64                  `json:"activeLocationDownBytes,omitempty"`
	ActiveLocationUpBytes   int64                  `json:"activeLocationUpBytes,omitempty"`
	TotalDownloadBytes      int64                  `json:"totalDownloadBytes"`
	TotalUploadBytes        int64                  `json:"totalUploadBytes"`
	TotalResetAt            int64                  `json:"totalResetAt"`
	MaxCustom               int                    `json:"maxCustom"`
	Custom                  []CustomTrafficCounter `json:"custom"`
	DownHistoryBps          []int64                `json:"downHistoryBps"`
	UpHistoryBps            []int64                `json:"upHistoryBps"`
}

func defaultTrafficCountersStore() TrafficCountersStore {
	return TrafficCountersStore{
		TotalResetAt: time.Now().Unix(),
		Custom:       []CustomTrafficCounter{},
		PerLocation:  map[string]LocationTrafficStat{},
	}
}

func newTrafficCounterID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "tc-" + hex.EncodeToString(b[:])
}

func (s *CoreService) ensureTrafficStoreLocked() {
	if !s.trafficStoreInit {
		s.trafficStore = defaultTrafficCountersStore()
		s.trafficStoreInit = true
	}
	if s.trafficStore.Custom == nil {
		s.trafficStore.Custom = []CustomTrafficCounter{}
	}
	if len(s.trafficStore.Custom) > MaxCustomTrafficCounters {
		s.trafficStore.Custom = s.trafficStore.Custom[:MaxCustomTrafficCounters]
	}
	if s.trafficStore.PerLocation == nil {
		s.trafficStore.PerLocation = map[string]LocationTrafficStat{}
	}
}

// sampleAndAccumulateTraffic atomically samples live engine metrics and computes session byte deltas
// under trafficSampleMu so concurrent 1.5s UI polls can NEVER process out-of-order samples or double-count totals.
func (s *CoreService) sampleAndAccumulateTraffic(forceFlush bool) Metrics {
	s.trafficSampleMu.Lock()
	defer s.trafficSampleMu.Unlock()

	var m Metrics
	if s.engine != nil {
		m = s.engine.Metrics()
	}
	s.accumulateTrafficDelta(m.TotalUp, m.TotalDown, m.UpBps, m.DownBps, forceFlush)
	s.mu.RLock()
	if m.State == "CONNECTED" || m.State == "CONNECTING" || m.State == "RECONNECTING" {
		m.RunningProfileID = s.runningProfileID
	}
	s.mu.RUnlock()
	return m
}

// accumulateTrafficDelta updates cumulative lifetime & active custom counters from session byte totals.
// Session counter resets ONLY occur when trafficSessionGen advances on connect/disconnect (never on stale/lower reads).
func (s *CoreService) accumulateTrafficDelta(sessionUp, sessionDown, upBps, downBps int64, forceFlush bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureTrafficStoreLocked()

	if sessionUp < 0 {
		sessionUp = 0
	}
	if sessionDown < 0 {
		sessionDown = 0
	}

	var deltaUp, deltaDown int64
	if s.trafficSessionGen != s.lastTrackedSessionGen {
		// Explicit new tunnel session generation
		s.lastTrackedSessionGen = s.trafficSessionGen
		s.lastTrackedSessionUp = 0
		s.lastTrackedSessionDown = 0
	}
	if sessionUp > s.lastTrackedSessionUp {
		deltaUp = sessionUp - s.lastTrackedSessionUp
		s.lastTrackedSessionUp = sessionUp
	}
	if sessionDown > s.lastTrackedSessionDown {
		deltaDown = sessionDown - s.lastTrackedSessionDown
		s.lastTrackedSessionDown = sessionDown
	}

	changed := false
	if deltaUp > 0 || deltaDown > 0 {
		s.trafficStore.TotalUploadBytes += deltaUp
		s.trafficStore.TotalDownloadBytes += deltaDown
		for i := range s.trafficStore.Custom {
			if s.trafficStore.Custom[i].Paused {
				continue
			}
			s.trafficStore.Custom[i].UploadBytes += deltaUp
			s.trafficStore.Custom[i].DownloadBytes += deltaDown
		}
		locID := strings.TrimSpace(s.runningProfileID)
		if locID == "" {
			locID = strings.TrimSpace(s.activeProfileID)
		}
		if locID != "" {
			st := s.trafficStore.PerLocation[locID]
			st.ProfileID = locID
			if st.Name == "" {
				for _, p := range s.profiles {
					if p.ID == locID {
						name := p.Name
						if s.isSubIPLockedLocked(p.SubID) {
							name = scrubLockedProfileName(name, p.Address)
						}
						st.Name = name
						break
					}
				}
			}
			st.UploadBytes += deltaUp
			st.DownloadBytes += deltaDown
			st.UpdatedAt = time.Now().Unix()
			s.trafficStore.PerLocation[locID] = st
			if len(s.trafficStore.PerLocation) > maxTrackedLocationStats {
				var oldestKey string
				var oldestTS int64 = 1<<62 - 1
				for k, v := range s.trafficStore.PerLocation {
					if k == locID {
						continue
					}
					if v.UpdatedAt < oldestTS {
						oldestTS = v.UpdatedAt
						oldestKey = k
					}
				}
				if oldestKey != "" {
					delete(s.trafficStore.PerLocation, oldestKey)
				}
			}
		}
		changed = true
	}

	if upBps >= 0 && downBps >= 0 {
		s.downHistoryBps = append(s.downHistoryBps, downBps)
		s.upHistoryBps = append(s.upHistoryBps, upBps)
		if len(s.downHistoryBps) > 24 {
			s.downHistoryBps = s.downHistoryBps[len(s.downHistoryBps)-24:]
		}
		if len(s.upHistoryBps) > 24 {
			s.upHistoryBps = s.upHistoryBps[len(s.upHistoryBps)-24:]
		}
	}

	if changed {
		s.trafficDirty = true
	}

	now := time.Now()
	if s.trafficDirty && (forceFlush || s.lastTrafficPersist.IsZero() || now.Sub(s.lastTrafficPersist) >= 25*time.Second) {
		if err := s.saveToDiskLockedErr(); err == nil {
			s.lastTrafficPersist = now
			s.trafficDirty = false
		}
	}
}

func (s *CoreService) resetSessionTrafficBaseline() {
	s.trafficSampleMu.Lock()
	defer s.trafficSampleMu.Unlock()
	s.mu.Lock()
	s.trafficSessionGen++
	s.lastTrackedSessionGen = s.trafficSessionGen
	s.lastTrackedSessionUp = 0
	s.lastTrackedSessionDown = 0
	s.mu.Unlock()
}

// GetTrafficCounters returns live session speed, cumulative lifetime bytes, sparkline history,
// and up to 3 custom user-named traffic counters.
func (s *CoreService) GetTrafficCounters() TrafficCountersState {
	m := s.sampleAndAccumulateTraffic(false)

	s.mu.RLock()
	defer s.mu.RUnlock()
	customCopy := make([]CustomTrafficCounter, len(s.trafficStore.Custom))
	copy(customCopy, s.trafficStore.Custom)
	downHist := append([]int64(nil), s.downHistoryBps...)
	upHist := append([]int64(nil), s.upHistoryBps...)
	var activeLocDown, activeLocUp int64
	activeLocID := strings.TrimSpace(s.runningProfileID)
	if activeLocID == "" {
		activeLocID = strings.TrimSpace(s.activeProfileID)
	}
	if activeLocID != "" && s.trafficStore.PerLocation != nil {
		if ls, ok := s.trafficStore.PerLocation[activeLocID]; ok {
			activeLocDown = ls.DownloadBytes
			activeLocUp = ls.UploadBytes
		}
	}
	return TrafficCountersState{
		UpBps:                   m.UpBps,
		DownBps:                 m.DownBps,
		SessionDownBytes:        m.TotalDown,
		SessionUpBytes:          m.TotalUp,
		DirectDownBytes:         m.DirectDown,
		DirectUpBytes:           m.DirectUp,
		ActiveProfileID:         activeLocID,
		ActiveLocationDownBytes: activeLocDown,
		ActiveLocationUpBytes:   activeLocUp,
		TotalDownloadBytes:      s.trafficStore.TotalDownloadBytes,
		TotalUploadBytes:        s.trafficStore.TotalUploadBytes,
		TotalResetAt:            s.trafficStore.TotalResetAt,
		MaxCustom:               MaxCustomTrafficCounters,
		Custom:                  customCopy,
		DownHistoryBps:          downHist,
		UpHistoryBps:            upHist,
	}
}

// GetLocationTraffic returns cumulative VPN-only download and upload bytes recorded for a specific profile ID.
func (s *CoreService) GetLocationTraffic(profileID string) LocationTrafficStat {
	_ = s.sampleAndAccumulateTraffic(false)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.trafficStore.PerLocation == nil {
		return LocationTrafficStat{ProfileID: profileID}
	}
	if st, ok := s.trafficStore.PerLocation[strings.TrimSpace(profileID)]; ok {
		return st
	}
	return LocationTrafficStat{ProfileID: profileID}
}

// CreateCustomTrafficCounter adds a new custom user-named traffic counter (up to 3 total).
func (s *CoreService) CreateCustomTrafficCounter(name string) (TrafficCountersState, error) {
	_ = s.sampleAndAccumulateTraffic(false)
	clean := strings.TrimSpace(name)
	if clean == "" {
		return s.GetTrafficCounters(), errors.New("укажите название счетчика")
	}
	if len([]rune(clean)) > 48 {
		clean = string([]rune(clean)[:48])
	}
	s.mu.Lock()
	s.ensureTrafficStoreLocked()
	if len(s.trafficStore.Custom) >= MaxCustomTrafficCounters {
		s.mu.Unlock()
		return s.GetTrafficCounters(), errors.New("можно создать не более 3 пользовательских счетчиков")
	}
	now := time.Now().Unix()
	s.trafficStore.Custom = append(s.trafficStore.Custom, CustomTrafficCounter{
		ID:        newTrafficCounterID(),
		Name:      clean,
		CreatedAt: now,
		ResetAt:   now,
	})
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetTrafficCounters(), nil
}

// RenameCustomTrafficCounter updates the display name of an existing custom traffic counter.
func (s *CoreService) RenameCustomTrafficCounter(id, name string) (TrafficCountersState, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return s.GetTrafficCounters(), errors.New("название счетчика не может быть пустым")
	}
	if len([]rune(clean)) > 48 {
		clean = string([]rune(clean)[:48])
	}
	s.mu.Lock()
	s.ensureTrafficStoreLocked()
	found := false
	for i := range s.trafficStore.Custom {
		if s.trafficStore.Custom[i].ID == id {
			s.trafficStore.Custom[i].Name = clean
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetTrafficCounters(), errors.New("счетчик не найден")
	}
	return s.GetTrafficCounters(), nil
}

// ToggleCustomTrafficCounterPause pauses or resumes byte accumulation on one custom traffic counter.
func (s *CoreService) ToggleCustomTrafficCounterPause(id string) (TrafficCountersState, error) {
	_ = s.sampleAndAccumulateTraffic(false)
	s.mu.Lock()
	s.ensureTrafficStoreLocked()
	found := false
	for i := range s.trafficStore.Custom {
		if s.trafficStore.Custom[i].ID == id {
			s.trafficStore.Custom[i].Paused = !s.trafficStore.Custom[i].Paused
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetTrafficCounters(), errors.New("счетчик не найден")
	}
	return s.GetTrafficCounters(), nil
}

// ResetTrafficCounter zeroes either the main cumulative counter ("total") or a specific custom counter ID.
func (s *CoreService) ResetTrafficCounter(id string) (TrafficCountersState, error) {
	_ = s.sampleAndAccumulateTraffic(false)
	s.mu.Lock()
	s.ensureTrafficStoreLocked()
	now := time.Now().Unix()
	if id == "" || id == "total" {
		s.trafficStore.TotalDownloadBytes = 0
		s.trafficStore.TotalUploadBytes = 0
		s.trafficStore.TotalResetAt = now
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetTrafficCounters(), nil
	}
	found := false
	for i := range s.trafficStore.Custom {
		if s.trafficStore.Custom[i].ID == id {
			s.trafficStore.Custom[i].DownloadBytes = 0
			s.trafficStore.Custom[i].UploadBytes = 0
			s.trafficStore.Custom[i].ResetAt = now
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetTrafficCounters(), errors.New("счетчик не найден")
	}
	return s.GetTrafficCounters(), nil
}

// DeleteCustomTrafficCounter deletes one custom traffic counter by ID.
func (s *CoreService) DeleteCustomTrafficCounter(id string) (TrafficCountersState, error) {
	s.mu.Lock()
	s.ensureTrafficStoreLocked()
	next := make([]CustomTrafficCounter, 0, len(s.trafficStore.Custom))
	found := false
	for _, c := range s.trafficStore.Custom {
		if c.ID == id {
			found = true
			continue
		}
		next = append(next, c)
	}
	if found {
		s.trafficStore.Custom = next
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetTrafficCounters(), errors.New("счетчик не найден")
	}
	return s.GetTrafficCounters(), nil
}
