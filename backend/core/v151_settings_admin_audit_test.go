package core

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

func newAuditTestService(t *testing.T) *CoreService {
	t.Helper()
	st := state.NewStateService()
	eng := NewSingBoxEngine(st)
	svc := NewCoreService(eng)
	if err := svc.AttachStorage(filepath.Join(t.TempDir(), "valtis_audit_test.json")); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	return svc
}

func TestV151_LockExportBlocksQRJSONPoolBackupAndArchiveRestore(t *testing.T) {
	svc := newAuditTestService(t)

	lockedProf, err := ParseURI("vless://11111111-2222-3333-4444-555555555555@198.51.100.41:443?security=tls&sni=example.com#Locked-DE")
	if err != nil {
		t.Fatalf("ParseURI locked: %v", err)
	}
	lockedProf.SubID = "sub-lock-exp"

	freeProf, err := ParseURI("vless://aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee@198.51.100.42:443?security=tls&sni=example.org#Free-FI")
	if err != nil {
		t.Fatalf("ParseURI free: %v", err)
	}

	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{
			ID:           "sub-lock-exp",
			Name:         "PaidKey",
			URL:          "https://secret-provider.example/sub/private-token-123",
			HideServerIP: false, // P0-01: test LockExport INDEPENDENTLY from HideServerIP!
			OwnerPolicy: &SubscriptionOwnerPolicy{
				OwnerName:  "PaidVPN",
				LockExport: true,
			},
		},
	}
	svc.profiles = []Profile{lockedProf, freeProf}
	svc.activeProfileID = lockedProf.ID
	svc.mu.Unlock()

	// P0-01: QR, Outbound JSON, Full Preview, Save JSON must ALL reject LockExport!
	if _, err := svc.GenerateProfileQR(lockedProf.ID); err == nil {
		t.Fatal("P0-01: GenerateProfileQR bypassed OwnerPolicy.LockExport")
	}
	if _, err := svc.GetProfileOutboundJSON(lockedProf.ID); err == nil {
		t.Fatal("P0-01: GetProfileOutboundJSON bypassed OwnerPolicy.LockExport")
	}
	if _, err := svc.PreviewProfileFullSingBoxJSON(lockedProf.ID); err == nil {
		t.Fatal("P0-01: PreviewProfileFullSingBoxJSON bypassed OwnerPolicy.LockExport")
	}
	if _, err := svc.SaveProfileOutboundJSON(lockedProf.ID, `{"type":"vless"}`); err == nil {
		t.Fatal("P0-01: SaveProfileOutboundJSON bypassed OwnerPolicy.LockExport")
	}

	// P0-01: ServerPool must redact URI for LockExport profile, but keep URI for free profile!
	poolNodes := svc.GetServerPool()
	var seenLocked, seenFree bool
	for _, n := range poolNodes {
		if n.ID == lockedProf.ID {
			seenLocked = true
			if n.URI != "" {
				t.Fatalf("P0-01: GetServerPool leaked URI for LockExport profile: %q", n.URI)
			}
		}
		if n.ID == freeProf.ID {
			seenFree = true
			if n.URI == "" {
				t.Fatal("GetServerPool unexpectedly stripped URI of unlocked profile")
			}
		}
	}
	if !seenLocked || !seenFree {
		t.Fatalf("expected both profiles in server pool, got locked=%v free=%v", seenLocked, seenFree)
	}

	// P0-02: Portable backup MUST NOT leak protected subscription URL or its profiles!
	rawBackup, err := svc.ExportBackupJSON()
	if err != nil {
		t.Fatalf("ExportBackupJSON: %v", err)
	}
	if strings.Contains(rawBackup, "private-token-123") || strings.Contains(rawBackup, "11111111-2222-3333-4444-555555555555") {
		t.Fatal("P0-02: ExportBackupJSON leaked protected subscription token or locked profile secret")
	}
	var bundle BackupBundle
	if err := json.Unmarshal([]byte(rawBackup), &bundle); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	if len(bundle.ExcludedProtectedSubs) != 1 || bundle.ExcludedProtectedSubs[0] != "PaidKey" {
		t.Fatalf("P0-02: expected ExcludedProtectedSubs=[PaidKey], got %v", bundle.ExcludedProtectedSubs)
	}
	if len(bundle.Profiles) != 1 || bundle.Profiles[0].ID != freeProf.ID {
		t.Fatalf("expected only freeProf in portable backup, got %+v", bundle.Profiles)
	}

	// P0-03 & P2-12: Delete both sub and free profile; archive redacts ONLY locked item and blocks its restore!
	if _, err := svc.DeleteSubscription("sub-lock-exp"); err != nil {
		t.Fatalf("DeleteSubscription: %v", err)
	}
	svc.DeleteProfile(freeProf.ID)

	snap := svc.GetLocationCustomizations()
	for _, d := range snap.Deleted {
		if d.ID == lockedProf.ID && d.RawURI != "" {
			t.Fatal("P0-03: GetLocationCustomizations leaked RawURI of archived LockExport profile")
		}
		if d.ID == freeProf.ID && d.RawURI == "" {
			t.Fatal("P2-12: GetLocationCustomizations over-masked unrelated unlocked profile")
		}
	}
	if _, err := svc.RestoreDeletedLocations([]string{lockedProf.ID}); err == nil {
		t.Fatal("P0-03: RestoreDeletedLocations restored deleted LockExport profile after sub deletion")
	}
}

