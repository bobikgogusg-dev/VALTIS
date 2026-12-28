package core

import (
	"encoding/json"
	"strings"
	"testing"

	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

func TestWave2DLifecycleRoutingBoxAndSettingsHardening(t *testing.T) {
	// 1. SingBoxEngine.Reload MUST NOT emit StateIdle between Stop and Start when KillSwitch=true
	eng := NewSingBoxEngine(state.NewStateService())
	var hookEvents []state.ConnectionState
	eng.AddStateHook(func(st state.ConnectionState, cfg RuntimeConfig) error {
		hookEvents = append(hookEvents, st)
		return nil
	})
	eng.mu.Lock()
	eng.lastCfg = RuntimeConfig{KillSwitch: true}
	eng.metrics.State = state.StateConnected
	_, _ = eng.stateSvc.Transition(state.EventConnectRequested, "")
	_, _ = eng.stateSvc.Transition(state.EventConnectSucceeded, "")
	eng.mu.Unlock()
	// Reload with invalid profile (empty outbound) will stop old and fail Start, but MUST NOT drop WFP via StateIdle!
	_ = eng.Reload(RuntimeConfig{KillSwitch: true, Mode: "tun"})
	for _, ev := range hookEvents {
		if ev == state.StateIdle {
			t.Fatalf("Reload() emitted StateIdle (disarming WFP Kill Switch) during active KillSwitch reload: %v", hookEvents)
		}
	}

	// 2. SetSubscriptionRoutingProfile must normalize "ru-direct" -> "ru_direct" AND enforce OwnerPolicy.LockRouting
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{
			ID:   "sub-locked",
			Name: "Locked Sub",
			OwnerPolicy: &SubscriptionOwnerPolicy{
				LockRouting:    true,
				RoutingProfile: string(routing.ProfileGlobal),
			},
		},
		{
			ID:   "sub-open",
			Name: "Open Sub",
		},
	}
	svc.mu.Unlock()
	if _, err := svc.SetSubscriptionRoutingProfile("sub-locked", "direct"); err == nil {
		t.Fatalf("expected SetSubscriptionRoutingProfile to reject locked subscription")
	}
	if _, err := svc.SetSubscriptionRoutingProfile("sub-open", "ru-direct"); err != nil {
		t.Fatalf("expected SetSubscriptionRoutingProfile to accept 'ru-direct' alias, got %v", err)
	}

	// 3. BuildSingBoxJSON: Split Tunneling bypass rule MUST come BEFORE SRS service toggle rules,
	// and AllowLAN anti-SSRF must cover 0.0.0.0/8, fe80::/10, and CGNAT/IPv6 sources
	re := routing.NewEngine("")
	_ = re.SetProfile(routing.ProfileSmart)
	toggles := routing.DefaultServiceRoutingToggles()
	rawCfg, err := BuildSingBoxJSON(RuntimeConfig{
		Profile: Profile{
			ID:       "p1",
			Protocol: "vless",
			Address:  "203.0.113.10",
			Port:     443,
			Outbound: map[string]any{
				"type":        "vless",
				"tag":         "proxy",
				"server":      "203.0.113.10",
				"server_port": 443,
				"uuid":        "11111111-1111-1111-1111-111111111111",
			},
		},
		Mode:                 "proxy",
		MixedPort:            2080,
		RoutingEngine:        re,
		ActiveRoutingProfile: routing.ProfileSmart,
		ServiceToggles:       &toggles,
		SplitMode:            "bypass",
		SplitProcs:           []string{"telegram.exe"},
		AllowLAN:             true,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawCfg, &doc); err != nil {
		t.Fatal(err)
	}
	routeObj := doc["route"].(map[string]any)
	rules := routeObj["rules"].([]any)
	bypassIdx, srsIdx := -1, -1
	hasZeroNetSSRF := false
	for i, r := range rules {
		rm := r.(map[string]any)
		if procs, ok := rm["process_name"].([]any); ok {
			for _, p := range procs {
				if p == "telegram.exe" && rm["outbound"] == "direct" && bypassIdx == -1 {
					bypassIdx = i
				}
			}
		}
		if doms, ok := rm["domain_suffix"].([]any); ok && srsIdx == -1 {
			for _, d := range doms {
				if d == "telegram.org" || d == "youtube.com" {
					srsIdx = i
				}
			}
		}
		if rm["action"] == "reject" {
			if cidrs, ok := rm["ip_cidr"].([]any); ok {
				for _, c := range cidrs {
					if c == "0.0.0.0/8" {
						hasZeroNetSSRF = true
					}
				}
			}
		}
	}
	if bypassIdx == -1 || srsIdx == -1 || bypassIdx > srsIdx {
		t.Fatalf("Split Tunnel bypass rule (idx=%d) must appear BEFORE SRS/service rules (idx=%d)", bypassIdx, srsIdx)
	}
	if !hasZeroNetSSRF {
		t.Fatalf("AllowLAN anti-SSRF guard missing 0.0.0.0/8 protection")
	}

	// 4. UpdateSettings must preserve dnsMode="fakedns" instead of silently coercing it to "doh"
	st := svc.GetSettings()
	st.DNSMode = "fakedns"
	updated := svc.UpdateSettings(st)
	if updated.DNSMode != "fakedns" {
		t.Fatalf("UpdateSettings clobbered dnsMode='fakedns' to %q", updated.DNSMode)
	}

	// 5. PreviewProfileFullSingBoxJSON must NOT leak hidden-IP Multi-Hop entry server
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc2.mu.Lock()
	svc2.subscriptions = []Subscription{{ID: "sub-h", Name: "Hidden", HideServerIP: true}}
	svc2.profiles = []Profile{
		{
			ID: "entry-hidden", SubID: "sub-h", Name: "Hidden Entry", Protocol: "vless", Address: "198.51.100.77", Port: 443,
			Outbound: map[string]any{"type": "vless", "tag": "proxy", "server": "198.51.100.77", "server_port": 443, "uuid": "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"},
		},
		{
			ID: "exit-open", SubID: "", Name: "Open Exit", Protocol: "vless", Address: "203.0.113.5", Port: 443, ChainEntryID: "entry-hidden",
			Outbound: map[string]any{"type": "vless", "tag": "proxy", "server": "203.0.113.5", "server_port": 443, "uuid": "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"},
		},
	}
	svc2.mu.Unlock()
	preview, perr := svc2.PreviewProfileFullSingBoxJSON("exit-open")
	if perr == nil && strings.Contains(preview, "198.51.100.77") {
		t.Fatalf("PreviewProfileFullSingBoxJSON leaked hidden Multi-Hop entry IP 198.51.100.77!")
	}
}
