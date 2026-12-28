package core

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newMockSubServer(t *testing.T, handler func(hwidVal, uaVal string) (title, body string)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		title, body := handler(r.Header.Get("x-hwid"), r.Header.Get("User-Agent"))
		if title != "" {
			w.Header().Set("profile-title", title)
		}
		w.Header().Set("subscription-userinfo", "upload=1024; download=2048; total=1073741824; expire=1893456000")
		_, _ = w.Write([]byte(body))
	}))
}

func TestParseSubscriptionAllSchemesAndEdgeCases(t *testing.T) {
	pub := genPubB64(t, 42)
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

	bundle := "# VALTIS test sub\n" +
		"valtis-aegis://11111111-2222-3333-4444-555555555555@de.example.com:443?pbk=" + pub + "&psk=" + psk + "&seed=42&gear=xhttp-reality#\U0001F1E9\U0001F1EA Frankfurt\n" +
		"valtis-aegis://11111111-2222-3333-4444-555555555555@pl.example.com:443?pbk=" + pub + "&gear=vision-reality&battery=1#Польша\n" +
		"anytls://secretpass@nl.example.com:443?sni=www.microsoft.com#NL-1\n" +
		"vless://11111111-2222-3333-4444-555555555555@us.example.com:443?security=reality&pbk=" + pub + "&fp=random&flow=xtls-rprx-vision-udp443#USA\n" +
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pass123@fi.example.com:8388")) + "#[FI] Fast\n" +
		"hy2://mypw@fr.example.com:443?sni=fr.example.com&insecure=1#Paris\n"

	// 1. Direct plain multi-line parse
	profs, err := ParseSubscription(bundle)
	if err != nil {
		t.Fatalf("ParseSubscription plain failed: %v", err)
	}
	if len(profs) != 6 {
		t.Fatalf("expected 6 profiles, got %d", len(profs))
	}
	wantCountries := []string{"DE", "PL", "NL", "US", "FI", "FR"}
	for i, want := range wantCountries {
		if profs[i].Country != want {
			t.Errorf("profile[%d] (%s) country = %s, want %s", i, profs[i].Name, profs[i].Country, want)
		}
	}

	// 2. Base64URL encoded subscription parse
	b64 := base64.RawURLEncoding.EncodeToString([]byte(bundle))
	profsB64, err := ParseSubscription(b64)
	if err != nil || len(profsB64) != 6 {
		t.Fatalf("ParseSubscription base64url failed: len=%d err=%v", len(profsB64), err)
	}

	// 3. Base64URL JSON outbound parse
	jsonSub := `[{"type":"valtis-aegis","tag":"UK-JSON","server":"198.51.100.4","server_port":443,"mode":"auto"}]`
	profsJSON, err := ParseSubscription(base64.RawURLEncoding.EncodeToString([]byte(jsonSub)))
	if err != nil || len(profsJSON) != 1 || profsJSON[0].Country != "GB" {
		t.Fatalf("JSON outbound parse failed: %+v %v", profsJSON, err)
	}

	// 4. Edge cases: broken base64, missing fields, unknown scheme -> error, zero panic
	badInputs := []string{
		"",
		"   ",
		"!!!not-valid-base64!!!",
		"ftp://example.com:21",
		"valtis-aegis://",
		"valtis-aegis://@:443",
		"anytls://@127.0.0.1:443",
		"vless://@127.0.0.1:443",
		"vless://uuid@127.0.0.1:443?security=reality", // missing pbk
		"ss://badbase64!!!",
		"hy2://@127.0.0.1:443",
		"{invalid json",
		"[]",
	}
	for _, bad := range badInputs {
		if _, err := ParseSubscription(bad); err == nil {
			t.Errorf("expected error for malformed input %q", bad)
		}
	}
}