func TestV151_MaxAnonymityContinuousEnforcementAndCleanRestore(t *testing.T) {
	svc := newAuditTestService(t)

	// Configure non-default baseline before activating MaxAnon
	st := svc.GetSettings()
	st.KillSwitch = false
	svc.UpdateSettings(st)
	if _, err := svc.SetRoutingProfile(string(routing.ProfileSmart)); err != nil {
		t.Fatalf("SetRoutingProfile(smart): %v", err)
	}
	if _, err := svc.UpdateSplitTunnel(SplitTunnelState{Mode: "bypass", Processes: []string{"discord.exe"}}); err != nil {
		t.Fatalf("UpdateSplitTunnel(bypass): %v", err)
	}

	// Activate MaxAnon
	sumOn, err := svc.SetPrivacyMode("maximum")
	if err != nil {
		t.Fatalf("SetPrivacyMode(maximum): %v", err)
	}
	if !sumOn.Enabled || sumOn.RoutingProfile != string(routing.ProfileGlobal) || sumOn.SplitMode != "off" {
		t.Fatalf("unexpected MaxAnon summary: %+v", sumOn)
	}

	// P0-07: Continuous enforcement while MaxAnon is ON
	if _, err := svc.SetRoutingProfile(string(routing.ProfileSmart)); err == nil {
		t.Fatal("P0-07: SetRoutingProfile(smart) should be blocked during MaxAnon")
	}
	if _, err := svc.SetServiceRoutingToggles(routing.ServiceRoutingToggles{RUDirect: true}); err == nil {
		t.Fatal("P0-07: SetServiceRoutingToggles(RUDirect=true) should be blocked during MaxAnon")
	}
	if _, err := svc.UpdateDNSConfig(dnsconfig.Config{Mode: dnsconfig.ModeDefault}); err == nil {
		t.Fatal("P0-07: UpdateDNSConfig(default) should be blocked during MaxAnon")
	}
	if _, err := svc.UpdateDNSConfig(dnsconfig.Config{Mode: dnsconfig.ModeDoH, RUDirectDNS: true}); err == nil {
		t.Fatal("P0-07: UpdateDNSConfig(RUDirectDNS=true) should be blocked during MaxAnon")
	}
	if _, err := svc.UpdateSplitTunnel(SplitTunnelState{Mode: "bypass", Processes: []string{"chrome.exe"}}); err == nil {
		t.Fatal("P0-07: UpdateSplitTunnel(bypass) should be blocked during MaxAnon")
	}

	// Switch back to standard -> MUST restore prior KillSwitch, Routing, and Split Tunneling!
	sumOff, err := svc.SetPrivacyMode("standard")
	if err != nil {
		t.Fatalf("SetPrivacyMode(standard): %v", err)
	}
	if sumOff.Enabled || sumOff.KillSwitch {
		t.Fatalf("expected KillSwitch=false restored on standard return, got %+v", sumOff)
	}
	if sumOff.RoutingProfile != string(routing.ProfileSmart) {
		t.Fatalf("expected RoutingProfile=smart restored, got %q", sumOff.RoutingProfile)
	}
	if gotSplit := svc.GetSplitTunnel(); gotSplit.Mode != "bypass" || len(gotSplit.Processes) != 1 || gotSplit.Processes[0] != "discord.exe" {
		t.Fatalf("expected SplitTunnel bypass [discord.exe] restored, got %+v", gotSplit)
	}
}

