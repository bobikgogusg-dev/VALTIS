package subscription

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"
)

const (
	DefaultRefreshHours = 12
	RefreshJitterHours  = 2
	RetryBackoff        = 15 * time.Minute
)

var (
	ErrEmptySubscription = errors.New("subscription: refreshed bundle is empty or has no valid profiles")
	ErrRateLimitedRetry  = errors.New("subscription: retry backoff active (15m cooldown)")
)

// Entry is a lightweight validated profile record stored in the self-healing cache.
type Entry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	RawURI  string `json:"rawUri"`
	Address string `json:"address"`
}

// Status reports human-readable subscription health ("обновлено 5 мин назад", "ошибка, использую кэш 3 ч").
type Status struct {
	State              string `json:"state"` // "fresh" | "cached_fallback" | "idle"
	ProfileCount       int    `json:"profileCount"`
	LastUpdatedUnix    int64  `json:"lastUpdatedUnix,omitempty"`
	NextRetryAfterUnix int64  `json:"nextRetryAfterUnix,omitempty"`
	LastError          string `json:"lastError,omitempty"`
	SummaryRU          string `json:"summaryRu"`
	SummaryEN          string `json:"summaryEn"`
}

// FetchFunc fetches and parses a subscription URL into validated entries.
type FetchFunc func(url string) ([]Entry, error)

// Refresher manages jittered 12h +/- 2h subscription auto-refresh, 15m failure backoff,
// and automatic rollback to the previous valid cache if a refresh returns empty/corrupt data.
type Refresher struct {
	mu              sync.Mutex
	intervalHours   int
	rng             *rand.Rand
	nowFn           func() time.Time
	cached          []Entry
	lastUpdated     time.Time
	lastError       string
	nextRetryAfter  time.Time
}

// NewRefresher creates a deterministic self-healing subscription refresher.
func NewRefresher(intervalHours int, seed int64) *Refresher {
	if intervalHours < 1 {
		intervalHours = DefaultRefreshHours
	}
	if seed == 0 {
		seed = 42
	}
	return &Refresher{
		intervalHours: intervalHours,
		rng:           rand.New(rand.NewSource(seed)),
		nowFn:         time.Now,
	}
}

// SeedCache initializes the refresher with previously persisted valid entries.
func (r *Refresher) SeedCache(entries []Entry, updatedAt time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cached = append([]Entry(nil), entries...)
	r.lastUpdated = updatedAt
}

// NextRefreshInterval returns a deterministic jittered delay: intervalHours +/- 2h (never fixed interval).
func (r *Refresher) NextRefreshInterval() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	baseSec := int64(r.intervalHours * 3600)
	jitterSpan := int64(RefreshJitterHours * 3600)
	if jitterSpan >= baseSec/2 {
		jitterSpan = baseSec / 4
	}
	offset := r.rng.Int63n(jitterSpan*2) - jitterSpan
	return time.Duration(baseSec+offset) * time.Second
}

// ValidateEntries enforces minimum 1 valid profile (supports standard URIs, JSON/Clash configs, and hidden-IP profiles).
func ValidateEntries(entries []Entry) error {
	if len(entries) == 0 {
		return ErrEmptySubscription
	}
	validCount := 0
	for _, e := range entries {
		if strings.TrimSpace(e.ID) != "" && (strings.Contains(e.RawURI, "://") || strings.TrimSpace(e.Name) != "" || strings.TrimSpace(e.Address) != "") {
			validCount++
		}
	}
	if validCount == 0 {
		return ErrEmptySubscription
	}
	return nil
}

// Refresh executes a self-healing subscription fetch with 15-minute error backoff and automatic rollback.
// If force is false and a recent failure occurred within 15 minutes, returns cached entries without spamming the server.
func (r *Refresher) Refresh(url string, force bool, fetch FetchFunc) ([]Entry, Status, error) {
	r.mu.Lock()
	now := r.nowFn()
	if !force && !r.nextRetryAfter.IsZero() && now.Before(r.nextRetryAfter) {
		cachedCopy := append([]Entry(nil), r.cached...)
		st := r.statusLocked(now)
		r.mu.Unlock()
		return cachedCopy, st, ErrRateLimitedRetry
	}
	r.mu.Unlock()

	fresh, err := fetch(url)
	if err == nil {
		err = ValidateEntries(fresh)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	now = r.nowFn()

	if err != nil {
		// Rollback / preserve cache and enforce 15-minute retry backoff
		r.lastError = err.Error()
		r.nextRetryAfter = now.Add(RetryBackoff)
		cachedCopy := append([]Entry(nil), r.cached...)
		return cachedCopy, r.statusLocked(now), err
	}

	r.cached = append([]Entry(nil), fresh...)
	r.lastUpdated = now
	r.lastError = ""
	r.nextRetryAfter = time.Time{}
	return append([]Entry(nil), r.cached...), r.statusLocked(now), nil
}

// Status returns current Russian and English subscription freshness / fallback status.
func (r *Refresher) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.statusLocked(r.nowFn())
}

func (r *Refresher) statusLocked(now time.Time) Status {
	st := Status{
		State:        "idle",
		ProfileCount: len(r.cached),
		LastError:    r.lastError,
	}
	if !r.lastUpdated.IsZero() {
		st.LastUpdatedUnix = r.lastUpdated.Unix()
	}
	if !r.nextRetryAfter.IsZero() {
		st.NextRetryAfterUnix = r.nextRetryAfter.Unix()
	}

	ageRU, ageEN := formatAge(now, r.lastUpdated)
	switch {
	case r.lastError != "" && len(r.cached) > 0:
		st.State = "cached_fallback"
		st.SummaryRU = fmt.Sprintf("ошибка, использую кэш %s", ageRU)
		st.SummaryEN = fmt.Sprintf("error, using cache from %s ago", ageEN)
	case !r.lastUpdated.IsZero() && len(r.cached) > 0:
		st.State = "fresh"
		st.SummaryRU = fmt.Sprintf("обновлено %s назад", ageRU)
		st.SummaryEN = fmt.Sprintf("updated %s ago", ageEN)
	default:
		st.SummaryRU = "подписки еще не обновлялись"
		st.SummaryEN = "subscriptions not refreshed yet"
	}
	return st
}

func formatAge(now, past time.Time) (string, string) {
	if past.IsZero() {
		return "0 мин", "0m"
	}
	d := now.Sub(past)
	if d < time.Minute {
		return "< 1 мин", "< 1m"
	}
	if d < time.Hour {
		m := int(d.Minutes())
		return fmt.Sprintf("%d мин", m), fmt.Sprintf("%dm", m)
	}
	h := int(d.Hours())
	return fmt.Sprintf("%d ч", h), fmt.Sprintf("%dh", h)
}
