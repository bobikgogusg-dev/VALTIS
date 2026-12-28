package u2e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/core"
	"valtis-next/backend/custom"
	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
	"valtis-next/backend/tunnel"
)

func TestU2_DPAPIMigrationAllThreeStores(t *testing.T) {
	dir := t.TempDir()

	// 1. Seed plaintext valtis_next_data.json, deleted_cache.json, tunnel_config.json
	dataPath := filepath.Join(dir, "valtis_next_data.json")
	plainData := `{"profiles":[{"id":"p1","name":"DE","protocol":"vless","address":"203.0.113.10","port":443,"rawUri":"vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443#DE"}]}`
	if err := os.WriteFile(dataPath, []byte(plainData), 0o600); err != nil {
		t.Fatal(err)
	}
	delPath := filepath.Join(dir, "deleted_cache.json")
	plainDel := `{"d1":{"id":"d1","name":"Old","protocol":"vless","address":"203.0.113.11","port":443,"rawUri":"vless://11111111-1111-1111-1111-111111111111@203.0.113.11:443#Old","deletedAt":"2026-12-27T10:00:00Z"}}`
	if err := os.WriteFile(delPath, []byte(plainDel), 0o600); err != nil {
		t.Fatal(err)
	}
	tunPath := filepath.Join(dir, "tunnel_config.json")
	legacyTunCfg := tunnel.DefaultConfig()
	legacyTunCfg.Mode = tunnel.ModeMixed
	legacyTunCfg.AllowLAN = true
	legacyTunCfg.Username = "lanuser"
	legacyTunCfg.Password = "super-secret-lan-password"
	plainTun, err := json.Marshal(legacyTunCfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tunPath, plainTun, 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Open all three stores cleanly (isolated dir, zero touch to real %LOCALAPPDATA% or WinINET)
	svc := core.NewCoreService(core.NewSingBoxEngine(nil))
	if err := svc.AttachStorage(dataPath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	_ = custom.NewStore(dir)
	_ = tunnel.NewEngine(dir, nil)

	// 3. Verify all three migrated immediately on startup to DPAPI (Windows) with ZERO plaintext secrets on disk
	for _, check := range []struct {
		name   string
		path   string
		secret string
	}{
		{"valtis_next_data.json", dataPath, "vless://11111111"},
		{"deleted_cache.json", delPath, "vless://11111111"},
		{"tunnel_config.json", tunPath, "super-secret-lan-password"},
	} {
		raw, err := os.ReadFile(check.path)
		if err != nil {
			t.Fatalf("read %s: %v", check.name, err)
		}
		if runtime.GOOS == "windows" && !bytes.HasPrefix(raw, []byte("VALTIS_DPAPI_V1:")) {
			t.Fatalf("%s did not migrate to VALTIS_DPAPI_V1 on startup (prefix=%q)", check.name, string(raw[:min(24, len(raw))]))
		}
		if bytes.Contains(raw, []byte(check.secret)) {
			t.Fatalf("%s still contains plaintext secret %q after startup migration!", check.name, check.secret)
		}
	}
	t.Log("U2 DPAPI migration PASS: valtis_next_data.json, deleted_cache.json, tunnel_config.json all VALTIS_DPAPI_V1 with 0 plaintext secrets")
}

func TestU2_SubscriptionOrderAutoNoLTEOwnerUpdatesQuotaCountersAndLocks(t *testing.T) {
	dir := t.TempDir()
	var rotation atomic.Int32
	rotation.Store(1)

	// Sub 1: Locked Happ-style JSON array with AUTO #1, Germany, and LTE-AUTO + HideServerIP + LockTSPU + Owner Updates + LTE Quota Bar
	sub1Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rot := rotation.Load()
		sni := fmt.Sprintf("cdn-rot%d.example.com", rot)
		w.Header().Set("profile-title", "LockedCorpSub")
		w.Header().Set("hide-server-ip", "1")
		w.Header().Set("lock-tspu-settings", "1")
		w.Header().Set("subscription-userinfo", "upload=1048576; download=2097152; total=10737418240; expire=1900000000")
		w.Header().Set("traffic-bar-2", "LTE|75MB|15GB")
		w.Header().Set("valtis-updates", `[{"id":"upd-1","title":"Новые узлы","body":"Обновлены европейские серверы","badge":"NEW","tone":"info"}]`)
		payload := fmt.Sprintf(`[
			{
				"remarks": "Авто #1 · Быстрый Wi-Fi",
				"outbounds": [
					{"tag": "eu-1", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.10", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none"}]}]}, "streamSettings": {"network": "xhttp", "security": "tls", "tlsSettings": {"serverName": "%s"}}}
				],
				"routing": {
					"balancers": [{"tag": "auto-bal", "selector": ["eu-"]}],
					"rules": [{"type": "field", "port": "0-65535", "balancerTag": "auto-bal"}]
				}
			},
			{
				"remarks": "Германия · Напрямую",
				"outbounds": [
					{"tag": "de-1", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.20", "port": 443, "users": [{"id": "22222222-2222-2222-2222-222222222222", "encryption": "none"}]}]}, "streamSettings": {"network": "tcp", "security": "tls", "tlsSettings": {"serverName": "%s"}}}
				]
			},
			{
				"remarks": "Авто · LTE (Белые списки)",
				"outbounds": [
					{"tag": "lte-1", "protocol": "vless", "settings": {"vnext": [{"address": "203.0.113.30", "port": 443, "users": [{"id": "33333333-3333-3333-3333-333333333333", "encryption": "none"}]}]}, "streamSettings": {"network": "xhttp", "security": "tls", "tlsSettings": {"serverName": "%s"}}}
				]
			}
		]`, sni, sni, sni)
		_, _ = w.Write([]byte(payload))
	}))
	defer sub1Srv.Close()

	// Sub 2: Unlocked personal subscription (verifies per-sub isolation & zero clobbering of Sub 1)
	sub2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "OpenPersonalSub")
		_, _ = w.Write([]byte("vless://44444444-4444-4444-4444-444444444444@198.51.100.55:443?security=tls&sni=open.example.com#Netherlands-Open\n"))
	}))
	defer sub2Srv.Close()

	svc := core.NewCoreService(core.NewSingBoxEngine(nil))
	if err := svc.AttachStorage(filepath.Join(dir, "valtis_next_data.json")); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	// Disable global HideServerIPs so we prove Sub 1 STILL masks IP (owner lock) while Sub 2 reveals IP!
	svc.SetHideServerIPs(false)

	profs, err := svc.ImportProfiles(sub1Srv.URL + "/sub/corp")
	if err != nil {
		t.Fatalf("ImportProfiles sub1 failed: %v", err)
	}
	if len(profs) != 3 {
		t.Fatalf("expected 3 profiles from sub1, got %d", len(profs))
	}
	wantOrder := []string{"Авто #1 · Быстрый Wi-Fi", "Германия · Напрямую", "Авто · LTE (Белые списки)"}
	for i, wName := range wantOrder {
		if profs[i].Name != wName {
			t.Fatalf("initial order mismatch at %d: got %q want %q", i, profs[i].Name, wName)
		}
		if profs[i].Address != "" {
			t.Fatalf("hide-server-ip=1 leaked address %q on profile %q (expected empty scrubbed address)", profs[i].Address, profs[i].Name)
		}
	}

	subs := svc.GetSubscriptions()
	if len(subs) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subs))
	}
	sub1 := subs[0]
	if len(sub1.QuotaBars) != 2 || sub1.QuotaBars[1].Kind != "lte" {
		t.Fatalf("expected 2 quota bars (main + lte), got %+v", sub1.QuotaBars)
	}
	if len(sub1.Updates) != 1 || sub1.UpdatesHash == "" || sub1.UpdatesReadHash != "" {
		t.Fatalf("expected 1 unread owner update card, got %+v hash=%q read=%q", sub1.Updates, sub1.UpdatesHash, sub1.UpdatesReadHash)
	}
	// Mark owner update hidden & read
	subsAfterRead := svc.SetSubscriptionUpdatesState(sub1.ID, true, true)
	if !subsAfterRead[0].UpdatesHidden || subsAfterRead[0].UpdatesReadHash != sub1.UpdatesHash {
		t.Fatalf("SetSubscriptionUpdatesState failed: %+v", subsAfterRead[0])
	}

	// Owner TSPU lock MUST reject changes on Sub 1
	if _, err := svc.UpdateSubscriptionTSPU(sub1.ID, core.SubscriptionTSPUConfig{Enabled: true, FragmentMode: "off"}); err == nil {
		t.Fatal("expected lock-tspu-settings=1 to reject user TSPU override on Sub 1")
	}

	// Rotate parameters on Sub 1 and refresh: exact order MUST survive rotation!
	rotation.Store(2)
	profsRefreshed, err := svc.RefreshSingleSubscription(sub1.ID)
	if err != nil {
		t.Fatalf("RefreshSingleSubscription: %v", err)
	}
	for i, wName := range wantOrder {
		if profsRefreshed[i].Name != wName {
			t.Fatalf("post-rotation order mismatch at %d: got %q want %q", i, profsRefreshed[i].Name, wName)
		}
	}

	// AutoSelect on Sub 1 MUST NEVER pick LTE even if LTE had low latency!
	bestID, err := svc.SelectAutoBestServerForSub(sub1.ID)
	if err != nil {
		t.Fatalf("SelectAutoBestServerForSub: %v", err)
	}
	for _, p := range profsRefreshed {
		if p.ID == bestID && strings.Contains(strings.ToLower(p.Name), "lte") {
			t.Fatalf("SelectAutoBestServerForSub illegally auto-selected LTE profile %q!", p.Name)
		}
	}

	// Import Sub 2: Sub 2 shows real IP (unlocked), allows TSPU edit, and NEVER resets Sub 1's state!
	profs2, err := svc.ImportProfiles(sub2Srv.URL + "/sub/open")
	if err != nil {
		t.Fatalf("ImportProfiles sub2 failed: %v", err)
	}
	var sub2ID string
	for _, sb := range svc.GetSubscriptions() {
		if sb.ID != sub1.ID {
			sub2ID = sb.ID
		}
	}
	if _, err := svc.UpdateSubscriptionTSPU(sub2ID, core.SubscriptionTSPUConfig{Enabled: true, FragmentMode: "aggressive"}); err != nil {
		t.Fatalf("expected unlocked sub2 TSPU edit to succeed, got %v", err)
	}
	foundOpenIP := false
	for _, p := range profs2 {
		if p.SubID == sub2ID && p.Address == "198.51.100.55" {
			foundOpenIP = true
		}
		if p.SubID == sub1.ID && p.Address != "" {
			t.Fatalf("adding sub2 broke hide-server-ip on sub1 (%q)", p.Address)
		}
	}
	if !foundOpenIP {
		t.Fatal("expected unlocked sub2 to display real IP when global HideServerIPs=false")
	}

	// Custom traffic counters: 0..3 create, rename, pause, reset, reject 4th, delete
	st, err := svc.CreateCustomTrafficCounter("Игры")
	if err != nil || len(st.Custom) != 1 {
		t.Fatalf("create counter 1 failed: %+v err=%v", st, err)
	}
	c1ID := st.Custom[0].ID
	if _, err := svc.CreateCustomTrafficCounter("Работа"); err != nil {
		t.Fatalf("create counter 2: %v", err)
	}
	st3, err := svc.CreateCustomTrafficCounter("YouTube")
	if err != nil || len(st3.Custom) != 3 {
		t.Fatalf("create counter 3: %+v err=%v", st3, err)
	}
	if _, err := svc.CreateCustomTrafficCounter("Четвертый"); err == nil {
		t.Fatal("expected 4th custom traffic counter to be rejected (max 3)")
	}
	if stR, err := svc.RenameCustomTrafficCounter(c1ID, "Игры 2"); err != nil || stR.Custom[0].Name != "Игры 2" {
		t.Fatalf("rename counter failed: %+v err=%v", stR, err)
	}
	if stP, err := svc.ToggleCustomTrafficCounterPause(c1ID); err != nil || !stP.Custom[0].Paused {
		t.Fatalf("pause counter failed: %+v err=%v", stP, err)
	}
	if _, err := svc.ResetTrafficCounter(c1ID); err != nil {
		t.Fatalf("reset counter failed: %v", err)
	}
	if stD, err := svc.DeleteCustomTrafficCounter(c1ID); err != nil || len(stD.Custom) != 2 {
		t.Fatalf("delete counter failed: %+v err=%v", stD, err)
	}
	t.Log("U2 Subscription order/rotation + JSON AUTO no-LTE + Owner updates + Quota bars + Locks + Counters (0..3) PASS")
}