func TestV151_LockedGlobalRoutingAndIndependentSplitLock(t *testing.T) {
	svc := newAuditTestService(t)
	if _, err := svc.SetRoutingProfile(string(routing.ProfileGlobal)); err != nil {
		t.Fatalf("SetRoutingProfile(global): %v", err)
	}

	pGlobal, _ := ParseURI("vless://11111111-2222-3333-4444-555555555555@198.51.100.51:443?security=tls&sni=a.example#LockGlobal")
	pGlobal.SubID = "sub-global-lock"
	pSplit, _ := ParseURI("vless://22222222-2222-3333-4444-555555555555@198.51.100.52:443?security=tls&sni=b.example#LockSplit")
	pSplit.SubID = "sub-split-lock"

	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{
			ID:             "sub-global-lock",
			Name:           "CorpGlobal",
			RoutingProfile: "global",
			OwnerPolicy: &SubscriptionOwnerPolicy{
				RoutingProfile: "global",
				LockRouting:    true,
			},
		},
		{
			ID:   "sub-split-lock",
			Name: "SplitLockedSub",
			OwnerPolicy: &SubscriptionOwnerPolicy{
				LockRouting:              false,
				LockSplitTunneling:       true,
				LockSplitTunnelingReason: "No split allowed",
			},
		},
	}
	svc.profiles = []Profile{pGlobal, pSplit}
	svc.activeProfileID = pGlobal.ID
	svc.mu.Unlock()

	// P0-09: Locked Global routing MUST return "global" even when global setting is already "global"!
	svc.mu.RLock()
	eff := svc.effectiveRoutingForSubLocked("sub-global-lock")
	svc.mu.RUnlock()
	if eff != "global" {
		t.Fatalf("P0-09: expected effectiveRoutingForSubLocked=\"global\", got %q", eff)
	}

	// P0-09: SetServiceRoutingToggles must reject when active sub has LockRouting!
	if _, err := svc.SetServiceRoutingToggles(routing.ServiceRoutingToggles{RUDirect: true}); err == nil {
		t.Fatal("P0-09: SetServiceRoutingToggles bypassed active sub LockRouting")
	}

	// P0-10: Independent LockSplitTunneling (LockRouting=false) must report locked and block UpdateSplitTunnel!
	svc.mu.Lock()
	svc.activeProfileID = pSplit.ID
	splitLocked, splitReason := svc.isSubSplitTunnelingLockedLocked("sub-split-lock")
	svc.mu.Unlock()
	if !splitLocked || !strings.Contains(splitReason, "No split allowed") {
		t.Fatalf("P0-10: expected independent LockSplitTunneling active, got locked=%v reason=%q", splitLocked, splitReason)
	}
	if _, err := svc.UpdateSplitTunnel(SplitTunnelState{Mode: "bypass", Processes: []string{"app.exe"}}); err == nil {
		t.Fatal("P0-10: UpdateSplitTunnel bypassed independent LockSplitTunneling")
	}
}

func TestV151_ValtisHeaderAliasesStickyFallbackLocksAndDeleteRefreshRace(t *testing.T) {
	// P1-08: Canonical valtis-* headers + directives after multiline #description
	hdr := make(http.Header)
	body := strings.Join([]string{
		"#description: Line 1 description",
		"#Line 2 continuation",
		"#allow-export: 0",
		"#valtis-lock-split: 1",
		"#valtis-routing: global",
		"#valtis-allowed-protocols: vless",
		"vless://11111111-2222-3333-4444-555555555555@198.51.100.60:443?security=tls#DE-Node",
	}, "\n")
	sub := Subscription{ID: "sub-alias", URL: "https://example.com/sub/alias"}
	parseSubMetadata(hdr, body, &sub)
	if sub.OwnerPolicy == nil {
		t.Fatal("P1-08: expected OwnerPolicy parsed from body directives")
	}
	if !sub.OwnerPolicy.LockExport || !sub.OwnerPolicy.LockSplitTunneling || sub.RoutingProfile != "global" || len(sub.OwnerPolicy.AllowedProtocols) != 1 || sub.OwnerPolicy.AllowedProtocols[0] != "vless" {
		t.Fatalf("P1-08: canonical directives missed: sub.RoutingProfile=%q op=%+v", sub.RoutingProfile, *sub.OwnerPolicy)
	}

	// P1-10: Fallback UA returning partial OwnerPolicy (only PlanLabel) MUST preserve previous lock flags!
	svc := newAuditTestService(t)
	p1, _ := ParseURI("vless://11111111-2222-3333-4444-555555555555@198.51.100.60:443?security=tls#DE-Node")
	p1.SubID = sub.ID
	svc.replaceSubscriptionProfiles(sub, []Profile{p1})

	partialFallback := Subscription{
		ID:             sub.ID,
		URL:            sub.URL,
		usedFallbackUA: true,
		OwnerPolicy:    &SubscriptionOwnerPolicy{PlanLabel: "PRO"},
	}
	svc.replaceSubscriptionProfiles(partialFallback, []Profile{p1})
	subs := svc.GetSubscriptions()
	if len(subs) != 1 || subs[0].OwnerPolicy == nil || !subs[0].OwnerPolicy.LockExport || !subs[0].OwnerPolicy.LockSplitTunneling || len(subs[0].OwnerPolicy.AllowedProtocols) != 1 {
		t.Fatalf("P1-10: fallback UA partial OwnerPolicy dropped sticky locks: %+v", subs)
	}

	// P1-12: Deletion during refresh MUST NOT resurrect subscription via replaceSubscriptionProfilesIfFresh!
	svc.mu.RLock()
	seqBefore := svc.getSubRefreshSeqLocked(sub.ID)
	svc.mu.RUnlock()
	if _, err := svc.DeleteSubscription(sub.ID); err != nil {
		t.Fatalf("DeleteSubscription: %v", err)
	}
	applied, _, _ := svc.replaceSubscriptionProfilesIfFresh(sub.ID, seqBefore, sub, []Profile{p1})
	if applied || len(svc.GetSubscriptions()) != 0 {
		t.Fatalf("P1-12: deleted subscription was resurrected during refresh (applied=%v subs=%d)", applied, len(svc.GetSubscriptions()))
	}
}

