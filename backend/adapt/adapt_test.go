package adapt

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestComparativeProbeAllDivergenceModes(t *testing.T) {
	fp := CollectFingerprint("")
	if fp.SingBoxVersion != SingBoxVersion || fp.OperatorMCCMNC != "desktop-isp" {
		t.Fatalf("unexpected fingerprint: %+v", fp)
	}

	// 1. UDP blocked on local device while peer works (UDP/QUIC protocol like Hysteria2)
	vUDP := CompareDevices(
		DeviceProbeSummary{DeviceName: "WinPC", Protocol: "hysteria2", TCPOK: true, TLSOK: true, ProtoOK: false},
		DeviceProbeSummary{DeviceName: "Phone", Protocol: "hysteria2", TCPOK: true, TLSOK: true, ProtoOK: true, LatencyMs: 45},
	)
	if !vUDP.Diverged || vUDP.CauseCode != "udp_blocked" || !strings.Contains(vUDP.Summary, "блокирует UDP") {
		t.Fatalf("expected udp_blocked verdict, got %+v", vUDP)
	}

	// 2. SNI DPI reset
	vSNI := CompareDevices(
		DeviceProbeSummary{DeviceName: "WinPC", Protocol: "vless", TCPOK: true, TLSOK: false, ProtoOK: false},
		DeviceProbeSummary{DeviceName: "Phone", Protocol: "vless", TCPOK: true, TLSOK: true, ProtoOK: true},
	)
	if !vSNI.Diverged || vSNI.CauseCode != "sni_dpi_reset" {
		t.Fatalf("expected sni_dpi_reset, got %+v", vSNI)
	}

	// 3. Whitelist block (TCP fail locally, peer OK)
	vWL := CompareDevices(
		DeviceProbeSummary{DeviceName: "WinPC", Protocol: "vless", TCPOK: false, TLSOK: false, ProtoOK: false},
		DeviceProbeSummary{DeviceName: "Phone", Protocol: "vless", TCPOK: true, TLSOK: true, ProtoOK: true},
	)
	if !vWL.Diverged || vWL.CauseCode != "whitelist_block" {
		t.Fatalf("expected whitelist_block, got %+v", vWL)
	}

	// 4. Both OK, both down, and peer failed
	if v := CompareDevices(DeviceProbeSummary{ProtoOK: true}, DeviceProbeSummary{ProtoOK: true}); v.Diverged || v.CauseCode != "ok" {
		t.Fatalf("expected ok, got %+v", v)
	}
	if v := CompareDevices(DeviceProbeSummary{ProtoOK: false}, DeviceProbeSummary{ProtoOK: false}); v.CauseCode != "both_down" {
		t.Fatalf("expected both_down, got %+v", v)
	}
	if v := CompareDevices(DeviceProbeSummary{ProtoOK: true}, DeviceProbeSummary{DeviceName: "Phone", ProtoOK: false}); v.CauseCode != "clock_or_dns" {
		t.Fatalf("expected clock_or_dns, got %+v", v)
	}
}

func TestWhitelistDetectorWorkingCacheAndTolerantURIValidator(t *testing.T) {
	wd := NewWhitelistDetector()
	// Yandex.Cloud IP -> in whitelist
	inWL := wd.Evaluate("77.88.55.66", false)
	if !inWL.InWhitelist || inWL.SuggestCascade {
		t.Fatalf("expected Yandex.Cloud IP in whitelist, got %+v", inWL)
	}
	// External EU IP failing TCP -> suggest RU->EU cascade
	extFail := wd.Evaluate("198.51.100.10", false)
	if extFail.InWhitelist || !extFail.SuggestCascade || !strings.Contains(extFail.Recommendation, "RU->EU") {
		t.Fatalf("expected RU->EU cascade recommendation, got %+v", extFail)
	}
	if extOK := wd.Evaluate("198.51.100.10", true); extOK.SuggestCascade {
		t.Fatalf("reachable external IP should not force cascade")
	}
	if badIP := wd.Evaluate("not-an-ip", false); !badIP.SuggestCascade {
		t.Fatalf("expected cascade suggestion for failed non-IP")
	}

	// Working cache labels
	wc := NewWorkingCache()
	now := time.Unix(1_700_000_000, 0)
	wc.nowFn = func() time.Time { return now }
	if wc.LastWorkedLabel("wifi", "loc1") != "" {
		t.Fatalf("unseen location should return empty label")
	}
	wc.MarkWorked("wifi", "loc1")
	if wc.LastWorkedLabel("wifi", "loc1") != "работала только что" {
		t.Fatalf("unexpected just-now label")
	}
	now = now.Add(25 * time.Minute)
	if !strings.Contains(wc.LastWorkedLabel("wifi", "loc1"), "25 мин") {
		t.Fatalf("unexpected minutes label: %s", wc.LastWorkedLabel("wifi", "loc1"))
	}
	now = now.Add(3 * time.Hour)
	if !strings.Contains(wc.LastWorkedLabel("wifi", "loc1"), "3 ч") {
		t.Fatalf("unexpected hours label: %s", wc.LastWorkedLabel("wifi", "loc1"))
	}
	now = now.Add(48 * time.Hour)
	if !strings.Contains(wc.LastWorkedLabel("wifi", "loc1"), "2 дн") {
		t.Fatalf("unexpected days label: %s", wc.LastWorkedLabel("wifi", "loc1"))
	}

	// Tolerant URI validator: ignores unknown params without crashing + friendly errors
	okRes := ValidateURI("vless://uuid@198.51.100.10:443?security=reality&sni=vk.com&unknown_vendor_flag=123#EU")
	if !okRes.Valid || len(okRes.IgnoredParams) != 1 || okRes.IgnoredParams[0] != "unknown_vendor_flag" {
		t.Fatalf("expected tolerant validation ignoring unknown param, got %+v", okRes)
	}
	if !ValidateURI("valtis-aegis://eyJzZXJ2ZXIiOiIxOTguNTEuMTAwLjEwIiwic2VydmVyX3BvcnQiOjQ0M30").Valid {
		t.Fatalf("expected valtis-aegis:// valid")
	}
	if !ValidateURI("anytls://secret@198.51.100.10:8443?sni=www.microsoft.com#AnyTLS").Valid {
		t.Fatalf("expected anytls:// valid")
	}
	b64 := base64.StdEncoding.EncodeToString([]byte("vless://u@1.2.3.4:443#A"))
	if !ValidateURI(b64).Valid || !ValidateURI(`{"outbounds":[]}`).Valid {
		t.Fatalf("expected base64 and json valid")
	}
	if r := ValidateURI(""); r.Valid {
		t.Fatalf("empty URI must fail")
	}
	if r := ValidateURI("badscheme://host:443"); r.Valid || strings.Contains(strings.ToLower(r.ErrorMsg), "unknown deeplink") {
		t.Fatalf("expected clear unsupported scheme error, got %+v", r)
	}
	if r := ValidateURI("not-a-uri-or-b64"); r.Valid {
		t.Fatalf("garbage input must fail")
	}
	if r := ValidateURI("{bad json"); r.Valid {
		t.Fatalf("broken json must fail")
	}
}
