package core

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/autoswitch"
)

const (
	notificationRateLimitWindow = 30 * time.Second
	maxCustomSoundBytes         = 2 * 1024 * 1024 // 2 MB strict upload cap
	maxCustomSoundB64InputLen   = (maxCustomSoundBytes*4)/3 + 256
)

var soundFileOpMu sync.Mutex

// NotificationSettings controls in-app toasts, Windows native notifications, tray alerts,
// custom templates, DND mode, sound presets, volume, and per-event custom audio files.
type NotificationSettings struct {
	ToastInApp         bool              `json:"toastInApp"`
	WindowsNative      bool              `json:"windowsNative"`
	SoundEffects       bool              `json:"soundEffects"`
	TrayNotifications  bool              `json:"trayNotifications"`
	NotifyConnect      bool              `json:"notifyConnect"`
	NotifyDisconnect   bool              `json:"notifyDisconnect"`
	NotifyErrors       bool              `json:"notifyErrors"`
	NotifySubscription bool              `json:"notifySubscription"`
	NotifyDegradation  bool              `json:"notifyDegradation"`
	SoundPreset        string            `json:"soundPreset,omitempty"`      // "glass" (default) | "soft" | "minimal" | "tech" | "classic" | "silent"
	SoundVolume        int               `json:"soundVolume"`                // 0..100 (default 70; no omitempty so 0% persists cleanly)
	CustomSounds       map[string]string `json:"customSounds,omitempty"`     // event -> stored filename in <storageDir>/sounds/
	ToastPosition      string            `json:"toastPosition,omitempty"`    // "bottom-right" | "top-right" | "bottom-left" | "top-left"
	ToastDurationSec   int               `json:"toastDurationSec,omitempty"` // 2..10 (default 4)
	DoNotDisturb       bool              `json:"doNotDisturb,omitempty"`
	CustomTemplates    map[string]string `json:"customTemplates,omitempty"` // event -> optional custom title/text template
}

// cloneNotificationSettings deep-copies maps so callers/JSON encoders never race with live s.notifyCfg maps (HIGH #6 fix).
func cloneNotificationSettings(in NotificationSettings) NotificationSettings {
	out := in
	out.CustomSounds = make(map[string]string, len(in.CustomSounds))
	for k, v := range in.CustomSounds {
		out.CustomSounds[k] = v
	}
	out.CustomTemplates = make(map[string]string, len(in.CustomTemplates))
	for k, v := range in.CustomTemplates {
		out.CustomTemplates[k] = v
	}
	return out
}

// DefaultNotificationSettings returns modern defaults: Toast ON, Windows ON, Studio Sound ON (glass), Tray ON.
func DefaultNotificationSettings() NotificationSettings {
	return NotificationSettings{
		ToastInApp:         true,
		WindowsNative:      true,
		SoundEffects:       true,
		TrayNotifications:  true,
		NotifyConnect:      true,
		NotifyDisconnect:   true,
		NotifyErrors:       true,
		NotifySubscription: true,
		NotifyDegradation:  true,
		SoundPreset:        "glass",
		SoundVolume:        70,
		CustomSounds:       map[string]string{},
		ToastPosition:      "bottom-right",
		ToastDurationSec:   4,
		DoNotDisturb:       false,
		CustomTemplates:    map[string]string{},
	}
}

