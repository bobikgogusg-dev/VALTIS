package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"valtis-next/backend/automation"
	"valtis-next/backend/autoswitch"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/netselect"
	"valtis-next/backend/packet"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestDefaultKillSwitchIsFalseForSplitRouting(t *testing.T) {
	if DefaultClientSettings().KillSwitch {
		t.Fatal("expected DefaultClientSettings().KillSwitch to be false so Smart / RU Direct split routing works out of the box")
	}
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if svc.GetSettings().KillSwitch {
		t.Fatal("expected new CoreService KillSwitch default to be false")
	}
	st := svc.GetSettings()
	st.KillSwitch = true
	svc.UpdateSettings(st)
	if err := svc.ResetToSafeDefaults(); err != nil {
		t.Fatalf("ResetToSafeDefaults failed: %v", err)
	}
	if svc.GetSettings().KillSwitch {
		t.Fatal("expected ResetToSafeDefaults to set KillSwitch=false")
	}
}

func TestUpdateSettingsPreservesAuxiliaryFields(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.SetCloseToTray(false)
	svc.SetProxyGuardEnabled(false)
	customToggles := routing.ServiceRoutingToggles{
		YouTubeProxy:  false,
		DiscordProxy:  true,
		AIProxy:       true,
		TelegramProxy: false,
		RUDirect:      true,
		BlockAds:      false,
	}
	if _, err := svc.SetServiceRoutingToggles(customToggles); err != nil {
		t.Fatalf("SetServiceRoutingToggles: %v", err)
	}
	svc.mu.Lock()
	svc.settings.DefaultChainEntryID = "entry-hop-42"
	svc.settings.ManualPinned = true
	svc.settings.ManualCollapsed = true
	svc.mu.Unlock()

	// Simulate partial payload from Advanced General tab omitting pointer/auxiliary fields
	updated := svc.UpdateSettings(ClientSettings{
		ProtocolMode:   "compat",
		PreferredProto: "valtis-ghost",
		Mode:           "proxy",
		DNSMode:        "doh",
		CustomDNS:      "https://1.1.1.1/dns-query",
		KillSwitch:     false,
		BatteryMode:    true,
		SendHWID:       true,
		Seed:           77,
		SplitProcesses: []string{"steam.exe"},
		MixedPort:      2080,
	})

	if updated.CloseToTray == nil || *updated.CloseToTray != false {
		t.Fatalf("UpdateSettings wiped CloseToTray=false: got %v", updated.CloseToTray)
	}
	if updated.ProxyGuard == nil || *updated.ProxyGuard != false {
		t.Fatalf("UpdateSettings wiped ProxyGuard=false: got %v", updated.ProxyGuard)
	}
	if updated.ServiceToggles == nil || updated.ServiceToggles.YouTubeProxy != false || updated.ServiceToggles.BlockAds != false {
		t.Fatalf("UpdateSettings wiped ServiceToggles: got %+v", updated.ServiceToggles)
	}
	if updated.DefaultChainEntryID != "entry-hop-42" {
		t.Fatalf("UpdateSettings wiped DefaultChainEntryID: got %q", updated.DefaultChainEntryID)
	}
	if !updated.ManualPinned || !updated.ManualCollapsed {
		t.Fatalf("UpdateSettings wiped ManualPinned/ManualCollapsed: pinned=%v collapsed=%v", updated.ManualPinned, updated.ManualCollapsed)
	}
}

