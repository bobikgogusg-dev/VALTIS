package core

import (
	"sync"
	"testing"
	"time"

	"valtis-next/backend/state"
)

func TestNotificationRateLimitAndDefaults(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))

	def := svc.GetNotificationSettings()
	if !def.ToastInApp || !def.WindowsNative || !def.SoundEffects || def.SoundPreset != "glass" || !def.TrayNotifications {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	// Updating with ToastInApp=false and SoundEffects=false must strictly respect user choice.
	updated := svc.UpdateNotificationSettings(NotificationSettings{
		ToastInApp:         false,
		WindowsNative:      true,
		SoundEffects:       false,
		TrayNotifications:  true,
		NotifyConnect:      true,
		NotifyDisconnect:   true,
		NotifyErrors:       true,
		NotifySubscription: true,
		NotifyDegradation:  true,
		SoundPreset:        "soft",
	})
	if updated.ToastInApp || updated.SoundEffects || updated.SoundPreset != "soft" {
		t.Fatalf("expected ToastInApp=false, SoundEffects=false, SoundPreset=soft respected, got %+v", updated)
	}
	// Re-enable ToastInApp for the subsequent emission assertions below
	updated.ToastInApp = true
	svc.UpdateNotificationSettings(updated)

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	svc.mu.Lock()
	svc.notifyNow = func() time.Time { return now }
	svc.mu.Unlock()

	var mu sync.Mutex
	var nativeCalls []string
	var toastCalls []string
	done := make(chan struct{}, 10)

	AttachNativeNotifier(svc, func(id, title, body string) error {
		mu.Lock()
		nativeCalls = append(nativeCalls, title+":"+body)
		mu.Unlock()
		done <- struct{}{}
		return nil
	})
	AttachEventEmitter(svc, func(name string, data any) {
		if name == "valtis:notification" {
			mu.Lock()
			toastCalls = append(toastCalls, name)
			mu.Unlock()
		}
	})

	// 1st connect -> sent
	svc.NotifyUser("connect", "Подключено", "Германия")
	<-done

	// 2nd connect within 10s -> rate-limited for native, still emitted to toast
	now = now.Add(10 * time.Second)
	svc.NotifyUser("connect", "Подключено", "Финляндия")
	time.Sleep(40 * time.Millisecond)

	// Different type ("error") -> NOT blocked by "connect" bucket
	svc.NotifyUser("error", "Ошибка", "timeout")
	<-done

	// 3rd connect after 31s -> allowed again
	now = now.Add(25 * time.Second)
	svc.NotifyUser("connect", "Подключено", "Франция")
	<-done

	mu.Lock()
	defer mu.Unlock()
	if len(toastCalls) != 4 {
		t.Fatalf("expected 4 in-app toasts, got %d", len(toastCalls))
	}
	if len(nativeCalls) != 3 {
		t.Fatalf("expected 3 native notifications (1 rate-limited), got %d: %v", len(nativeCalls), nativeCalls)
	}
}

func TestTopFastestProfilesOrder(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.mu.Lock()
	svc.profiles = []Profile{
		{ID: "p1", Name: "Slow", LatencyMs: 420},
		{ID: "p2", Name: "Fast", LatencyMs: 48},
		{ID: "p3", Name: "Unchecked", LatencyMs: 0},
		{ID: "p4", Name: "Mid", LatencyMs: 95},
		{ID: "p5", Name: "Fastest", LatencyMs: 32},
		{ID: "p6", Name: "Extra", LatencyMs: 150},
	}
	svc.mu.Unlock()

	top := svc.GetTopFastestProfiles(5)
	if len(top) != 5 {
		t.Fatalf("expected 5 profiles, got %d", len(top))
	}
	if top[0].ID != "p5" || top[1].ID != "p2" || top[2].ID != "p4" {
		t.Fatalf("unexpected fastest ordering: %+v", []string{top[0].ID, top[1].ID, top[2].ID})
	}
}
