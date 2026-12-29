package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

type fakeRemoteTUNRunner struct {
	available   bool
	tunActive   atomic.Bool
	metricsErr  atomic.Value
	stopCalls   atomic.Int32
	statusCalls atomic.Int32
}

func (f *fakeRemoteTUNRunner) IsAvailable() bool { return f.available }
func (f *fakeRemoteTUNRunner) StartTUN(_ []byte) (string, error) {
	f.tunActive.Store(true)
	return "valtis-tun0", nil
}
func (f *fakeRemoteTUNRunner) StopTUN() error {
	f.stopCalls.Add(1)
	f.tunActive.Store(false)
	return nil
}
func (f *fakeRemoteTUNRunner) TUNStatus() (bool, string, error) {
	f.statusCalls.Add(1)
	if !f.tunActive.Load() {
		return false, "", nil
	}
	return true, "valtis-tun0", nil
}
func (f *fakeRemoteTUNRunner) TUNMetrics() (TrafficSnapshot, error) {
	if v := f.metricsErr.Load(); v != nil {
		if err, ok := v.(error); ok && err != nil {
			return TrafficSnapshot{Connections: []ActiveConnection{}}, err
		}
	}
	if !f.tunActive.Load() {
		return TrafficSnapshot{Connections: []ActiveConnection{}}, errors.New("tun session inactive")
	}
	return TrafficSnapshot{TotalDownBytes: 1024, Connections: []ActiveConnection{}}, nil
}
func (f *fakeRemoteTUNRunner) CloseTUNConnection(_ string) error { return nil }

func TestPacket01_TUICNilUserNoPanic(t *testing.T) {
	if _, err := ParseURI("tuic://example.com:443#NoUser"); err == nil {
		t.Fatal("expected error for tuic URI missing userinfo, got nil")
	}
	if _, err := ParseSubscription("tuic://example.com:443#NoUser"); err == nil {
		t.Fatal("expected subscription parse error without panic")
	}
}

