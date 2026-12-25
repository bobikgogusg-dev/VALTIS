package core

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/packet"
	"valtis-next/backend/probe"
	"valtis-next/backend/state"
)

func TestV131PerSubscriptionTSPUOwnerLockMultiSubAndPersistence(t *testing.T) {
	// Sub A: owner locks TSPU 16 KB with aggressive 10-30 / 1-3 + XHTTP padding + pins + tags + hide-server-ip
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "Alpha-Key")
		w.Header().Set("lock-tspu-settings", "1")
		w.Header().Set("lock-tspu-reason", "Оптимизировано для XHTTP Reality 16KB")
		w.Header().Set("tspu-16kb", "1")
		w.Header().Set("tspu-handshake", "1")
		w.Header().Set("tspu-fragment", "aggressive")
		w.Header().Set("tspu-fragment-length", "10-30")
		w.Header().Set("tspu-fragment-delay", "5-20")
		w.Header().Set("tspu-packets", "1-3")
		w.Header().Set("tspu-xhttp-padding", "1")
		w.Header().Set("sub-pinned", "1")
		w.Header().Set("sub-order", "1")
		w.Header().Set("sub-tags", "#VIP, #LTE, #Игры")
		w.Header().Set("profile-routing", "smart")
		w.Header().Set("profile-update-interval", "6")
		w.Header().Set("hide-server-ip", "1")
		w.Header().Set("hide-server-ip-reason", "Защита узлов админом")
		w.Header().Set("subscription-userinfo", "upload=104857600; download=209715200; total=0; expire=1999999999")
		_, _ = w.Write([]byte(
			"#description: Премиум ключ Alpha\n" +
				"#https://t.me/valtis_support_demo\n" +
				"#LTE: 75 МБ / 15,0 ГБ\n" +
				"vless://11111111-1111-1111-1111-111111111111@198.51.100.10:443?type=xhttp&security=reality&sni=www.microsoft.com&fp=chrome&pbk=4v8q7c6r5t4y3u2i1o0p9a8s7d6f5g4h3j2k1l0m9n8&sid=a1b2c3d4&path=%2Fcdn#DE-Alpha-XHTTP\n",
		))
	}))
	defer srvA.Close()

	// Sub B: unlocked subscription (user can customize TSPU 16 KB freely)
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "Beta-Open")
		w.Header().Set("sub-order", "2")
		w.Header().Set("sub-tags", "Свободный, 4K")
		_, _ = w.Write([]byte(
			"vless://22222222-2222-2222-2222-222222222222@198.51.100.20:443?type=tcp&security=tls&sni=cloudflare.com#NL-Beta-TLS\n",
		))
	}))
	defer srvB.Close()

	// Sub C: ALSO locked subscription (verifies "other subscription is also locked" flow)
	srvC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "Gamma-Locked")
		w.Header().Set("x-valtis-lock-tspu", "true")
		w.Header().Set("x-valtis-lock-tspu-reason", "Только серверные настройки")
		_, _ = w.Write([]byte(
			"trojan://secretpass@198.51.100.30:443?sni=www.apple.com#FI-Gamma-Trojan\n",
		))
	}))
	defer srvC.Close()

	storePath := filepath.Join(t.TempDir(), "state.json")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	if _, err := svc.ImportProfiles(srvA.URL + "/sub"); err != nil {
		t.Fatalf("Import A failed: %v", err)
	}
	if _, err := svc.ImportProfiles(srvB.URL + "/sub"); err != nil {
		t.Fatalf("Import B failed: %v", err)
	}
	if _, err := svc.ImportProfiles(srvC.URL + "/sub"); err != nil {
		t.Fatalf("Import C failed: %v", err)
	}

	subs := svc.GetSubscriptions()
	if len(subs) != 3 {
		t.Fatalf("expected 3 subscriptions, got %d", len(subs))
	}
	var subA, subB, subC Subscription
	for _, sub := range subs {
		switch sub.Name {
		case "Alpha-Key":
			subA = sub
		case "Beta-Open":
			subB = sub
		case "Gamma-Locked":
			subC = sub
		}
	}

	// 1. Verify owner metadata parsing, multiline URL preservation, and quota bar deduplication
	if !subA.LockTSPU || subA.LockTSPUReason != "Оптимизировано для XHTTP Reality 16KB" {
		t.Fatalf("Sub A lock metadata mismatch: %+v", subA)
	}
	if !subA.Pinned || subA.OrderIndex != 1 || subA.RoutingProfile != "smart" || subA.UpdateIntervalHours != 6 {
		t.Fatalf("Sub A owner pin/order/routing/interval mismatch: %+v", subA)
	}
	if len(subA.Tags) != 3 || subA.Tags[0] != "VIP" || subA.Tags[1] != "LTE" {
		t.Fatalf("Sub A tags mismatch: %+v", subA.Tags)
	}
	if !strings.Contains(subA.Description, "https://t.me/valtis_support_demo") {
		t.Fatalf("multiline #https:// URL inside #description must be preserved, got %q", subA.Description)
	}
	if strings.Contains(subA.Description, "LTE: 75 МБ") {
		t.Fatalf("auto-promoted quota line should be deduplicated out of Description, got %q", subA.Description)
	}
	if len(subA.QuotaBars) != 2 || subA.QuotaBars[1].Label != "LTE" {
		t.Fatalf("expected 2 quota bars (main + LTE), got %+v", subA.QuotaBars)
	}

	// 2. Verify TSPUGovernanceView across all 3 subscriptions
	govA := svc.GetTSPUGovernance(subA.ID)
	if !govA.LockedByAdmin || govA.SelectedSubName != "Alpha-Key" || govA.TotalSubscriptions != 3 || govA.UnlockedSubscriptions != 1 {
		t.Fatalf("unexpected govA: %+v", govA)
	}
	if govA.EffectiveTSPU.FragmentMode != "aggressive" || govA.EffectiveTSPU.FragmentLength != "10-30" || govA.EffectiveTSPU.PacketsMode != "1-3" {
		t.Fatalf("Sub A effective TSPU mismatch: %+v", govA.EffectiveTSPU)
	}

	// 3. Backend MUST reject edits & reset on locked Sub A and locked Sub C
	if _, err := svc.UpdateSubscriptionTSPU(subA.ID, SubscriptionTSPUConfig{
		Enabled: true, HandshakeShield: false, Anti16KBGuard: false, FragmentMode: "off",
	}); err == nil || !strings.Contains(err.Error(), "Alpha-Key") {
		t.Fatalf("expected admin lock error for Sub A, got %v", err)
	}
	if _, err := svc.ResetSubscriptionTSPU(subA.ID); err == nil {
		t.Fatalf("expected reset rejection on locked Sub A")
	}
	if _, err := svc.UpdateSubscriptionTSPU(subC.ID, SubscriptionTSPUConfig{
		Enabled: true, HandshakeShield: false, Anti16KBGuard: false, FragmentMode: "off",
	}); err == nil || !strings.Contains(err.Error(), "Gamma-Locked") {
		t.Fatalf("expected admin lock error for Sub C, got %v", err)
	}

	// 4. Unlocked Sub B MUST allow per-subscription TSPU 16 KB customization
	govB, err := svc.UpdateSubscriptionTSPU(subB.ID, SubscriptionTSPUConfig{
		Enabled:         true,
		HandshakeShield: true,
		Anti16KBGuard:   true,
		FragmentMode:    "aggressive",
		FragmentLength:  "15-45",
		FragmentDelay:   "8-25",
		PacketsMode:     "1-3",
		XHTTPPadding:    true,
		UTLSFingerprint: "firefox",
	})
	if err != nil {
		t.Fatalf("UpdateSubscriptionTSPU on unlocked Sub B failed: %v", err)
	}
	if govB.LockedByAdmin || govB.EffectiveTSPU.FragmentLength != "15-45" || govB.EffectiveTSPU.UTLSFingerprint != "firefox" {
		t.Fatalf("Sub B custom TSPU did not apply: %+v", govB.EffectiveTSPU)
	}

	// 5. Subscription ordering & user hashtags persist cleanly across subscription refresh
	reordered := svc.SetSubscriptionOrder([]string{subC.ID, subB.ID, subA.ID})
	// subA is pinned so it stays first, while subC comes before subB among unpinned!
	if reordered[0].ID != subA.ID || reordered[1].ID != subC.ID || reordered[2].ID != subB.ID {
		t.Fatalf("unexpected subscription order: %v, %v, %v", reordered[0].Name, reordered[1].Name, reordered[2].Name)
	}
	if _, err := svc.SetSubscriptionTags(subB.ID, []string{"#Свободный", "#4K", "#МойТег"}); err != nil {
		t.Fatalf("SetSubscriptionTags failed: %v", err)
	}
	// Refresh Sub B: user tag "#МойТег" and user TSPU ("15-45") must survive!
	if _, err := svc.RefreshSingleSubscription(subB.ID); err != nil {
		t.Fatalf("RefreshSingleSubscription B failed: %v", err)
	}
	govBAfter := svc.GetTSPUGovernance(subB.ID)
	if govBAfter.EffectiveTSPU.FragmentLength != "15-45" {
		t.Fatalf("user custom TSPU on unlocked Sub B was lost after refresh: %+v", govBAfter.EffectiveTSPU)
	}

	// 6. Persistence across restart (AttachStorage)
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload AttachStorage failed: %v", err)
	}
	govBReload := svc2.GetTSPUGovernance(subB.ID)
	if govBReload.EffectiveTSPU.FragmentLength != "15-45" || govBReload.EffectiveTSPU.UTLSFingerprint != "firefox" {
		t.Fatalf("persisted Sub B TSPU lost after reload: %+v", govBReload.EffectiveTSPU)
	}

	// 7. IP leak protection verification on locked Sub A (GetServerPool + ExportProfileStyledURI)
	poolNodes := svc.GetServerPool()
	for _, n := range poolNodes {
		if strings.Contains(n.Address, "198.51.100.10") || strings.Contains(n.URI, "198.51.100.10") {
			t.Fatalf("IP LEAK in GetServerPool for locked Sub A: %+v", n)
		}
	}
	svc.mu.RLock()
	var profAID string
	var profA Profile
	for _, p := range svc.profiles {
		if p.SubID == subA.ID {
			profAID = p.ID
			profA = p
			break
		}
	}
	effTuningA := svc.effectivePacketTuningForProfileLocked(profA)
	svc.mu.RUnlock()
	if _, err := svc.ExportProfileStyledURI(profAID); err == nil {
		t.Fatalf("expected ExportProfileStyledURI to reject profile under hide-server-ip lock")
	}

	// 8. Real Xray-core config generation for Sub A's XHTTP Reality profile with TSPU 16KB tuning
	xrayRaw, err := BuildXrayConfigJSONWithOptions(profA, 29099, "u1", "p1", &effTuningA)
	if err != nil {
		t.Fatalf("BuildXrayConfigJSONWithOptions failed: %v", err)
	}
	var xrayDoc map[string]any
	if err := json.Unmarshal(xrayRaw, &xrayDoc); err != nil {
		t.Fatalf("invalid xray json: %v", err)
	}
	jsonStr := string(xrayRaw)
	if !strings.Contains(jsonStr, `"dialerProxy": "frag"`) ||
		!strings.Contains(jsonStr, `"packets": "1-3"`) ||
		!strings.Contains(jsonStr, `"length": "10-30"`) ||
		!strings.Contains(jsonStr, `"xPaddingBytes": "100-1000"`) ||
		!strings.Contains(jsonStr, `"xPaddingObfsMode": true`) {
		t.Fatalf("Xray TSPU 16KB fragment/padding missing in config:\n%s", jsonStr)
	}
	if bin := FindXrayBinary(); bin != "" {
		cmd := exec.Command(bin, "run", "-test", "-c", "stdin:")
		cmd.Stdin = bytes.NewReader(xrayRaw)
		if out, xerr := cmd.CombinedOutput(); xerr != nil {
			t.Fatalf("xray.exe -test rejected TSPU 16KB config: %v\n%s", xerr, string(out))
		}
	}
}