func TestU2_SixInterleavedPingRunsAndScoringNoFalseOK(t *testing.T) {
	// 1. Live sing-box local SOCKS5 proxy forwarding cleanly to real endpoints under live host environment (with external VPN active)
	lnFree, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	socksPort := lnFree.Addr().(*net.TCPAddr).Port
	_ = lnFree.Close()

	tCfg := tunnel.DefaultConfig()
	tCfg.Mode = tunnel.ModeSOCKS5
	tCfg.SOCKS5Port = socksPort
	inst, cancel, err := core.NewSingBoxInstance(context.Background(), core.RuntimeConfig{
		Profile: core.Profile{
			ID: "direct-u2", Name: "Direct", Protocol: "direct", Address: "127.0.0.1", Port: 80,
			Outbound: map[string]any{"type": "direct"},
		},
		Mode:     string(tunnel.ModeSOCKS5),
		DNSMode:  "default",
		Inbounds: tunnel.BuildSingBoxInbounds(tCfg, false),
		RuleSet:  routing.RuleSet{Default: routing.ActionProxy},
	})
	if err != nil {
		t.Fatalf("NewSingBoxInstance: %v", err)
	}
	if err := inst.Start(); err != nil {
		cancel()
		t.Fatalf("sing-box Start: %v", err)
	}
	defer func() {
		_ = inst.Close()
		cancel()
	}()

	// 3. TCP-only blackhole: accepts TCP connection, immediately drops without SOCKS5/HTTP response (MUST NEVER report OK!)
	blackholeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blackholeLn.Close()
	go func() {
		for {
			c, err := blackholeLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	bhPort := blackholeLn.Addr().(*net.TCPAddr).Port

	// 4. Guaranteed closed dead port
	deadLn, _ := net.Listen("tcp", "127.0.0.1:0")
	deadPort := deadLn.Addr().(*net.TCPAddr).Port
	_ = deadLn.Close()

	pWorking := core.Profile{
		ID: "u2-working", Name: "Working Proxy", Protocol: "socks", Address: "127.0.0.1", Port: socksPort,
		Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": socksPort, "version": "5"},
	}
	pBlackhole := core.Profile{
		ID: "u2-blackhole", Name: "TCP-Only Blackhole", Protocol: "socks", Address: "127.0.0.1", Port: bhPort,
		Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": bhPort, "version": "5"},
	}
	pDead := core.Profile{
		ID: "u2-dead", Name: "Dead Port", Protocol: "socks", Address: "127.0.0.1", Port: deadPort,
		Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": deadPort, "version": "5"},
	}

	const runs = 6
	var workingMs []int
	workingFails := 0
	blackholeFalseOK := 0
	deadFalseOK := 0

	for i := 0; i < runs; i++ {
		// Alternate ordering across 6 interleaved runs (real VALTIS Smart mode under live host environment!)
		batch := []core.Profile{pWorking, pBlackhole, pDead}
		if i%2 == 1 {
			batch = []core.Profile{pDead, pBlackhole, pWorking}
		}
		resMap := map[string]probe.QuickResult{}
		ctx, cCancel := context.WithTimeout(context.Background(), 15*time.Second)
		core.RunRealProxyURLTestBatchWithOpts(ctx, batch, core.URLTestOptions{
			QuickMode:       probe.QuickModeSmartUniversal,
			Timeout:         4 * time.Second,
			Force:           true,
			DisableHostPace: true,
		}, func(qr probe.QuickResult) {
			resMap[qr.LocationID] = qr
		})
		cCancel()

		rw := resMap[pWorking.ID]
		if (rw.Status == probe.QuickStatusOK || rw.Status == probe.QuickStatusDegraded) && rw.LatencyMs > 0 {
			workingMs = append(workingMs, rw.LatencyMs)
		} else {
			workingFails++
			t.Logf("run %d working proxy failed: status=%s result=%+v", i+1, rw.Status, rw)
		}
		if rb := resMap[pBlackhole.ID]; rb.Status == probe.QuickStatusOK || rb.Status == probe.QuickStatusDegraded {
			blackholeFalseOK++
		}
		if rd := resMap[pDead.ID]; rd.Status == probe.QuickStatusOK || rd.Status == probe.QuickStatusDegraded {
			deadFalseOK++
		}
	}

	if workingFails > 0 || len(workingMs) != runs {
		t.Fatalf("working proxy failed %d/%d runs (rtts=%v)", workingFails, runs, workingMs)
	}
	if blackholeFalseOK > 0 {
		t.Fatalf("TCP-only blackhole produced %d/%d FALSE-OK results!", blackholeFalseOK, runs)
	}
	if deadFalseOK > 0 {
		t.Fatalf("dead port produced %d/%d FALSE-OK results!", deadFalseOK, runs)
	}
	sort.Ints(workingMs)
	median := workingMs[len(workingMs)/2]
	worst := workingMs[len(workingMs)-1]

	// 5. Verify 500ms working node stays HealthYellow (NOT HealthRed / NOT AutoDisabled!)
	h500, reason500 := probe.Score(true, 500, 100.0, 0)
	if h500 != probe.HealthYellow {
		t.Fatalf("expected 500ms working node to score YELLOW, got %s (%s)", h500, reason500)
	}

	t.Logf("U2 6-run interleaved ping PASS: working=6/6 (median=%dms, worst=%dms, fails=%d), blackhole_false_ok=%d/6, dead_false_ok=%d/6, 500ms_score=%s",
		median, worst, workingFails, blackholeFalseOK, deadFalseOK, h500)
}
