package core

import (
	"path/filepath"
	"testing"
	"time"

	"valtis-next/backend/adapt"
	"valtis-next/backend/probe"
)

func TestProbeServiceBatchIDScopedCacheAndDegradedLatency(t *testing.T) {
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(filepath.Join(t.TempDir(), "state.json")); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	svc.mu.Lock()
	svc.profiles = []Profile{
		{ID: "p-sub1", SubID: "sub-1", Name: "Sub1 Node", Protocol: "vless", Address: "198.51.100.1", Port: 443},
		{ID: "p-sub2", SubID: "sub-2", Name: "Sub2 Node", Protocol: "vless", Address: "198.51.100.2", Port: 443},
	}
	svc.mu.Unlock()

	// Seed cache for sub-2
	svc.ensureProbeEngine()
	svc.urlTestCache.Set("p-sub2", probe.QuickResult{
		LocationID: "p-sub2",
		Status:     probe.QuickStatusOK,
		LatencyMs:  55,
		Timestamp:  time.Now(),
	})

	// 12m1: Starting a scoped quick ping on sub-1 with force=true MUST return BatchID & RunToken
	// AND MUST NOT wipe sub-2's cached URLTest result!
	prog := svc.StartQuickPingForSubscription("sub-1", "", true, "tok-1")
	svc.CancelQuickPing()
	if prog.BatchID == 0 || prog.RunToken == "" {
		t.Fatalf("12m1: StartQuickPingForSub returned empty BatchID/RunToken: %+v", prog)
	}
	if _, ok := svc.urlTestCache.Get("p-sub2"); !ok {
		t.Fatalf("12m1: force=true scoped ping on sub-1 wiped unrelated sub-2 urlTestCache!")
	}

	// 12m11: applyQuickLatency MUST record positive LatencyMs on QuickStatusDegraded (e.g. 520ms working node)
	svc.applyQuickLatency(probe.QuickResult{
		LocationID: "p-sub1",
		Status:     probe.QuickStatusDegraded,
		LatencyMs:  520,
	})
	for _, p := range svc.GetProfiles() {
		if p.ID == "p-sub1" && p.LatencyMs != 520 {
			t.Fatalf("12m11: applyQuickLatency dropped LatencyMs on QuickStatusDegraded: got %d", p.LatencyMs)
		}
	}
}

func TestAdaptTCPDiagnosisAndURIValidation(t *testing.T) {
	// 09m7: TCP-based protocol (VLESS) MUST NOT be diagnosed as udp_blocked
	v := adapt.CompareDevices(
		adapt.DeviceProbeSummary{DeviceName: "PC", Protocol: "vless", TCPOK: true, TLSOK: true, ProtoOK: false},
		adapt.DeviceProbeSummary{DeviceName: "Phone", Protocol: "vless", TCPOK: true, TLSOK: true, ProtoOK: true},
	)
	if v.CauseCode == "udp_blocked" {
		t.Fatalf("09m7: TCP protocol vless misdiagnosed as udp_blocked: %+v", v)
	}

	// 09m6: wg://, wireguard://, socks5://, and multiline lists must be accepted by ValidateURI
	for _, sample := range []string{
		"wg://privatekey@198.51.100.1:51820#WG",
		"wireguard://privatekey@198.51.100.1:51820#WG",
		"socks5://user:pass@198.51.100.1:1080#S5",
		"vless://11111111-1111-1111-1111-111111111111@198.51.100.1:443#N1\nvless://11111111-1111-1111-1111-111111111111@198.51.100.2:443#N2",
	} {
		res := adapt.ValidateURI(sample)
		if !res.Valid {
			t.Fatalf("09m6: ValidateURI rejected valid input %q: %+v", sample, res)
		}
	}
}