func TestV131Hysteria2QUICSkipsUTLSAndParsesCleanly(t *testing.T) {
	p, err := ParseURI("hy2://secretpass@example.com:443/?sni=example.com#HY2-Test")
	if err != nil {
		t.Fatalf("ParseURI(hy2) failed: %v", err)
	}
	pt := packet.DefaultTuningConfig()
	pt.HandshakeShield = true
	pt.Anti16KBGuard = true
	pt.Fragmentation = "aggressive"

	raw, err := BuildSingBoxJSON(RuntimeConfig{
		Profile:      p,
		Mode:         "proxy",
		MixedPort:    29108,
		PacketTuning: &pt,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON(hy2) failed: %v", err)
	}
	if strings.Contains(string(raw), `"utls"`) {
		t.Fatalf("Hysteria2 QUIC outbound must NOT include tls.utls (causes sing-quic unsupported usage for uTLS):\n%s", string(raw))
	}
	if _, err := ParseSingBoxOptions(context.Background(), raw); err != nil {
		t.Fatalf("ParseSingBoxOptions(hy2) failed: %v", err)
	}
}

func TestV131PingModeSwitchToTCPDoesNotFreezeOldURLTest(t *testing.T) {
	orch := probe.NewOrchestrator(probe.DefaultSettings())
	// First record real URLTest result (140ms)
	r1 := orch.RecordQuickResult(probe.QuickResult{
		LocationID:    "loc-1",
		Name:          "Germany",
		Protocol:      "vless",
		Status:        probe.QuickStatusOK,
		LatencyMs:     140,
		Method:        probe.LayerProtocol,
		QuickMode:     string(probe.QuickModeCloudflare204),
		EndpointLabel: "cloudflare",
	})
	if r1.LatencyMs != 140 || !r1.ProtocolTested {
		t.Fatalf("expected initial URLTest 140ms, got %+v", r1)
	}

	// Now explicitly switch quick mode to tcp_only (35ms) -> MUST update instead of freezing 140ms!
	r2 := orch.RecordQuickResult(probe.QuickResult{
		LocationID: "loc-1",
		Name:       "Germany",
		Protocol:   "vless",
		Status:     probe.QuickStatusOK,
		LatencyMs:  35,
		Method:     probe.LayerTCP,
		QuickMode:  string(probe.QuickModeTCPOnly),
	})
	if r2.LatencyMs != 35 || r2.LatencyLayer != probe.LayerTCP {
		t.Fatalf("switching to tcp_only froze stale URLTest value: got latency=%d layer=%s", r2.LatencyMs, r2.LatencyLayer)
	}
}

func TestV131FragRangeValidationAndUnlockedOwnerDefaultRefresh(t *testing.T) {
	// 1. ValidateFragLengthRange & ValidateFragDelayRange MUST reject 0, reversed, and extreme bounds
	for _, bad := range []string{"", "0", "0-10", "90-40", "9999", "10-9999", "-5", "abc"} {
		if packet.ValidateFragLengthRange(bad) {
			t.Fatalf("expected invalid length range %q to be rejected", bad)
		}
	}
	for _, bad := range []string{"", "0", "35-10", "600", "10-600"} {
		if packet.ValidateFragDelayRange(bad) {
			t.Fatalf("expected invalid delay range %q to be rejected", bad)
		}
	}
	if !packet.ValidateFragLengthRange("10-30") || !packet.ValidateFragDelayRange("5-20") {
		t.Fatal("valid ranges 10-30 / 5-20 should pass")
	}

	// 2. Unlocked owner TSPU default updates cleanly on refresh when user has NOT touched it
	fragHeader := "40-90"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "Dynamic-Owner")
		w.Header().Set("tspu-fragment", "stealth")
		w.Header().Set("tspu-fragment-length", fragHeader)
		_, _ = w.Write([]byte("vless://33333333-3333-3333-3333-333333333333@198.51.100.40:443?type=tcp&security=tls&sni=example.com#Node-Dyn\n"))
	}))
	defer srv.Close()

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if _, err := svc.ImportProfiles(srv.URL + "/sub"); err != nil {
		t.Fatalf("Import 1 failed: %v", err)
	}
	subID := svc.GetSubscriptions()[0].ID
	if got := svc.GetTSPUGovernance(subID).EffectiveTSPU.FragmentLength; got != "40-90" {
		t.Fatalf("expected initial owner length 40-90, got %q", got)
	}
	// Owner changes default on server to 25-60 -> untouched user subscription MUST pick up 25-60 on refresh!
	fragHeader = "25-60"
	if _, err := svc.RefreshSingleSubscription(subID); err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if got := svc.GetTSPUGovernance(subID).EffectiveTSPU.FragmentLength; got != "25-60" {
		t.Fatalf("expected refreshed owner default 25-60, got %q", got)
	}
}