func normalizeNotificationSettings(in NotificationSettings) NotificationSettings {
	out := cloneNotificationSettings(in)
	switch strings.ToLower(strings.TrimSpace(out.SoundPreset)) {
	case "glass", "minimal", "soft", "tech", "classic", "silent":
		out.SoundPreset = strings.ToLower(strings.TrimSpace(out.SoundPreset))
	default:
		out.SoundPreset = "glass"
	}
	if out.SoundVolume < 0 || out.SoundVolume > 100 {
		out.SoundVolume = 75
	}
	if out.SoundVolume == 0 && out.SoundPreset != "silent" && in.SoundPreset == "" {
		out.SoundVolume = 75
	}
	switch strings.ToLower(strings.TrimSpace(out.ToastPosition)) {
	case "bottom-right", "top-right", "bottom-left", "top-left":
		out.ToastPosition = strings.ToLower(strings.TrimSpace(out.ToastPosition))
	default:
		out.ToastPosition = "bottom-right"
	}
	if out.ToastDurationSec < 2 || out.ToastDurationSec > 10 {
		out.ToastDurationSec = 4
	}
	cleanTemplates := make(map[string]string, len(out.CustomTemplates))
	for k, v := range out.CustomTemplates {
		ek := normalizeSoundEventKey(k)
		if ek == "" {
			continue
		}
		tv := sanitizeMetadataText(v, 160)
		if tv != "" {
			cleanTemplates[ek] = tv
		}
	}
	out.CustomTemplates = cleanTemplates
	return out
}

func normalizeSoundEventKey(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "connect", "connected", "disconnect", "switch", "error", "subscription", "announcement", "degradation":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func detectAudioFormat(ext string, data []byte) (cleanExt string, mimeType string, ok bool) {
	ext = strings.ToLower(strings.TrimSpace(ext))
	switch ext {
	case ".wav":
		if len(data) >= 44 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE")) {
			return ".wav", "audio/wav", true
		}
	case ".ogg":
		if len(data) >= 27 && bytes.Equal(data[0:4], []byte("OggS")) {
			return ".ogg", "audio/ogg", true
		}
	case ".mp3":
		if len(data) >= 16 && bytes.Equal(data[0:3], []byte("ID3")) {
			return ".mp3", "audio/mpeg", true
		}
		if len(data) >= 16 && data[0] == 0xFF && (data[1]&0xE0) == 0xE0 {
			return ".mp3", "audio/mpeg", true
		}
	}
	return "", "", false
}

func (s *CoreService) customSoundsDirLocked() string {
	if s.storagePath != "" {
		return filepath.Join(filepath.Dir(s.storagePath), "sounds")
	}
	return filepath.Join(os.TempDir(), "valtis_sounds")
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
	s.notifyCfg = normalizeNotificationSettings(s.notifyCfg)
	if s.notifyLastSent == nil {
		s.notifyLastSent = make(map[string]time.Time)
	}
	if s.notifyNow == nil {
		s.notifyNow = time.Now
	}
}

// GetNotificationSettings returns a deep-copied snapshot of current notification & sound preferences.
func (s *CoreService) GetNotificationSettings() NotificationSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureNotificationStateLocked()
	return cloneNotificationSettings(s.notifyCfg)
}

// UpdateNotificationSettings persists notification & sound preferences (preserving uploaded sound file map safely).
func (s *CoreService) UpdateNotificationSettings(cfg NotificationSettings) NotificationSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureNotificationStateLocked()
	prevSounds := s.notifyCfg.CustomSounds
	norm := normalizeNotificationSettings(cfg)
	// Never let UI overwrite stored custom sound paths with arbitrary paths; keep validated map entries only.
	validatedSounds := make(map[string]string, len(prevSounds))
	for k, v := range prevSounds {
		if _, keep := norm.CustomSounds[k]; keep || len(cfg.CustomSounds) == 0 {
			validatedSounds[k] = v
		}
	}
	norm.CustomSounds = validatedSounds
	s.notifyCfg = norm
	s.saveToDiskLocked()
	return cloneNotificationSettings(s.notifyCfg)
}

