package subscription

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSubscriptionSelfHealingRollbackAndBackoff(t *testing.T) {
	r := NewRefresher(12, 42)
	base := time.Unix(1700000000, 0)
	r.nowFn = func() time.Time { return base }

	// 1. Deterministic 12h +/- 2h jitter (never fixed 12h)
	d := r.NextRefreshInterval()
	if d < 10*time.Hour || d > 14*time.Hour {
		t.Fatalf("refresh interval out of 12h +/- 2h range: %v", d)
	}

	// 2. Successful initial refresh
	good := []Entry{{ID: "1", Name: "PL-1", RawURI: "valtis-aegis://11111111-2222-3333-4444-555555555555@1.2.3.4:443?psk=xyz", Address: "1.2.3.4"}}
	got, st, err := r.Refresh("https://sub.example/u", false, func(_ string) ([]Entry, error) {
		return good, nil
	})
	if err != nil || len(got) != 1 || st.State != "fresh" {
		t.Fatalf("initial refresh failed: got=%v st=%+v err=%v", got, st, err)
	}

	// Advance 5 minutes -> verify "обновлено 5 мин назад"
	r.nowFn = func() time.Time { return base.Add(5 * time.Minute) }
	st5 := r.Status()
	if !strings.Contains(st5.SummaryRU, "обновлено 5 мин назад") {
		t.Fatalf("unexpected 5m summary: %q", st5.SummaryRU)
	}

	// 3. Empty/corrupted refresh after 3 hours -> rollback preserves previous good cache!
	r.nowFn = func() time.Time { return base.Add(3 * time.Hour) }
	afterEmpty, stErr, err := r.Refresh("https://sub.example/u", false, func(_ string) ([]Entry, error) {
		return []Entry{}, nil
	})
	if !errors.Is(err, ErrEmptySubscription) || len(afterEmpty) != 1 || afterEmpty[0].ID != "1" {
		t.Fatalf("expected rollback to previous cache on empty sub, got=%v err=%v", afterEmpty, err)
	}
	if stErr.State != "cached_fallback" || !strings.Contains(stErr.SummaryRU, "ошибка, использую кэш 3 ч") {
		t.Fatalf("unexpected fallback status: %+v", stErr)
	}

	// 4. Retry within 15-minute cooldown does NOT spam the server
	calls := 0
	r.nowFn = func() time.Time { return base.Add(3*time.Hour + 5*time.Minute) }
	_, _, err = r.Refresh("https://sub.example/u", false, func(_ string) ([]Entry, error) {
		calls++
		return good, nil
	})
	if !errors.Is(err, ErrRateLimitedRetry) || calls != 0 {
		t.Fatalf("expected 15m backoff without calling server, calls=%d err=%v", calls, err)
	}

	// 5. After 15 minutes cooldown expires, fetch runs and recovers cleanly
	r.nowFn = func() time.Time { return base.Add(3*time.Hour + 16*time.Minute) }
	_, stRec, err := r.Refresh("https://sub.example/u", false, func(_ string) ([]Entry, error) {
		calls++
		return good, nil
	})
	if err != nil || calls != 1 || stRec.State != "fresh" {
		t.Fatalf("expected clean recovery after 15m backoff, calls=%d st=%+v err=%v", calls, stRec, err)
	}
}
