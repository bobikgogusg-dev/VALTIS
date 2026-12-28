package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"valtis-next/backend/protocols/aegis"
)

func testSubServerConfig() ServerConfig {
	cfg := aegis.DefaultConfig()
	cfg.Name = "EU Warsaw Aegis"
	cfg.Server = "198.51.100.50"
	cfg.UUID = "11111111-2222-3333-4444-555555555555"
	cfg.PublicKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	cfg.ShortID = "a1b2c3d4"
	cfg.CDNDomain = "cdn.example.com"
	cfg.BridgeAddress = "198.51.100.99"

	return ServerConfig{
		ProfileTitle:        "VALTIS-Aegis EU",
		SupportURL:          "https://t.me/valtis_support_example",
		WebPageURL:          "https://valtis.example/account",
		Announce:            "VALTIS-Aegis 5-gear anti-TSPU subscription",
		UpdateIntervalHours: 12,
		DecoyTitle:          "CDN Asset Edge",
		Users: []UserSubscription{
			{
				Token:         "demo-token-42",
				Config:        cfg,
				UploadBytes:   1 << 30,
				DownloadBytes: 2 << 30,
				TotalBytes:    100 << 30,
				ExpireUnix:    1893456000,
			},
		},
	}
}

func TestSmartUserAgentSubscriptionRouting(t *testing.T) {
	handler := NewHandler(testSubServerConfig())

	cases := []struct {
		name           string
		ua             string
		wantKind       string
		mustContain    []string
		mustNotContain []string
	}{
		{
			name:        "VALTIS native adaptive client",
			ua:          "VALTIS/1.1 (Windows; x64)",
			wantKind:    "valtis",
			mustContain: []string{"valtis-aegis://", "type=xhttp", "xtls-rprx-vision", "anytls://", "RU-Bridge"},
		},
		{
			name:           "Happ Xray client (4 VLESS gears, zero unsupported anytls/valtis-aegis)",
			ua:             "Happ/2.5.1 (Windows)",
			wantKind:       "xray",
			mustContain:    []string{"vless://", "type=xhttp", "xtls-rprx-vision", "cdn.example.com", "198.51.100.99"},
			mustNotContain: []string{"anytls://", "valtis-aegis://"},
		},
		{
			name:           "V2RayTun Xray client",
			ua:             "V2RayTun/3.1",
			wantKind:       "xray",
			mustContain:    []string{"vless://", "type=xhttp", "xtls-rprx-vision"},
			mustNotContain: []string{"anytls://", "valtis-aegis://"},
		},
		{
			name:           "Shadowrocket iOS/macOS client",
			ua:             "Shadowrocket/2184 CFNetwork/1498",
			wantKind:       "xray",
			mustContain:    []string{"vless://", "type=xhttp"},
			mustNotContain: []string{"anytls://", "valtis-aegis://"},
		},
		{
			name:           "v2rayN dual-core client (all 5 standard gears)",
			ua:             "v2rayN/7.10",
			wantKind:       "dual",
			mustContain:    []string{"type=xhttp", "xtls-rprx-vision", "anytls://", "cdn.example.com", "198.51.100.99"},
			mustNotContain: []string{"valtis-aegis://"},
		},
		{
			name:           "Hiddify sing-box client (Vision + AnyTLS + CDN + RU-Bridge)",
			ua:             "HiddifyNext/2.5.7",
			wantKind:       "singbox",
			mustContain:    []string{"xtls-rprx-vision", "anytls://", "cdn.example.com", "198.51.100.99"},
			mustNotContain: []string{"valtis-aegis://"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/sub/demo-token-42", nil)
			req.Header.Set("User-Agent", tc.ua)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rr.Code, rr.Body.String())
			}
			if rr.Header().Get("X-Valtis-Client-Kind") != "" {
				t.Fatalf("must NOT emit fingerprintable X-Valtis-Client-Kind header")
			}
			if !strings.HasPrefix(rr.Header().Get("profile-title"), "base64:") {
				t.Fatalf("missing base64 profile-title header")
			}
			if !strings.Contains(rr.Header().Get("subscription-userinfo"), "total=") {
				t.Fatalf("missing subscription-userinfo header")
			}

			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rr.Body.String()))
			if err != nil {
				t.Fatalf("invalid base64 subscription payload: %v", err)
			}
			body := string(decoded)
			for _, sub := range tc.mustContain {
				if !strings.Contains(body, sub) {
					t.Fatalf("expected %q in subscription body for %s, got:\n%s", sub, tc.ua, body)
				}
			}
			for _, forbid := range tc.mustNotContain {
				if strings.Contains(body, forbid) {
					t.Fatalf("forbidden %q leaked into subscription body for %s", forbid, tc.ua)
				}
			}
		})
	}

	// Browser, curl, and scanner requests MUST receive decoy HTML (zero leaked keys & zero ?client= bypass!)
	for _, ua := range []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/142.0.0.0",
		"curl/8.7.1",
		"python-requests/2.32",
		"",
	} {
		reqDecoy := httptest.NewRequest(http.MethodGet, "/sub/demo-token-42?client=valtis&format=raw", nil)
		if ua != "" {
			reqDecoy.Header.Set("User-Agent", ua)
		}
		rrB := httptest.NewRecorder()
		handler.ServeHTTP(rrB, reqDecoy)
		if rrB.Code != http.StatusOK || strings.Contains(rrB.Body.String(), "vless://") || !strings.Contains(rrB.Body.String(), "CDN Asset Edge") {
			t.Fatalf("decoy failed for UA=%q: code=%d body=%q", ua, rrB.Code, rrB.Body.String())
		}
	}

	// Invalid token MUST return identical decoy HTML (200 OK) so active probes cannot enumerate valid tokens
	reqBad := httptest.NewRequest(http.MethodGet, "/sub/wrong-token", nil)
	reqBad.Header.Set("User-Agent", "Happ/2.5")
	rrBad := httptest.NewRecorder()
	handler.ServeHTTP(rrBad, reqBad)
	if rrBad.Code != http.StatusOK || strings.Contains(rrBad.Body.String(), "vless://") || !strings.Contains(rrBad.Body.String(), "CDN Asset Edge") {
		t.Fatalf("expected uniform decoy HTML (200) for unknown token, got code=%d body=%q", rrBad.Code, rrBad.Body.String())
	}
}