// UploadCustomSound validates and stores a user-uploaded audio file (.wav/.mp3/.ogg, <= 2 MB)
// for a specific notification event inside <storageDir>/sounds/ with strict size, magic-byte, and path-traversal checks.
func (s *CoreService) UploadCustomSound(event, filename, base64Data string) (NotificationSettings, error) {
	evKey := normalizeSoundEventKey(event)
	if evKey == "" {
		return s.GetNotificationSettings(), fmt.Errorf("неизвестное событие звука %q", event)
	}
	rawName := filepath.Base(strings.TrimSpace(filename))
	if rawName == "" || rawName == "." || rawName == ".." || strings.ContainsAny(filename, `/\`) {
		return s.GetNotificationSettings(), errors.New("некорректное имя файла звука")
	}
	// MEDIUM #19 fix: enforce strict input length cap BEFORE trimming, scanning, or lowercasing!
	if len(base64Data) > maxCustomSoundB64InputLen {
		return s.GetNotificationSettings(), errors.New("файл звука превышает лимит 2 МБ")
	}
	b64 := strings.TrimSpace(base64Data)
	if idx := strings.Index(b64, ","); idx >= 0 {
		if idx > 96 {
			return s.GetNotificationSettings(), errors.New("некорректный data-URI заголовок файла звука")
		}
		if strings.HasPrefix(strings.ToLower(b64[:idx]), "data:") {
			b64 = b64[idx+1:]
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return s.GetNotificationSettings(), errors.New("не удалось декодировать файл звука (ожидается base64)")
	}
	if len(decoded) == 0 || len(decoded) > maxCustomSoundBytes {
		return s.GetNotificationSettings(), errors.New("размер аудиофайла должен быть от 1 байта до 2 МБ")
	}
	ext, _, ok := detectAudioFormat(filepath.Ext(rawName), decoded)
	if !ok {
		return s.GetNotificationSettings(), errors.New("поддерживаются только реальные аудиофайлы .wav, .mp3 или .ogg")
	}

	// MEDIUM #20 fix: serialize filesystem + map transactions so concurrent uploads/deletes can never delete a newly committed file!
	soundFileOpMu.Lock()
	defer soundFileOpMu.Unlock()

	s.mu.Lock()
	s.ensureNotificationStateLocked()
	dir := s.customSoundsDirLocked()
	s.mu.Unlock()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s.GetNotificationSettings(), fmt.Errorf("не удалось создать каталог звуков: %w", err)
	}
	storedName := fmt.Sprintf("sound_%s%s", evKey, ext)
	fullPath := filepath.Join(dir, storedName)
	if err := WriteFileAtomic(fullPath, decoded, 0o600); err != nil {
		return s.GetNotificationSettings(), fmt.Errorf("не удалось сохранить звук: %w", err)
	}

	s.mu.Lock()
	s.ensureNotificationStateLocked()
	if prev, ok := s.notifyCfg.CustomSounds[evKey]; ok && prev != "" && prev != storedName {
		_ = os.Remove(filepath.Join(dir, filepath.Base(prev)))
	}
	s.notifyCfg.CustomSounds[evKey] = storedName
	s.saveToDiskLocked()
	res := cloneNotificationSettings(s.notifyCfg)
	s.mu.Unlock()
	return res, nil
}

// GetCustomSoundDataURL loads a previously uploaded custom sound for an event as a bounded data:audio/...;base64 URL.
func (s *CoreService) GetCustomSoundDataURL(event string) (string, error) {
	evKey := normalizeSoundEventKey(event)
	if evKey == "" {
		return "", errors.New("неизвестное событие звука")
	}
	soundFileOpMu.Lock()
	defer soundFileOpMu.Unlock()

	s.mu.Lock()
	s.ensureNotificationStateLocked()
	storedName := s.notifyCfg.CustomSounds[evKey]
	dir := s.customSoundsDirLocked()
	s.mu.Unlock()
	if storedName == "" {
		return "", nil
	}
	cleanName := filepath.Base(storedName)
	if cleanName != storedName || strings.ContainsAny(cleanName, `/\`) {
		return "", errors.New("некорректный путь к файлу звука")
	}
	// MEDIUM #18 fix: open, verify regular file, and read via bounded LimitReader (never unbounded os.ReadFile)!
	f, err := os.Open(filepath.Join(dir, cleanName))
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("файл звука не является обычным файлом")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCustomSoundBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxCustomSoundBytes {
		return "", errors.New("файл звука превышает лимит 2 МБ")
	}
	_, mime, ok := detectAudioFormat(filepath.Ext(cleanName), data)
	if !ok {
		return "", errors.New("поврежденный аудиофайл")
	}
	return fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(data)), nil
}

// DeleteCustomSound removes a custom uploaded sound for an event and reverts to the selected built-in preset.
func (s *CoreService) DeleteCustomSound(event string) (NotificationSettings, error) {
	evKey := normalizeSoundEventKey(event)
	if evKey == "" {
		return s.GetNotificationSettings(), errors.New("неизвестное событие звука")
	}
	soundFileOpMu.Lock()
	defer soundFileOpMu.Unlock()

	s.mu.Lock()
	s.ensureNotificationStateLocked()
	dir := s.customSoundsDirLocked()
	if prev, ok := s.notifyCfg.CustomSounds[evKey]; ok && prev != "" {
		_ = os.Remove(filepath.Join(dir, filepath.Base(prev)))
		delete(s.notifyCfg.CustomSounds, evKey)
		s.saveToDiskLocked()
	}
	res := cloneNotificationSettings(s.notifyCfg)
	s.mu.Unlock()
	return res, nil
}

func (s *CoreService) shouldSendNativeLocked(kind string) bool {
	if s.notifyCfg.DoNotDisturb {
		return false
	}
	if !s.notifyCfg.WindowsNative {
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

func (s *CoreService) applyCustomTemplateLocked(kind, title, message string) (string, string) {
	evKey := normalizeSoundEventKey(kind)
	if evKey == "" && strings.EqualFold(kind, "success") {
		evKey = "connect"
	}
	if evKey == "" && (strings.EqualFold(kind, "warning") || strings.EqualFold(kind, "warn")) {
		evKey = "degradation"
	}
	tpl := strings.TrimSpace(s.notifyCfg.CustomTemplates[evKey])
	if tpl == "" {
		return title, message
	}
	if strings.Contains(tpl, "{message}") {
		return title, strings.ReplaceAll(tpl, "{message}", message)
	}
	return tpl, message
}

func (s *CoreService) isEventKindEnabledLocked(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "connect", "connected", "success":
		return s.notifyCfg.NotifyConnect
	case "disconnect", "disconnected":
		return s.notifyCfg.NotifyDisconnect
	case "error", "err":
		return s.notifyCfg.NotifyErrors
	case "subscription":
		return s.notifyCfg.NotifySubscription
	case "degradation", "warning", "warn", "autoswitch":
		return s.notifyCfg.NotifyDegradation
	default:
		return true
	}
}

// NotifyUser emits an in-app toast event and (subject to settings + DND + 30s per-type rate limit)
// triggers a native Windows notification.
func (s *CoreService) NotifyUser(kind, title, message string) {
	s.mu.Lock()
	s.ensureNotificationStateLocked()
	title, message = s.applyCustomTemplateLocked(kind, title, message)
	eventEnabled := s.isEventKindEnabledLocked(kind)
	toastEnabled := s.notifyCfg.ToastInApp
	sendNative := s.shouldSendNativeLocked(kind)
	dnd := s.notifyCfg.DoNotDisturb
	notifier := s.nativeNotifier
	ts := s.notifyNow()
	s.mu.Unlock()

	if dnd || !eventEnabled {
		return
	}

	if toastEnabled {
		s.emitProbeEvent("valtis:notification", NotificationEvent{
			Kind:      kind,
			Title:     title,
			Message:   message,
			Timestamp: ts,
		})
	}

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
	// Use GetProfiles() so owner-enforced hide-server-ip redaction applies to Address/RawURI/RawXrayJSON/Outbound!
	profs := s.GetProfiles()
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
		// Exclude paid/quota LTE locations from quick-switch top fastest list (LTE is manual-only, 12m8).
		if autoswitch.IsLTELocationName(p.Name) {
			continue
		}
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
