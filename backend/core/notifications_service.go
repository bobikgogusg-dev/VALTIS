package core

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const notificationRateLimitWindow = 30 * time.Second

// NotificationSettings controls in-app toasts, Windows native notifications, tray alerts, and audio chimes.
type NotificationSettings struct {
	ToastInApp         bool `json:"toastInApp"`
	WindowsNative      bool `json:"windowsNative"`
	SoundEffects       bool `json:"soundEffects"`
	TrayNotifications  bool `json:"trayNotifications"`
	NotifyConnect      bool `json:"notifyConnect"`
	NotifyDisconnect   bool `json:"notifyDisconnect"`
	NotifyErrors       bool `json:"notifyErrors"`
	NotifySubscription bool `json:"notifySubscription"`
	NotifyDegradation  bool `json:"notifyDegradation"`
}

// DefaultNotificationSettings returns V4 defaults: Toast ON, Windows ON, Sound OFF, Tray ON.
func DefaultNotificationSettings() NotificationSettings {
	return NotificationSettings{
		ToastInApp:         true,
		WindowsNative:      true,
		SoundEffects:       false,
		TrayNotifications:  true,
		NotifyConnect:      true,
		NotifyDisconnect:   true,
		NotifyErrors:       true,
		NotifySubscription: true,
		NotifyDegradation:  true,
	}
}

// AttachNativeNotifier attaches the OS-level notification sender (e.g. Wails v3 NotificationService).
func AttachNativeNotifier(s *CoreService, fn func(id, title, body string) error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.nativeNotifier = fn
	s.mu.Unlock()
}

// AttachTrayRefreshHook attaches a callback invoked when connection state or top servers change.
func AttachTrayRefreshHook(s *CoreService, fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.trayRefresh = fn
	s.mu.Unlock()
}

// AttachAppQuitHook attaches a clean application exit handler triggered by Ctrl+Q in the frontend.
func AttachAppQuitHook(s *CoreService, fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.appQuit = fn
	s.mu.Unlock()
}

func (s *CoreService) ensureNotificationStateLocked() {
	if !s.notifyCfgInit {
		s.notifyCfg = DefaultNotificationSettings()
		s.notifyCfgInit = true
	}
	s.notifyCfg.ToastInApp = true
	if s.notifyLastSent == nil {
		s.notifyLastSent = make(map[string]time.Time)
	}
	if s.notifyNow == nil {
		s.notifyNow = time.Now
	}
}

// GetNotificationSettings returns current notification & sound preferences.
func (s *CoreService) GetNotificationSettings() NotificationSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureNotificationStateLocked()
	return s.notifyCfg
}

// UpdateNotificationSettings persists notification & sound preferences (in-app toast remains always enabled).
func (s *CoreService) UpdateNotificationSettings(cfg NotificationSettings) NotificationSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureNotificationStateLocked()
	cfg.ToastInApp = true
	s.notifyCfg = cfg
	s.saveToDiskLocked()
	return s.notifyCfg
}

func (s *CoreService) shouldSendNativeLocked(kind string) bool {
	if !s.notifyCfg.WindowsNative || !s.notifyCfg.TrayNotifications {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "connect", "success":
		if !s.notifyCfg.NotifyConnect {
			return false
		}
	case "disconnect":
		if !s.notifyCfg.NotifyDisconnect {
			return false
		}
	case "error":
		if !s.notifyCfg.NotifyErrors {
			return false
		}
	case "subscription":
		if !s.notifyCfg.NotifySubscription {
			return false
		}
	case "degradation", "warning", "warn":
		if !s.notifyCfg.NotifyDegradation {
			return false
		}
	}
	now := s.notifyNow()
	key := strings.ToLower(strings.TrimSpace(kind))
	if key == "" {
		key = "info"
	}
	if last, ok := s.notifyLastSent[key]; ok && now.Sub(last) < notificationRateLimitWindow {
		return false
	}
	s.notifyLastSent[key] = now
	return true
}

// NotifyUser emits an in-app toast event and (subject to settings + 30s per-type rate limit)
// triggers a native Windows notification.
func (s *CoreService) NotifyUser(kind, title, message string) {
	s.mu.Lock()
	s.ensureNotificationStateLocked()
	sendNative := s.shouldSendNativeLocked(kind)
	notifier := s.nativeNotifier
	ts := s.notifyNow()
	s.mu.Unlock()

	s.emitProbeEvent("valtis:notification", NotificationEvent{
		Kind:      kind,
		Title:     title,
		Message:   message,
		Timestamp: ts,
	})

	if sendNative && notifier != nil {
		id := fmt.Sprintf("valtis-%s-%d", strings.ToLower(kind), ts.UnixNano())
		go func() {
			_ = notifier(id, title, message)
		}()
	}
}

func (s *CoreService) triggerTrayRefresh() {
	s.mu.RLock()
	fn := s.trayRefresh
	s.mu.RUnlock()
	if fn != nil {
		go fn()
	}
}

// GetTopFastestProfiles returns up to limit servers sorted by lowest known latency (excluding dead nodes)
// for the Windows tray Quick Switch submenu.
func (s *CoreService) GetTopFastestProfiles(limit int) []Profile {
	if limit <= 0 {
		limit = 5
	}
	s.mu.RLock()
	profs := append([]Profile(nil), s.profiles...)
	s.mu.RUnlock()
	probeRes := s.GetAllProbeResults()

	if len(profs) == 0 {
		return []Profile{}
	}

	type scored struct {
		profile Profile
		lat     int
		dead    bool
		order   int
	}
	items := make([]scored, 0, len(profs))
	for i, p := range profs {
		lat := p.LatencyMs
		dead := false
		if pr, ok := probeRes[p.ID]; ok {
			if pr.LatencyMs > 0 {
				lat = pr.LatencyMs
			}
			if pr.AutoDisabled || (pr.ProtocolTested && !pr.ProtocolWorking) {
				dead = true
			}
		}
		if lat <= 0 {
			lat = 999999
		}
		pCopy := p
		if lat < 999999 {
			pCopy.LatencyMs = lat
		}
		items = append(items, scored{profile: pCopy, lat: lat, dead: dead, order: i})
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].dead != items[j].dead {
			return !items[i].dead
		}
		if items[i].lat != items[j].lat {
			return items[i].lat < items[j].lat
		}
		return items[i].order < items[j].order
	})

	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]Profile, 0, len(items))
	for _, it := range items {
		out = append(out, it.profile)
	}
	return out
}

// RequestAppQuit cleanly stops the tunnel, restores system proxy/WFP, and exits the desktop app.
func (s *CoreService) RequestAppQuit() {
	_ = s.Stop()
	s.CleanupTunnelOnExit()
	s.mu.RLock()
	quit := s.appQuit
	s.mu.RUnlock()
	if quit != nil {
		go quit()
	}
}
