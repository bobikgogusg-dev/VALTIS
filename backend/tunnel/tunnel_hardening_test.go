package tunnel

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type hardeningMemProxyStore struct {
	snap ProxySnapshot
}

func (m *hardeningMemProxyStore) Read() (ProxySnapshot, error)  { return m.snap, nil }
func (m *hardeningMemProxyStore) Write(s ProxySnapshot) error    { m.snap = s; return nil }

func TestTunnelHardeningAllowLANNo407DPAPIAndStaleProxy(t *testing.T) {
	// 1. Mixed + SystemProxy + AllowLAN must expose an unauthenticated loopback inbound for OS System Proxy (zero HTTP 407)
	cfg := DefaultConfig()
	cfg.Mode = ModeMixed
	cfg.AllowLAN = true
	cfg.Username = "valtis"
	cfg.Password = "secret123"
	cfg.HTTPPort = 20809
	cfg.Mixed.EnableSystemProxy = true
	cfg.Mixed.EnableHTTP = true
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("NormalizeAndValidate failed: %v", err)
	}
	inbounds := BuildSingBoxInbounds(cfg, false)
	foundUnauthLoopback := false
	foundAuthLAN := false
	for _, inb := range inbounds {
		if typ, _ := inb["type"].(string); typ == "http" {
			listen, _ := inb["listen"].(string)
			users, _ := inb["users"].([]map[string]any)
			if listen == "127.0.0.1" && len(users) == 0 {
				foundUnauthLoopback = true
			}
			if listen == "0.0.0.0" && len(users) > 0 {
				foundAuthLAN = true
			}
		}
	}
	if !foundUnauthLoopback || !foundAuthLAN {
		t.Fatalf("expected BOTH unauthenticated loopback HTTP inbound for OS SystemProxy AND authenticated 0.0.0.0 LAN inbound, got %+v", inbounds)
	}

	// 2. Plaintext tunnel_config.json migrates immediately to DPAPI on NewEngine()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "tunnel_config.json")
	plainJSON := `{"mode":"mixed","socks5Port":20808,"httpPort":20809,"tproxyPort":20810,"bindAddr":"127.0.0.1","allowLan":false,"username":"valtis","password":"plain-password","mtu":1420,"mixed":{"enableTun":false,"enableSocks5":true,"enableHttp":true,"enableSystemProxy":true}}`
	if err := os.WriteFile(cfgPath, []byte(plainJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = NewEngine(dir, &hardeningMemProxyStore{})
	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !bytes.HasPrefix(after, []byte("VALTIS_DPAPI_V1:")) {
		t.Fatalf("expected tunnel_config.json to migrate immediately to DPAPI on load, got %q", string(after[:min(24, len(after))]))
	}
	if bytes.Contains(after, []byte("plain-password")) {
		t.Fatalf("plaintext proxy password still present in tunnel_config.json after startup migration")
	}

	// 3. Stale dead loopback proxy left from crash must NOT be captured as original snapshot and restored on Disconnect
	store := &hardeningMemProxyStore{
		snap: ProxySnapshot{
			Enable:        1,
			Server:        "127.0.0.1:49101", // dead port
			Override:      "localhost",
			AutoConfigURL: "https://corp.example/proxy.pac",
			AutoDetect:    true,
		},
	}
	spm := NewSystemProxyManager(store)
	if err := spm.Apply("127.0.0.1:20809"); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if err := spm.Restore(); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if store.snap.Enable != 0 || store.snap.Server != "" {
		t.Fatalf("Restore re-applied dead crashed loopback proxy: %+v", store.snap)
	}
	if store.snap.AutoConfigURL != "https://corp.example/proxy.pac" || !store.snap.AutoDetect {
		t.Fatalf("stale loopback cleanup wiped corporate PAC/AutoDetect: %+v", store.snap)
	}

	// 4. BindAddr validation rejects invalid hostnames like "localhost" / typos and resets "::" when AllowLAN=false
	badBind := DefaultConfig()
	badBind.AllowLAN = false
	badBind.BindAddr = "not-an-ip"
	if err := badBind.NormalizeAndValidate(); err == nil {
		t.Fatalf("expected invalid BindAddr to be rejected")
	}
	v6Any := DefaultConfig()
	v6Any.AllowLAN = false
	v6Any.BindAddr = "::"
	if err := v6Any.NormalizeAndValidate(); err != nil {
		t.Fatalf("unexpected error normalizing ::: %v", err)
	}
	if v6Any.BindAddr != "127.0.0.1" {
		t.Fatalf("expected BindAddr '::' with AllowLAN=false to reset to 127.0.0.1, got %q", v6Any.BindAddr)
	}

	// 5. Happ-style TUN stack / strictRoute / autoRoute & Ordinary Proxy (Mixed without TUN) must propagate into sing-box inbounds
	falseVal := false
	tunCustom := DefaultConfig()
	tunCustom.Mode = ModeTUN
	tunCustom.TUNStack = "gvisor"
	tunCustom.StrictRoute = &falseVal
	if err := tunCustom.NormalizeAndValidate(); err != nil {
		t.Fatalf("NormalizeAndValidate gvisor TUN: %v", err)
	}
	tunInbs := BuildSingBoxInbounds(tunCustom, false)
	if len(tunInbs) != 1 || tunInbs[0]["stack"] != "gvisor" || tunInbs[0]["strict_route"] != false || tunInbs[0]["auto_route"] != true {
		t.Fatalf("unexpected custom TUN inbound options: %+v", tunInbs)
	}

	ordProxy := DefaultConfig()
	ordProxy.Mode = ModeMixed
	ordProxy.Mixed = MixedOptions{EnableTUN: false, EnableSOCKS5: true, EnableHTTP: true, EnableSystemProxy: true}
	if err := ordProxy.NormalizeAndValidate(); err != nil {
		t.Fatalf("NormalizeAndValidate ordinary proxy mode: %v", err)
	}
	ordInbs := BuildSingBoxInbounds(ordProxy, false)
	if len(ordInbs) != 2 || ordProxy.UsesTUN() || !ordProxy.UsesSystemProxy() {
		t.Fatalf("ordinary proxy mode should expose SOCKS5+HTTP+SysProxy without TUN, got inbs=%+v", ordInbs)
	}
}
