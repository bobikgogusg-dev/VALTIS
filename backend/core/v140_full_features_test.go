package core

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/probe"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func intPtr(i int) *int       { return &i }

func TestV140Ping20AllModesStrictVsSmartAndExitIP(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	cat := probe.PingModeCatalog()
	if len(cat) != 11 {
		t.Fatalf("expected 11 ping modes in catalog, got %d", len(cat))
	}
	if cat[0].ID != probe.QuickModeSmartUniversal || cat[0].TopRank != 1 || !cat[0].Recommended {
		t.Fatalf("expected smart_universal as Top #1 recommended default, got %+v", cat[0])
	}
	if probe.DefaultSettings().QuickPingMode != probe.QuickModeSmartUniversal {
		t.Fatalf("expected DefaultSettings().QuickPingMode=smart_universal, got %s", probe.DefaultSettings().QuickPingMode)
	}

	// Strict modes must NEVER silently include fallback endpoints from other providers
	if eps := buildModeEndpoints(probe.QuickModeGstatic204, "", ""); len(eps) != 1 || eps[0].label != "gstatic" {
		t.Fatalf("gstatic_204 must be strict single endpoint, got %+v", eps)
	}
	if eps := buildModeEndpoints(probe.QuickModeCloudflareTrace, "", ""); len(eps) != 1 || !strings.HasPrefix(eps[0].url, "https://") {
		t.Fatalf("cloudflare_trace must be strict HTTPS-only endpoint, got %+v", eps)
	}
	if eps := buildModeEndpoints(probe.QuickModeCustomCF, "https://example.workers.dev/204", ""); len(eps) != 1 || eps[0].label != "custom-cf" {
		t.Fatalf("custom_cloudflare must be strict when custom URL is configured, got %+v", eps)
	}
	if eps := buildModeEndpoints(probe.QuickModeSmartUniversal, "", "https://owner.example.workers.dev/204"); len(eps) != 4 || eps[0].label != "owner" || eps[1].label != "cloudflare" || eps[2].label != "gstatic" || eps[3].label != "gstatic-https" {
		t.Fatalf("smart_universal chain unexpected: %+v", eps)
	}

	// Verify real HTTP probe behavior: ExitIP parsing in trace, HTML rejection on custom 200, and clean 204
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/trace":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("fl=29f1\nh=www.cloudflare.com\nip=198.51.100.77\ncolo=FRA\n"))
		case "/html200":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Captive Portal</body></html>"))
		case "/ok204":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, addr)
	}

	ms, colo, exitIP, err := runSingleHTTPProbe(context.Background(), dialFn, srv.URL+"/trace", 2*time.Second, expectTrace200)
	if err != nil || ms <= 0 || colo != "FRA" || exitIP != "198.51.100.77" {
		t.Fatalf("trace probe failed: ms=%d colo=%q exitIP=%q err=%v", ms, colo, exitIP, err)
	}
	if _, _, _, herr := runSingleHTTPProbe(context.Background(), dialFn, srv.URL+"/html200", 2*time.Second, expect200Or204); herr == nil {
		t.Fatal("custom 200/204 probe MUST reject HTML captive portal responses")
	}
	out, serr := runHTTPProbeOverDialer(context.Background(), dialFn, probe.QuickModeSmartUniversal, srv.URL+"/ok204", "", 2*time.Second)
	if serr != nil || out.LatencyMs <= 0 || out.EndpointLabel != "custom" {
		t.Fatalf("smart_universal custom endpoint failed: out=%+v err=%v", out, serr)
	}
}