func TestV151_AutoSelectProtocolFilterCustomizationSpeedTestLocksAndSoundZero(t *testing.T) {
	svc := newAuditTestService(t)

	pTrojan, _ := ParseURI("trojan://secretpass@198.51.100.70:443?sni=a.example#Trojan-Disallowed")
	pTrojan.SubID = "sub-proto"
	pVless, _ := ParseURI("vless://11111111-2222-3333-4444-555555555555@198.51.100.71:443?security=tls&sni=b.example#Vless-Allowed")
	pVless.SubID = "sub-proto"
	pOther, _ := ParseURI("vless://22222222-2222-3333-4444-555555555555@198.51.100.72:443?security=tls&sni=c.example#Other-Key")
	pOther.SubID = "sub-other"

	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{
			ID:   "sub-proto",
			Name: "StrictSub",
			OwnerPolicy: &SubscriptionOwnerPolicy{
				AllowedProtocols:  []string{"vless"},
				LockCustomization: true,
				LockSpeedTest:     true,
			},
		},
		{ID: "sub-other", Name: "OtherSub"},
	}
	svc.profiles = []Profile{pTrojan, pVless, pOther}
	svc.activeProfileID = pTrojan.ID
	svc.mu.Unlock()

	// P1-14/P1-15: Auto-select & startup auto-connect exclude disallowed trojan and stay in sub-proto!
	cands, _ := svc.buildSwitchCandidatesForSub("sub-proto")
	if len(cands) != 1 || cands[0].ID != pVless.ID {
		t.Fatalf("P1-15: expected only vless candidate, got %+v", cands)
	}
	if autoID := svc.GetAutoConnectProfileID(); autoID != pVless.ID {
		t.Fatalf("P1-14/15: expected GetAutoConnectProfileID=%q, got %q", pVless.ID, autoID)
	}

	// P1-24: LockCustomization blocks SetSubscriptionIcon, ResetSubscriptionCustomizations, SetLocationOrder, ImportLocationOverridesJSON
	if _, err := svc.SetSubscriptionIcon("sub-proto", "flag:DE"); err == nil {
		t.Fatal("P1-24: SetSubscriptionIcon bypassed LockCustomization")
	}
	if _, err := svc.ResetSubscriptionCustomizations("sub-proto"); err == nil {
		t.Fatal("P1-24: ResetSubscriptionCustomizations bypassed LockCustomization")
	}
	if _, err := svc.SetLocationOrder([]string{pVless.ID, pTrojan.ID, pOther.ID}); err == nil {
		t.Fatal("P1-24: SetLocationOrder bypassed LockCustomization")
	}
	if _, err := svc.ImportLocationOverridesJSON(`{"overrides":{"` + pVless.ID + `":{"customName":"Hacked"}}}`); err == nil {
		t.Fatal("P1-24: ImportLocationOverridesJSON bypassed LockCustomization")
	}

	// P1-25: LockSpeedTest blocks RunFullSpeedTest
	if _, err := svc.RunFullSpeedTest(); err == nil {
		t.Fatal("P1-25: RunFullSpeedTest bypassed LockSpeedTest")
	}

	// P2-19 & P2-21: SoundVolume 0 persists in JSON (no omitempty) & WindowsNative works independently of TrayNotifications!
	nCfg := svc.UpdateNotificationSettings(NotificationSettings{
		ToastInApp:        true,
		WindowsNative:     true,
		TrayNotifications: false,
		NotifyConnect:     true,
		SoundPreset:       "glass",
		SoundVolume:       0,
	})
	rawN, _ := json.Marshal(nCfg)
	if !strings.Contains(string(rawN), `"soundVolume":0`) {
		t.Fatalf("P2-19: SoundVolume 0 omitted from JSON: %s", string(rawN))
	}
	svc.mu.Lock()
	canNative := svc.shouldSendNativeLocked("connect")
	svc.mu.Unlock()
	if !canNative {
		t.Fatal("P2-21: WindowsNative=true with TrayNotifications=false should still allow native OS notification")
	}
}