func TestFetchSubscriptionHWIDAndUnwrapAndPersistence(t *testing.T) {
	pub := genPubB64(t, 42)
	// Test UnwrapInput on Happ / V2RayTun / Hiddify / messenger text
	u1, err := UnwrapInput("happ://add/https://sub.example.com/sub/abc123")
	if err != nil || u1 != "https://sub.example.com/sub/abc123" {
		t.Fatalf("UnwrapInput happ failed: %q %v", u1, err)
	}
	if _, err := UnwrapInput("happ://crypt/secret"); err == nil {
		t.Fatal("expected error for happ://crypt")
	}
	if !IsSubscriptionURL("https://sub.example.com/sub/abc123") {
		t.Fatal("expected IsSubscriptionURL true")
	}
	if IsSubscriptionURL("http://1.2.3.4:8080") {
		t.Fatal("bare numeric IP proxy should not be subscription URL")
	}

	// Test additional protocols: VMess, Trojan, TUIC, SOCKS5
	vmessJSON := "{\"v\":\"2\",\"ps\":\"\U0001F1EF\U0001F1F5 Tokyo\",\"add\":\"jp.example.com\",\"port\":\"443\",\"id\":\"11111111-2222-3333-4444-555555555555\",\"net\":\"ws\",\"tls\":\"tls\",\"sni\":\"jp.example.com\",\"path\":\"/ws\"}"
	extra := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON)) + "\n" +
		"trojan://pass123@de.example.com:443?sni=de.example.com&type=ws&path=/tr#Germany-Trojan\n" +
		"tuic://11111111-2222-3333-4444-555555555555:pw@nl.example.com:443?sni=nl.example.com#NL-TUIC\n" +
		"socks5://user:pw@127.0.0.1:1080#Local-SOCKS\n"
	profs, err := ParseSubscription(extra)
	if err != nil || len(profs) != 4 {
		t.Fatalf("extra protocols parse failed: len=%d err=%v", len(profs), err)
	}

	// Mock Remnawave/Happ HTTP subscription server verifying x-hwid + Valtis/1.1 UA
	var gotHWID, gotUA string
	srv := newMockSubServer(t, func(hwidVal, uaVal string) (string, string) {
		gotHWID = hwidVal
		gotUA = uaVal
		body := "vless://11111111-2222-3333-4444-555555555555@de.example.com:443?security=reality&pbk=" + pub + "#\U0001F1E9\U0001F1EA Germany\n" +
			"vless://11111111-2222-3333-4444-555555555555@nl.example.com:443?security=reality&pbk=" + pub + "#\U0001F1F3\U0001F1F1 Netherlands\n"
		return "base64:" + base64.StdEncoding.EncodeToString([]byte("ValtisDemoSub")), base64.StdEncoding.EncodeToString([]byte(body))
	})
	defer srv.Close()

	svc := NewCoreService(nil)
	storePath := t.TempDir() + "/valtis_next_data.json"
	_ = svc.AttachStorage(storePath)

	// Mandatory HWID policy: VALTIS always sends hashed x-hwid + UA on remote subscription fetches.
	imported, err := svc.ImportProfiles("happ://add/" + srv.URL + "/sub/token123")
	if err != nil {
		t.Fatalf("ImportProfiles(https sub) failed: %v", err)
	}
	if len(imported) != 2 {
		t.Fatalf("expected 2 locations from subscription, got %d", len(imported))
	}
	if gotHWID == "" || gotUA == "" {
		t.Fatalf("mandatory HWID policy must send x-hwid and UA, got hwid=%q ua=%q", gotHWID, gotUA)
	}

	// Attempting to disable SendHWID must be rejected/coerced back to true.
	st := svc.GetSettings()
	st.SendHWID = false
	updatedSt := svc.UpdateSettings(st)
	if !updatedSt.SendHWID {
		t.Fatal("SendHWID cannot be disabled in VALTIS")
	}
	gotHWID = ""
	if _, err := svc.ImportProfiles(srv.URL + "/sub/token123"); err != nil {
		t.Fatalf("mandatory HWID ImportProfiles failed: %v", err)
	}
	if gotHWID == "" || gotUA == "" {
		t.Fatalf("expected mandatory HWID and UA headers, got hwid=%q ua=%q", gotHWID, gotUA)
	}
	if len(svc.GetSubscriptions()) != 1 || svc.GetSubscriptions()[0].Name != "ValtisDemoSub" {
		t.Fatalf("expected ValtisDemoSub subscription stored, got %+v", svc.GetSubscriptions())
	}

	// Verify reload from disk persistence preserves profiles & subscriptions
	svc2 := NewCoreService(nil)
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload storage failed: %v", err)
	}
	if len(svc2.GetProfiles()) != 2 || len(svc2.GetSubscriptions()) != 1 {
		t.Fatalf("disk persistence failed: profiles=%d subs=%d", len(svc2.GetProfiles()), len(svc2.GetSubscriptions()))
	}
}