func TestV140TwoSubscriptionIsolationOwnerLocksAndNoReset(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v140_subs.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// 1. Add Subscription #1 (open, no owner locks)
	sub1 := Subscription{ID: "sub-key-1", Name: "Key One", URL: "https://sub1.example.invalid/s"}
	p1 := Profile{ID: "p-key-1", SubID: sub1.ID, Name: "DE-1", Protocol: "vless", Address: "198.51.100.11", Port: 443}
	svc.replaceSubscriptionProfiles(sub1, []Profile{p1})

	// Configure custom isolated settings exclusively for Subscription #1
	view1, err := svc.UpdateSubscriptionPolicy(sub1.ID, SubscriptionPolicyPatch{
		PingMode:            strPtr(string(probe.QuickModeGstatic204)),
		RoutingProfile:      strPtr("ru_direct"),
		DNSMode:             strPtr(string(dnsconfig.ModeFakeDNS)),
		TunnelMode:          strPtr("tun"),
		AutoUpdateEnabled:   boolPtr(false),
		UpdateIntervalHours: intPtr(12),
	})
	if err != nil {
		t.Fatalf("UpdateSubscriptionPolicy(sub1) failed: %v", err)
	}
	if len(view1.Subscriptions) != 1 || view1.Subscriptions[0].Effective.PingMode != string(probe.QuickModeGstatic204) {
		t.Fatalf("unexpected sub1 effective policy: %+v", view1.Subscriptions)
	}

	// 2. Add Subscription #2 with strict owner directives & locks parsed via parseSubMetadata
	h2 := http.Header{}
	h2.Set("ping-mode", "custom_cloudflare")
	h2.Set("ping-endpoint", "https://owner-ping.workers.dev/204")
	h2.Set("lock-ping-settings", "1")
	h2.Set("lock-ping-reason", "Владелец Key Two зафиксировал эндпоинт пинга")
	h2.Set("routing-profile", "global")
	h2.Set("lock-routing-settings", "1")
	h2.Set("dns-mode", "doh")
	h2.Set("lock-dns-settings", "1")
	h2.Set("hide-server-ip", "1")

	sub2 := Subscription{ID: "sub-key-2", Name: "Key Two", URL: "https://sub2.example.invalid/s"}
	parseSubMetadata(h2, "", &sub2)
	p2 := Profile{ID: "p-key-2", SubID: sub2.ID, Name: "NL-2", Protocol: "vless", Address: "198.51.100.22", Port: 443}
	svc.replaceSubscriptionProfiles(sub2, []Profile{p2})

	// 3. Verify adding Key #2 did NOT reset or break ANY setting on Key #1!
	view2 := svc.GetSubscriptionPolicyView(sub1.ID)
	if len(view2.Subscriptions) != 2 {
		t.Fatalf("expected 2 subscriptions, got %d", len(view2.Subscriptions))
	}
	var e1, e2 SubscriptionPolicyEntry
	for _, e := range view2.Subscriptions {
		if e.SubID == sub1.ID {
			e1 = e
		} else if e.SubID == sub2.ID {
			e2 = e
		}
	}
	if e1.Effective.PingMode != string(probe.QuickModeGstatic204) ||
		e1.Effective.RoutingProfile != "ru_direct" ||
		e1.Effective.DNSMode != string(dnsconfig.ModeFakeDNS) ||
		e1.Effective.TunnelMode != "tun" ||
		e1.Effective.AutoUpdateEnabled != false ||
		e1.Effective.UpdateIntervalHours != 12 {
		t.Fatalf("adding Key #2 corrupted Key #1 settings! got=%+v", e1.Effective)
	}

	// 4. Verify Key #2 owner locks strictly block user overrides and report clear errors
	if !e2.Locks.Ping || !e2.Locks.Routing || !e2.Locks.DNS || !e2.Locks.HideServerIP {
		t.Fatalf("expected Key #2 locks active, got %+v", e2.Locks)
	}
	if _, lerr := svc.UpdateSubscriptionPolicy(sub2.ID, SubscriptionPolicyPatch{PingMode: strPtr("tcp_only")}); lerr == nil || !strings.Contains(lerr.Error(), "зафиксировал") {
		t.Fatalf("expected owner ping lock rejection on Key #2, got err=%v", lerr)
	}
	if _, lerr := svc.UpdateSubscriptionPolicy(sub2.ID, SubscriptionPolicyPatch{RoutingProfile: strPtr("direct")}); lerr == nil {
		t.Fatal("expected owner routing lock rejection on Key #2")
	}
	if _, lerr := svc.UpdateSubscriptionPolicy(sub2.ID, SubscriptionPolicyPatch{UserHideServerIP: boolPtr(false)}); lerr == nil {
		t.Fatal("expected owner hide-server-ip lock rejection on Key #2")
	}

	// 4b. Verify atomic patch rollback: valid routing + locked DNS MUST NOT leave partial routing mutation in memory!
	if _, lerr := svc.UpdateSubscriptionPolicy(sub2.ID, SubscriptionPolicyPatch{
		TunnelMode: strPtr("socks5"),
		DNSMode:    strPtr("fakedns"), // locked on sub2!
	}); lerr == nil {
		t.Fatal("expected atomic patch rejection when DNS is locked")
	}
	vAfterReject := svc.GetSubscriptionPolicyView(sub2.ID)
	for _, e := range vAfterReject.Subscriptions {
		if e.SubID == sub2.ID && e.UserPolicy.TunnelMode != "" {
			t.Fatalf("rejected patch leaked partial tunnelMode=%q into sub2!", e.UserPolicy.TunnelMode)
		}
	}

	// 5. Verify runtime per-subscription resolution maps both keys cleanly without cross-talk
	svc.mu.RLock()
	subModes, subEPs, subLocked := svc.collectSubPingOverridesLocked()
	tm1, lock1 := svc.effectiveTunnelModeForProfileLocked(p1)
	tm2, lock2 := svc.effectiveTunnelModeForProfileLocked(p2)
	rp1 := svc.effectiveRoutingForSubLocked(sub1.ID)
	rp2 := svc.effectiveRoutingForSubLocked(sub2.ID)
	svc.mu.RUnlock()

	if subModes[sub1.ID] != probe.QuickModeGstatic204 || subLocked[sub1.ID] {
		t.Fatalf("expected sub1 unlocked ping override gstatic_204, got modes=%+v locked=%+v", subModes, subLocked)
	}
	if subModes[sub2.ID] != probe.QuickModeCustomCF || subEPs[sub2.ID] != "https://owner-ping.workers.dev/204" || !subLocked[sub2.ID] {
		t.Fatalf("expected sub2 owner locked ping override, got modes=%+v eps=%+v locked=%+v", subModes, subEPs, subLocked)
	}
	// Verify HIGH #3: locked sub2 suppresses global CustomPingURL!
	optsCheck := URLTestOptions{
		CustomPingURL:    "https://attacker.workers.dev/204",
		SubPingModes:     subModes,
		SubPingEndpoints: subEPs,
		SubPingLocked:    subLocked,
	}
	effM2, effCustom2, effProv2 := optsCheck.effectivePingForProfile(p2)
	if effM2 != probe.QuickModeCustomCF || effCustom2 != "" || effProv2 != "https://owner-ping.workers.dev/204" {
		t.Fatalf("locked sub2 failed to suppress global CustomPingURL: mode=%s custom=%q prov=%q", effM2, effCustom2, effProv2)
	}
	if tm1 != "tun" || lock1 || tm2 != "" || lock2 {
		t.Fatalf("expected tunnel overrides sub1=tun(false) sub2=''(false), got tm1=%q(%v) tm2=%q(%v)", tm1, lock1, tm2, lock2)
	}
	if rp1 != "ru_direct" || rp2 != "global" {
		t.Fatalf("expected routing overrides sub1=ru_direct sub2=global, got rp1=%q rp2=%q", rp1, rp2)
	}
	if dns1, derr := svc.effectiveDNSForProfile(p1); derr != nil || dns1.Mode != dnsconfig.ModeFakeDNS {
		t.Fatalf("expected sub1 effective DNS fakedns, got %+v err=%v", dns1, derr)
	}

	// 6. Verify refreshing Key #1 AND reloading from DPAPI disk preserves ALL Key #1 custom settings!
	svc.replaceSubscriptionProfiles(Subscription{ID: sub1.ID, Name: "Key One Updated", URL: sub1.URL}, []Profile{p1})
	svcReload := NewCoreService(nil)
	if err := svcReload.AttachStorage(storePath); err != nil {
		t.Fatalf("DPAPI reload failed: %v", err)
	}
	after := svcReload.GetSubscriptionPolicyView(sub1.ID)
	for _, e := range after.Subscriptions {
		if e.SubID == sub1.ID {
			if e.Effective.PingMode != string(probe.QuickModeGstatic204) || e.Effective.RoutingProfile != "ru_direct" || e.Effective.TunnelMode != "tun" {
				t.Fatalf("Key #1 settings did not survive refresh + DPAPI reload: %+v", e.Effective)
			}
		}
	}
}