func TestPacket01_RemoteTUNInactiveTriggersImmediateTeardownAndCrash(t *testing.T) {
	eng := NewSingBoxEngine(nil)
	runner := &fakeRemoteTUNRunner{available: true}
	eng.SetRemoteTUNRunner(runner)

	var crashCount atomic.Int32
	eng.SetCrashHandler(func(_ string) {
		crashCount.Add(1)
	})

	cfg := RuntimeConfig{
		Profile: Profile{
			ID: "p1", Name: "Node1", Protocol: "direct", Address: "1.1.1.1", Port: 443,
			Outbound: map[string]any{"type": "direct"},
		},
		Mode:       "tun",
		KillSwitch: true,
		Inbounds:   []map[string]any{{"type": "tun", "tag": "tun-in", "interface_name": "valtis-tun0"}},
	}
	if err := eng.Start(cfg); err != nil {
		t.Fatalf("Start via remoteTUN failed: %v", err)
	}
	if eng.Status().State != state.StateConnected {
		t.Fatalf("expected CONNECTED, got %s", eng.Status().State)
	}

	// Simulate ValtisNext SCM service restart between polls: TUN is now inactive
	runner.tunActive.Store(false)
	_ = eng.TrafficSnapshot()

	if eng.Status().State != state.StateIdle {
		t.Fatalf("expected immediate transition to IDLE on tun session inactive, got %s", eng.Status().State)
	}
	if !eng.Metrics().KillSwitchLocked {
		t.Fatal("expected KillSwitchLocked=true after unexpected service TUN loss with KillSwitch enabled")
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for crashCount.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if crashCount.Load() != 1 {
		t.Fatalf("expected onCrash to fire once, got %d", crashCount.Load())
	}
}

func TestPacket01_XrayNonLTEProfileNeverAutoRoutesToLTEBalancer(t *testing.T) {
	rawXray := `{
		"remarks": "Авто #1 · Быстрый Wi-Fi",
		"outbounds": [
			{"tag": "proxy-de", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.10", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none"}]}]}},
			{"tag": "lte-fr", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.20", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none"}]}]}}
		],
		"routing": {
			"balancers": [
				{"tag": "lte-bal", "selector": ["lte-"]}
			],
			"rules": [
				{"type": "field", "domain": ["special.example"], "balancerTag": "lte-bal"}
			]
		}
	}`
	prof := Profile{
		ID:          "auto1",
		Name:        "Авто #1 · Быстрый Wi-Fi",
		Protocol:    "vless",
		Address:     "203.0.113.10",
		Port:        443,
		RawXrayJSON: rawXray,
	}
	rawCfg, err := buildHardenedFullXrayConfig(prof.RawXrayJSON, 10808, "u", "p", nil)
	if err != nil {
		t.Fatalf("buildXrayConfigFromRawJSON failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawCfg, &doc); err != nil {
		t.Fatal(err)
	}
	rt := doc["routing"].(map[string]any)
	rules := rt["rules"].([]any)
	lastRule := rules[len(rules)-1].(map[string]any)
	if bt, _ := lastRule["balancerTag"].(string); bt == "lte-bal" {
		t.Fatalf("BUG 01g3: non-LTE profile catch-all routed into LTE balancer %q!", bt)
	}
	if ot, _ := lastRule["outboundTag"].(string); ot != "proxy-de" {
		t.Fatalf("expected catch-all outboundTag=proxy-de, got %+v", lastRule)
	}
}

func TestPacket01_LockRoutingAndLockDNSIsolationAndOwnerFieldSeparation(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(nil))
	subID := "sub-locked"
	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{
			ID:   subID,
			Name: "Corp",
			URL:  "https://example.com/sub/corp",
			OwnerPolicy: &SubscriptionOwnerPolicy{
				LockRouting: true,
				LockDNS:     true,
				DNSMode:     string(dnsconfig.ModeCustom),
				CustomDNS:   "https://9.9.9.9/dns-query",
			},
		},
	}
	svc.profiles = []Profile{
		{
			ID: "p-locked", SubID: subID, Name: "Locked Node", Protocol: "vless", Address: "203.0.113.5", Port: 443,
			Outbound: map[string]any{"type": "direct"},
		},
	}
	svc.mu.Unlock()

	// Add user global rule (direct for example.org) and global custom LocalDirectDNS
	if _, err := svc.SaveUserRoutingRules([]routing.Rule{{Type: routing.RuleDomainSuffix, Value: "example.org", Action: routing.ActionDirect}}); err != nil {
		t.Fatalf("SaveUserRoutingRules: %v", err)
	}
	if _, err := svc.UpdateDNSConfig(dnsconfig.Config{
		Mode:           dnsconfig.ModeDoH,
		DoHPreset:      "google",
		LocalDirectDNS: "8.8.4.4",
		RUDirectDNS:    true,
		BlockAds:       true,
	}); err != nil {
		t.Fatalf("UpdateDNSConfig: %v", err)
	}

	// Verify LockRouting isolates locked subscription from mutable user global rules (01g4)
	effEng, effProf, _, _, _, locked, err := svc.resolveProfileRoutingAndChain(svc.profiles[0])
	if err != nil {
		t.Fatalf("resolveProfileRoutingAndChain: %v", err)
	}
	if !locked || effProf != routing.ProfileSmart {
		t.Fatalf("expected locked=true and fail-closed Smart profile, got locked=%v prof=%s", locked, effProf)
	}
	if len(effEng.UserRules()) != 0 {
		t.Fatalf("BUG 01g4: user global rules leaked into locked subscription routing engine: %+v", effEng.UserRules())
	}

	// Verify LockDNS isolates locked subscription from user's mutable RUDirectDNS/LocalDirectDNS/BlockAds (01g24)
	effDNS, err := svc.effectiveDNSForProfile(svc.profiles[0])
	if err != nil {
		t.Fatalf("effectiveDNSForProfile: %v", err)
	}
	if effDNS.CustomURL != "https://9.9.9.9/dns-query" || effDNS.RUDirectDNS || effDNS.LocalDirectDNS == "8.8.4.4" {
		t.Fatalf("BUG 01g24: global DNS fields bled into owner-locked DNS: %+v", effDNS)
	}

	// Verify SetSubscriptionRoutingProfile writes ONLY Policy (not owner RoutingProfile) (01g5 / 01g44)
	svc.mu.Lock()
	svc.subscriptions[0].OwnerPolicy = nil
	svc.mu.Unlock()
	if _, err := svc.SetSubscriptionRoutingProfile(subID, "direct"); err != nil {
		t.Fatalf("SetSubscriptionRoutingProfile: %v", err)
	}
	svc.mu.RLock()
	if svc.subscriptions[0].RoutingProfile != "" {
		t.Fatalf("BUG 01g5: user SetSubscriptionRoutingProfile polluted owner RoutingProfile=%q", svc.subscriptions[0].RoutingProfile)
	}
	if svc.subscriptions[0].Policy == nil || svc.subscriptions[0].Policy.RoutingProfile != "direct" {
		t.Fatalf("expected user override in Policy, got %+v", svc.subscriptions[0].Policy)
	}
	svc.mu.RUnlock()
}

