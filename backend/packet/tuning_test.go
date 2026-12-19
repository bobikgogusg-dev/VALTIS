package packet

import (
	"strings"
	"testing"
)

func TestPacketTuningDefaultsAndNormalize(t *testing.T) {
	c := DefaultTuningConfig()
	if c.MTU != 1420 || c.PaddingBudget != 0.12 || c.KeepAliveMinSec != 22 || c.KeepAliveMaxSec != 58 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if len(c.DangerWarnings()) != 0 {
		t.Fatalf("defaults must not emit danger warnings: %v", c.DangerWarnings())
	}

	bad := TuningConfig{
		MTU:             100,
		TCPMSSClamping:  "invalid",
		TCPMSSValue:     100,
		Fragmentation:   "bad",
		PaddingBudget:   -1,
		JitterBudgetMs:  -5,
		KeepAliveMinSec: 2,
		KeepAliveMaxSec: 1,
		UTLSFingerprint: "opera",
	}
	bad.Normalize()
	if bad.MTU != MinMTU || bad.TCPMSSClamping != "auto" || bad.Fragmentation != "stealth" || bad.UTLSFingerprint != "chrome" || bad.KeepAliveMaxSec <= bad.KeepAliveMinSec {
		t.Fatalf("Normalize failed: %+v", bad)
	}
}

func TestPacketTuningProviderLocksAndSNIMerge(t *testing.T) {
	prov := DefaultTuningConfig()
	prov.MTU = 1420
	prov.PaddingBudget = 0.12
	prov.SNIPool = []string{"cdn.acme.com", "static.acme.com"}

	cons := DefaultConstraints()
	cons.AllowUserSNIExtend = true
	cons.MinMTU = 1280
	cons.MaxMTU = 1480
	cons.MaxPadding = 0.15
	cons.MaxJitterMs = 50
	cons.Locked = map[string]bool{
		"mtu":            true,
		"padding_budget": true,
	}

	user := DefaultTuningConfig()
	user.MTU = 900
	user.PaddingBudget = 0.25
	user.JitterBudgetMs = 80
	user.SNIPool = []string{"custom.example.com"}

	resolved := Resolve(&prov, user, cons)
	if resolved.MTU != 1420 {
		t.Fatalf("locked MTU bypassed: got %d", resolved.MTU)
	}
	if resolved.PaddingBudget != 0.12 {
		t.Fatalf("locked PaddingBudget bypassed: got %.2f", resolved.PaddingBudget)
	}
	if resolved.JitterBudgetMs != 50 {
		t.Fatalf("MaxJitterMs bound ignored: got %d", resolved.JitterBudgetMs)
	}
	if len(resolved.ProviderSNIPool) != 2 || len(resolved.UserSNIPool) != 1 || len(resolved.SNIPool) != 3 {
		t.Fatalf("SNI merge mismatch: prov=%v user=%v all=%v", resolved.ProviderSNIPool, resolved.UserSNIPool, resolved.SNIPool)
	}
	if !strings.Contains(resolved.SNISummary(), "2 доноров задано провайдером, +1 добавлено вами") {
		t.Fatalf("unexpected SNISummary: %s", resolved.SNISummary())
	}

	// Disallow user SNI extension
	cons.AllowUserSNIExtend = false
	lockedSNI := Resolve(&prov, user, cons)
	if len(lockedSNI.SNIPool) != 2 || len(lockedSNI.UserSNIPool) != 0 {
		t.Fatalf("AllowUserSNIExtend=false bypassed: %v", lockedSNI.SNIPool)
	}
}

func TestPacketTuningDangerWarningsAndApplyToOutbound(t *testing.T) {
	risky := DefaultTuningConfig()
	risky.MTU = 800
	risky.PaddingBudget = 0.25
	warns := risky.DangerWarnings()
	if len(warns) != 2 {
		t.Fatalf("expected 2 danger warnings for MTU<1000 and padding>20%%, got %v", warns)
	}

	// Round-trip into GHOST, ANCHOR, APEX, and VLESS outbounds (strict sing-box JSON schema safe)
	ghostOut := risky.ApplyToOutbound(map[string]any{"type": "valtis-ghost", "server": "1.2.3.4"})
	if ghostOut["mtu"] != 800 || ghostOut["budget_padding"] != 0.15 {
		t.Fatalf("unexpected GHOST outbound tuning: %+v", ghostOut)
	}
	if risky.EffectiveTCPMSS() != 760 {
		t.Fatalf("expected auto EffectiveTCPMSS=760, got %d", risky.EffectiveTCPMSS())
	}

	_ = risky.ApplyToOutbound(map[string]any{"type": "valtis-anchor"})
	_ = risky.ApplyToOutbound(map[string]any{"type": "valtis-apex"})

	vlessOut := risky.ApplyToOutbound(map[string]any{
		"type": "vless",
		"tls":  map[string]any{"enabled": true, "server_name": "example.com"},
	})
	tlsMap := vlessOut["tls"].(map[string]any)
	utlsMap := tlsMap["utls"].(map[string]any)
	if utlsMap["fingerprint"] != "chrome" {
		t.Fatalf("uTLS not applied to VLESS outbound: %+v", vlessOut)
	}
	if risky.ApplyToOutbound(nil) != nil {
		t.Fatal("expected nil outbound for nil input")
	}

	// Cover all lock branches, upper clamp bounds, fixed MSS, and vanilla SNISummary
	hi := TuningConfig{
		MTU:             9999,
		TCPMSSClamping:  "fixed",
		TCPMSSValue:     9999,
		PaddingBudget:   0.99,
		JitterBudgetMs:  999,
		KeepAliveMinSec: 500,
		KeepAliveMaxSec: 999,
		SNIPool:         []string{"a.com", "a.com", ""},
		ALPN:            []string{"h3", "h3"},
	}
	hi.Normalize()
	if hi.MTU != MaxMTU || hi.TCPMSSValue != 1460 || hi.PaddingBudget != 0.30 || hi.JitterBudgetMs != 100 {
		t.Fatalf("upper bounds clamp failed: %+v", hi)
	}
	if !strings.Contains(hi.SNISummary(), "пользовательский") {
		t.Fatalf("unexpected vanilla SNISummary: %s", hi.SNISummary())
	}
	if hi.EffectiveTCPMSS() != 1460 {
		t.Fatalf("expected fixed EffectiveTCPMSS=1460, got %d", hi.EffectiveTCPMSS())
	}
	offMSS := hi
	offMSS.TCPMSSClamping = "off"
	if offMSS.EffectiveTCPMSS() != 0 {
		t.Fatalf("expected off EffectiveTCPMSS=0, got %d", offMSS.EffectiveTCPMSS())
	}

	allLocked := DefaultConstraints()
	allLocked.Locked = map[string]bool{
		"tcp_mss_clamping": true,
		"fragmentation":    true,
		"jitter_budget_ms": true,
		"keep_alive":       true,
		"utls_fingerprint": true,
		"alpn":             true,
	}
	prov := DefaultTuningConfig()
	resLocked := Resolve(&prov, hi, allLocked)
	if resLocked.TCPMSSClamping != "auto" || resLocked.Fragmentation != "stealth" || resLocked.UTLSFingerprint != "chrome" {
		t.Fatalf("all-locked resolve bypassed: %+v", resLocked)
	}
}