func TestV140CustomSoundsSecurityUploadAndNotifications(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v140_sounds.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// Valid minimal RIFF/WAVE header (44 bytes)
	wav := make([]byte, 48)
	copy(wav[0:4], []byte("RIFF"))
	copy(wav[8:12], []byte("WAVE"))
	validB64 := base64.StdEncoding.EncodeToString(wav)

	// Security check 1: path traversal MUST be rejected
	if _, err := svc.UploadCustomSound("connect", "../evil.wav", validB64); err == nil {
		t.Fatal("UploadCustomSound must reject path traversal filenames")
	}
	// Security check 2: fake .wav (EXE/HTML bytes) MUST be rejected by magic-byte check
	fakeB64 := base64.StdEncoding.EncodeToString([]byte("MZ\x90\x00<html>not a wav</html>"))
	if _, err := svc.UploadCustomSound("connect", "fake.wav", fakeB64); err == nil {
		t.Fatal("UploadCustomSound must reject non-WAV bytes with .wav extension")
	}
	// Security check 3: oversized (>2 MB) MUST be rejected
	huge := make([]byte, maxCustomSoundBytes+100)
	copy(huge[0:4], []byte("RIFF"))
	copy(huge[8:12], []byte("WAVE"))
	if _, err := svc.UploadCustomSound("connect", "huge.wav", base64.StdEncoding.EncodeToString(huge)); err == nil {
		t.Fatal("UploadCustomSound must reject files > 2 MB")
	}

	// Valid upload succeeds and persists
	cfg, err := svc.UploadCustomSound("connect", "chime.wav", "data:audio/wav;base64,"+validB64)
	if err != nil {
		t.Fatalf("valid WAV upload failed: %v", err)
	}
	if cfg.CustomSounds["connect"] != "sound_connect.wav" {
		t.Fatalf("unexpected stored sound name: %+v", cfg.CustomSounds)
	}
	dataURL, err := svc.GetCustomSoundDataURL("connect")
	if err != nil || !strings.HasPrefix(dataURL, "data:audio/wav;base64,") {
		t.Fatalf("GetCustomSoundDataURL failed: err=%v url=%q", err, dataURL)
	}

	// Update preset, volume, toast position, DND, and custom template + verify persistence
	cfg.SoundPreset = "tech"
	cfg.SoundVolume = 85
	cfg.ToastPosition = "top-right"
	cfg.ToastDurationSec = 6
	cfg.DoNotDisturb = true
	cfg.CustomTemplates = map[string]string{"connect": "VPN готов: {message}"}
	saved := svc.UpdateNotificationSettings(cfg)
	if saved.SoundPreset != "tech" || saved.SoundVolume != 85 || saved.ToastPosition != "top-right" || !saved.DoNotDisturb {
		t.Fatalf("notification settings not persisted cleanly: %+v", saved)
	}

	// Delete custom sound removes file cleanly
	afterDel, err := svc.DeleteCustomSound("connect")
	if err != nil {
		t.Fatalf("DeleteCustomSound failed: %v", err)
	}
	if afterDel.CustomSounds["connect"] != "" {
		t.Fatalf("custom sound entry still present after delete: %+v", afterDel.CustomSounds)
	}
	soundFile := filepath.Join(filepath.Dir(storePath), "sounds", "sound_connect.wav")
	if _, err := os.Stat(soundFile); !os.IsNotExist(err) {
		t.Fatalf("expected sound file to be deleted from disk, stat err=%v", err)
	}
}