func TestPacket01_HTTP206RejectedVMessTransportsAndSingleHTTPProxy(t *testing.T) {
	// 1. HTTP 206 Partial Content MUST be rejected (01g28)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-100/500")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@203.0.113.1:443#Partial\n"))
	}))
	defer srv.Close()
	if _, _, err := FetchSubscription(srv.URL+"/sub/t1", FetchOptions{}); err == nil || !strings.Contains(err.Error(), "206") {
		t.Fatalf("expected HTTP 206 Partial Content rejection, got err=%v", err)
	}

	// 2. Single standalone HTTP proxy URI must parse via ParseSubscriptionWithStats (01g31)
	profs, skipped, err := ParseSubscriptionWithStats("http://proxy.example.com:8080#MyHTTPProxy")
	if err != nil || skipped != 0 || len(profs) != 1 || profs[0].Protocol != "http" {
		t.Fatalf("expected standalone http proxy parsed cleanly, got profs=%+v skipped=%d err=%v", profs, skipped, err)
	}

	// 3. VMess JSON gRPC + scy + aid preserved (01g32)
	vmessJSON := `{"v":"2","ps":"VMessGRPC","add":"203.0.113.9","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"chacha20-poly1305","net":"grpc","path":"my-grpc-svc","tls":"tls","sni":"cdn.example.com"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	vp, err := ParseURI(vmessURI)
	if err != nil {
		t.Fatalf("ParseURI vmess grpc failed: %v", err)
	}
	if vp.Outbound["security"] != "chacha20-poly1305" {
		t.Fatalf("expected scy=chacha20-poly1305, got %v", vp.Outbound["security"])
	}
	tr, _ := vp.Outbound["transport"].(map[string]any)
	if tr == nil || tr["type"] != "grpc" || tr["service_name"] != "my-grpc-svc" {
		t.Fatalf("expected grpc transport preserved, got %+v", vp.Outbound["transport"])
	}
}

func TestPacket01_FallbackUAPreservesOwnerLocksAndRefreshSeqGuardsRace(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(nil))
	sub := Subscription{
		ID:           "sub-sticky",
		Name:         "StickySub",
		URL:          "https://example.com/sub/s1",
		HideServerIP: true,
		LockTSPU:     true,
		OwnerPolicy:  &SubscriptionOwnerPolicy{LockRouting: true, LockDNS: true},
	}
	p1 := Profile{ID: "p1", SubID: sub.ID, Name: "N1", Protocol: "vless", Address: "203.0.113.1", Port: 443}
	svc.replaceSubscriptionProfiles(sub, []Profile{p1})

	svc.mu.RLock()
	seq1 := svc.getSubRefreshSeqLocked(sub.ID)
	svc.mu.RUnlock()

	// Simulate manual refresh advancing sequence within the same second
	svc.replaceSubscriptionProfiles(sub, []Profile{p1})
	// Stale background refresh using seq1 MUST NOT overwrite!
	staleSub := Subscription{ID: sub.ID, Name: "StaleName", URL: sub.URL}
	applied, _, _ := svc.replaceSubscriptionProfilesIfFresh(sub.ID, seq1, staleSub, []Profile{p1})
	if applied {
		t.Fatal("BUG 01g34: stale same-second background refresh overwrote newer manual refresh")
	}

	// Fallback UA refresh omitting owner locks MUST preserve sticky HideServerIP/LockTSPU/OwnerPolicy (01g33)
	fallbackSub := Subscription{ID: sub.ID, Name: "StickySub", URL: sub.URL, usedFallbackUA: true}
	svc.replaceSubscriptionProfiles(fallbackSub, []Profile{p1})
	svc.mu.RLock()
	got := svc.subscriptions[0]
	svc.mu.RUnlock()
	if !got.HideServerIP || !got.LockTSPU || got.OwnerPolicy == nil || !got.OwnerPolicy.LockRouting {
		t.Fatalf("BUG 01g33: fallback UA dropped sticky owner locks: %+v", got)
	}
}

func TestPacket01_SelfChainRejectedAndReloadKillSwitchAccurate(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(nil))
	p := Profile{ID: "node-a", Name: "Node A", Protocol: "vless", Address: "203.0.113.5", Port: 443, Outbound: map[string]any{"type": "direct"}}
	svc.mu.Lock()
	svc.profiles = []Profile{p}
	svc.settings.DefaultChainEntryID = "node-a"
	svc.mu.Unlock()

	_, _, _, _, _, _, err := svc.resolveProfileRoutingAndChain(p)
	if err == nil {
		t.Fatal("BUG 01g17: expected self-chaining (DefaultChainEntryID == chosen.ID) to fail closed")
	}

	// Reload from KillSwitch=true -> KillSwitch=false with failing Start MUST NOT falsely report KillSwitchLocked=true (01m4)
	eng := NewSingBoxEngine(nil)
	eng.mu.Lock()
	eng.lastCfg.KillSwitch = true
	eng.killSwitchArmed = true
	eng.mu.Unlock()
	_ = eng.Reload(RuntimeConfig{
		Profile:    Profile{ID: "bad", Name: "Bad", Protocol: "vless", Outbound: map[string]any{"type": "nonexistent-proto"}},
		Mode:       "proxy",
		KillSwitch: false,
	})
	if eng.Metrics().KillSwitchLocked {
		t.Fatal("BUG 01m4: Reload(KillSwitch=false) falsely marked KillSwitchLocked=true after disarming WFP")
	}
}