func TestXraySidecarDNSBypassForDomainHost(t *testing.T) {
	cfg := RuntimeConfig{
		Profile: Profile{
			ID:       "xray-domain-1",
			Name:     "FI XHTTP Domain",
			Protocol: "vless",
			Address:  "xhttp-node.example.com",
			Port:     443,
			Outbound: map[string]any{
				"type":        "socks",
				"tag":         "proxy",
				"server":      "127.0.0.1",
				"server_port": 24444,
			},
		},
		Mode:           "tun",
		XrayBypassHost: "xhttp-node.example.com",
		Inbounds: []map[string]any{
			{
				"type":           "tun",
				"tag":            "tun-in",
				"interface_name": "valtis-tun0",
				"address":        []string{"172.19.0.1/30"},
				"auto_route":     true,
				"stack":          "mixed",
			},
		},
	}

	raw, err := BuildSingBoxJSON(cfg)
	if err != nil {
		t.Fatalf("BuildSingBoxJSON failed: %v", err)
	}
	if _, err := ParseSingBoxOptions(context.Background(), raw); err != nil {
		t.Fatalf("ParseSingBoxOptions rejected Xray DNS bypass JSON: %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}
	dnsObj, _ := doc["dns"].(map[string]any)
	rules, _ := dnsObj["rules"].([]any)
	sawDomainDirect := false
	sawXrayProcDirect := false
	for _, item := range rules {
		r, _ := item.(map[string]any)
		srv, _ := r["server"].(string)
		if srv != "dns-direct" {
			continue
		}
		if doms, ok := r["domain"].([]any); ok {
			for _, d := range doms {
				if d == "xhttp-node.example.com" {
					sawDomainDirect = true
				}
			}
		}
		if procs, ok := r["process_name"].([]any); ok {
			for _, p := range procs {
				if p == "xray.exe" {
					sawXrayProcDirect = true
				}
			}
		}
	}
	if !sawDomainDirect {
		t.Fatal("expected domain-based XrayBypassHost to be routed to dns-direct in dns.rules")
	}
	if !sawXrayProcDirect {
		t.Fatal("expected xray.exe process_name to be routed to dns-direct in dns.rules")
	}
}

func TestHotReloadAndPacketTuningPreserveTunnelConfig(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(filepath.Join(t.TempDir(), "state.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// Configure TunnelEngine explicitly to SOCKS5 on a dedicated test port so hot-reload must keep it
	tcfg := tunnel.DefaultConfig()
	tcfg.Mode = tunnel.ModeSOCKS5
	tcfg.SOCKS5Port = 29451
	if _, err := svc.UpdateTunnelConfig(tcfg); err != nil {
		t.Fatalf("UpdateTunnelConfig failed: %v", err)
	}

	// Add a valid profile and connect
	uri := "ss://YWVzLTI1Ni1nY206c2VjcmV0@127.0.0.1:8388#Reload-Test"
	if _, err := svc.StartProfile(uri); err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	defer func() { _ = svc.Stop() }()

	if st := svc.GetTunnelStatus(); !st.Active || st.ActiveMode != tunnel.ModeSOCKS5 {
		t.Fatalf("expected active SOCKS5 tunnel before hot reload, got %+v", st)
	}

	// Trigger hot-reload via 1-click service toggle (previously bypassed TunnelEngine!)
	if _, err := svc.SetServiceRoutingToggles(routing.DefaultServiceRoutingToggles()); err != nil {
		t.Fatalf("SetServiceRoutingToggles failed: %v", err)
	}
	if st := svc.GetTunnelStatus(); !st.Active || st.ActiveMode != tunnel.ModeSOCKS5 {
		t.Fatalf("hotReloadIfConnected broke active tunnel mode: got %+v", st)
	}
	if status, _ := svc.GetState(); status.State != state.StateConnected {
		t.Fatalf("expected CONNECTED after SetServiceRoutingToggles reload, got %s", status.State)
	}

	// Trigger hot-reload via UpdatePacketTuning (previously bypassed TunnelEngine!)
	if _, err := svc.UpdatePacketTuning(packet.DefaultTuningConfig()); err != nil {
		t.Fatalf("UpdatePacketTuning failed: %v", err)
	}
	if st := svc.GetTunnelStatus(); !st.Active || st.ActiveMode != tunnel.ModeSOCKS5 {
		t.Fatalf("UpdatePacketTuning broke active tunnel mode: got %+v", st)
	}
	if status, _ := svc.GetState(); status.State != state.StateConnected {
		t.Fatalf("expected CONNECTED after UpdatePacketTuning reload, got %s", status.State)
	}
}

func TestFullDiskPersistenceAcrossRestarts(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "valtis_next_data.json")
	svc1 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	_ = svc1.AttachStorage(storePath)

	// 1. Automation config (AutoConnectOnLaunch avoids mutating host HKCU Run key while verifying disk persistence)
	autoCfg := automation.DefaultConfig()
	autoCfg.AutoConnect = automation.AutoConnectOnLaunch
	autoCfg.SubIntervalHours = 6
	if _, err := svc1.UpdateAutomationConfig(autoCfg); err != nil {
		t.Fatalf("UpdateAutomationConfig failed: %v", err)
	}

	// 2. Full DNS config (DoH Google + custom local direct DNS + AdBlock off)
	dnsCfg := dnsconfig.DefaultConfig()
	dnsCfg.Mode = dnsconfig.ModeDoH
	dnsCfg.DoHPreset = dnsconfig.DoHGoogle
	dnsCfg.LocalDirectDNS = "77.88.8.1"
	dnsCfg.RUDirectDNS = false
	dnsCfg.BlockAds = false
	if _, err := svc1.UpdateDNSConfig(dnsCfg); err != nil {
		t.Fatalf("UpdateDNSConfig failed: %v", err)
	}

	// 3. AutoSwitch config
	asCfg := autoswitch.DefaultConfig()
	asCfg.SwitchMode = autoswitch.ModeSwitch
	asCfg.TriggerTimeoutSec = 12
	if _, err := svc1.UpdateAutoSwitchConfig(asCfg); err != nil {
		t.Fatalf("UpdateAutoSwitchConfig failed: %v", err)
	}

	// 4. AutoProtocol policy
	if _, err := svc1.SetAutoProtocolPolicy(string(netselect.PolicyForceAnchor)); err != nil {
		t.Fatalf("SetAutoProtocolPolicy failed: %v", err)
	}

	// 5. Active routing preset
	if _, err := svc1.SetRoutingProfile(string(routing.ProfileGlobal)); err != nil {
		t.Fatalf("SetRoutingProfile failed: %v", err)
	}

	// Simulate fresh app restart from disk
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("svc2 AttachStorage failed: %v", err)
	}

	if got := svc2.GetAutomationConfig(); got.AutoConnect != automation.AutoConnectOnLaunch || got.SubIntervalHours != 6 {
		t.Fatalf("AutomationConfig did not persist across restart: got %+v", got)
	}
	if got := svc2.GetDNSConfig(); got.DoHPreset != dnsconfig.DoHGoogle || got.LocalDirectDNS != "77.88.8.1" || got.RUDirectDNS || got.BlockAds {
		t.Fatalf("DNSConfig did not persist across restart: got %+v", got)
	}
	if got := svc2.GetAutoSwitchConfig(); got.SwitchMode != autoswitch.ModeSwitch || got.TriggerTimeoutSec != 12 {
		t.Fatalf("AutoSwitchConfig did not persist across restart: got %+v", got)
	}
	if got := svc2.GetAutoProtocolState(); got.Policy != netselect.PolicyForceAnchor {
		t.Fatalf("AutoProtocolPolicy did not persist across restart: got %+v", got)
	}
	if got := svc2.GetRoutingState(); got.ActiveProfile != routing.ProfileGlobal {
		t.Fatalf("ActiveRoutingProfile did not persist across restart: got %+v", got)
	}
}