func TestV140AppearanceSettingsPersistenceAndReset(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v140_appearance.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	def := svc.GetAppearanceSettings()
	if def.AccentColor != "#00FFFF" || def.ListDensity != "normal" || def.FontScale != 100 || !def.ShowRouteMap {
		t.Fatalf("unexpected default appearance: %+v", def)
	}

	updated := svc.UpdateAppearanceSettings(AppearanceSettings{
		AccentColor:           "#8b5cf6",
		ListDensity:           "compact",
		FontScale:             110,
		ShowRouteMap:          false,
		ShowTrafficBar:        true,
		ShowStatusBar:         false,
		BeginnerTourCompleted: true,
	})
	if updated.AccentColor != "#8B5CF6" || updated.ListDensity != "compact" || updated.FontScale != 110 || updated.ShowRouteMap || updated.ShowStatusBar || !updated.BeginnerTourCompleted {
		t.Fatalf("appearance update mismatch: %+v", updated)
	}

	// Reload from disk
	svc2 := NewCoreService(nil)
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	reloaded := svc2.GetAppearanceSettings()
	if reloaded.AccentColor != "#8B5CF6" || reloaded.ListDensity != "compact" || !reloaded.BeginnerTourCompleted {
		t.Fatalf("appearance did not persist across DPAPI reload: %+v", reloaded)
	}

	// Reset restores visual defaults while preserving BeginnerTourCompleted
	reset := svc2.ResetAppearanceSettings()
	if reset.AccentColor != "#00FFFF" || reset.ListDensity != "normal" || !reset.ShowRouteMap || !reset.BeginnerTourCompleted {
		t.Fatalf("ResetAppearanceSettings mismatch: %+v", reset)
	}
}
