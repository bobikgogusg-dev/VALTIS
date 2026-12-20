package main

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"valtis-next/backend/protocols/aegis"
)

// ClientKind classifies the requesting VPN client from its HTTP User-Agent header.
type ClientKind string

const (
	ClientValtis  ClientKind = "valtis"
	ClientXray    ClientKind = "xray"    // Happ, V2RayTun, Shadowrocket, Streisand, Foxray
	ClientDual    ClientKind = "dual"    // v2rayN, v2rayNG (supports both XHTTP and AnyTLS)
	ClientSingBox ClientKind = "singbox" // Hiddify, Nekobox, Nekoray, Clash/Mihomo, sing-box
	ClientBrowser ClientKind = "browser" // Regular web browser / crawler -> decoy HTML
)

// UserSubscription defines one subscriber token mapped to a VALTIS-Aegis node config.
type UserSubscription struct {
	Token         string       `json:"token"`
	Config        aegis.Config `json:"config"`
	UploadBytes   int64        `json:"upload_bytes,omitempty"`
	DownloadBytes int64        `json:"download_bytes,omitempty"`
	TotalBytes    int64        `json:"total_bytes,omitempty"`
	ExpireUnix    int64        `json:"expire_unix,omitempty"`
}

// ServerConfig holds the Smart User-Agent subscription server configuration.
type ServerConfig struct {
	ProfileTitle        string             `json:"profile_title"`
	SupportURL          string             `json:"support_url,omitempty"`
	WebPageURL          string             `json:"web_page_url,omitempty"`
	Announce            string             `json:"announce,omitempty"`
	UpdateIntervalHours int                `json:"update_interval_hours,omitempty"`
	DecoyTitle          string             `json:"decoy_title,omitempty"`
	Users               []UserSubscription `json:"users"`
}

// DetectClientKind identifies the requesting proxy client so ONE subscription URL delivers
// the exact optimal links for VALTIS, Happ, v2rayN, Hiddify, V2RayTun, and Shadowrocket.
func DetectClientKind(userAgent string) ClientKind {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	switch {
	case strings.Contains(ua, "valtis"):
		return ClientValtis
	case strings.Contains(ua, "v2rayn"):
		return ClientDual
	case strings.Contains(ua, "happ"),
		strings.Contains(ua, "v2raytun"),
		strings.Contains(ua, "shadowrocket"),
		strings.Contains(ua, "streisand"),
		strings.Contains(ua, "foxray"),
		strings.Contains(ua, "v2box"):
		return ClientXray
	case strings.Contains(ua, "hiddify"),
		strings.Contains(ua, "nekobox"),
		strings.Contains(ua, "nekoray"),
		strings.Contains(ua, "clash"),
		strings.Contains(ua, "mihomo"),
		strings.Contains(ua, "sing-box"),
		strings.Contains(ua, "karing"):
		return ClientSingBox
	case strings.Contains(ua, "mozilla/"):
		return ClientBrowser
	default:
		// CLI fetchers (curl/wget/generic VPN clients) receive universal Xray-compatible VLESS links.
		return ClientXray
	}
}

// SelectURIsForClient chooses only 100% natively supported links for the detected client engine.
func SelectURIsForClient(kind ClientKind, b aegis.CompatExportBundle) []string {
	out := make([]string, 0, 6)
	add := func(u string) {
		if strings.TrimSpace(u) != "" {
			out = append(out, u)
		}
	}
	switch kind {
	case ClientValtis:
		// Full adaptive 5-gear valtis-aegis:// link first, plus standard fallbacks
		add(b.ValtisURI)
		add(b.XHTTPRealityURI)
		add(b.VisionRealityURI)
		add(b.AnyTLSURI)
		add(b.CDNURI)
		add(b.BridgeURI)
	case ClientDual:
		// v2rayN supports all 5 standard gears (Xray XHTTP + Vision + CDN + RU-Bridge + sing-box AnyTLS)
		add(b.XHTTPRealityURI)
		add(b.VisionRealityURI)
		add(b.AnyTLSURI)
		add(b.CDNURI)
		add(b.BridgeURI)
	case ClientSingBox:
		// Hiddify / Nekobox / Mihomo / sing-box: Vision + AnyTLS + CDN + RU-Bridge
		add(b.VisionRealityURI)
		add(b.AnyTLSURI)
		add(b.CDNURI)
		add(b.BridgeURI)
	default:
		// Happ / V2RayTun / Shadowrocket (Xray-core): 4 native VLESS gears (no unsupported anytls://)
		add(b.XHTTPRealityURI)
		add(b.VisionRealityURI)
		add(b.CDNURI)
		add(b.BridgeURI)
	}
	return out
}

// NewHandler constructs the Smart User-Agent HTTP handler for `/sub/<token>`.
func NewHandler(cfg ServerConfig) http.Handler {
	if strings.TrimSpace(cfg.ProfileTitle) == "" {
		cfg.ProfileTitle = "VALTIS-Aegis"
	}
	if cfg.UpdateIntervalHours <= 0 {
		cfg.UpdateIntervalHours = 12
	}
	if strings.TrimSpace(cfg.DecoyTitle) == "" {
		cfg.DecoyTitle = "Service Operational"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/sub/", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/sub/"))
		if token == "" || strings.Contains(token, "/") {
			http.NotFound(w, r)
			return
		}
		var matched *UserSubscription
		for i := range cfg.Users {
			if subtle.ConstantTimeCompare([]byte(cfg.Users[i].Token), []byte(token)) == 1 {
				matched = &cfg.Users[i]
				break
			}
		}
		if matched == nil {
			http.NotFound(w, r)
			return
		}

		kind := DetectClientKind(r.Header.Get("User-Agent"))
		if force := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("client"))); force != "" {
			switch ClientKind(force) {
			case ClientValtis, ClientXray, ClientDual, ClientSingBox:
				kind = ClientKind(force)
			}
		}

		// Protect against passive web crawlers and accidental browser clicks
		if kind == ClientBrowser {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "<!doctype html><html><head><title>%s</title></head><body><h1>%s</h1><p>Status: OK</p></body></html>", cfg.DecoyTitle, cfg.DecoyTitle)
			return
		}

		bundle, err := aegis.ExportCompatBundle(matched.Config)
		if err != nil {
			http.Error(w, "invalid server configuration", http.StatusInternalServerError)
			return
		}
		uris := SelectURIsForClient(kind, bundle)
		plain := strings.Join(uris, "\n") + "\n"

		w.Header().Set("profile-title", "base64:"+base64.StdEncoding.EncodeToString([]byte(cfg.ProfileTitle)))
		w.Header().Set("profile-update-interval", fmt.Sprintf("%d", cfg.UpdateIntervalHours))
		if cfg.SupportURL != "" {
			w.Header().Set("support-url", cfg.SupportURL)
		}
		if cfg.WebPageURL != "" {
			w.Header().Set("profile-web-page-url", cfg.WebPageURL)
		}
		if cfg.Announce != "" {
			w.Header().Set("announce", "base64:"+base64.StdEncoding.EncodeToString([]byte(cfg.Announce)))
		}
		if matched.TotalBytes > 0 || matched.ExpireUnix > 0 {
			w.Header().Set("subscription-userinfo", fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d",
				matched.UploadBytes, matched.DownloadBytes, matched.TotalBytes, matched.ExpireUnix))
		}
		w.Header().Set("X-Valtis-Client-Kind", string(kind))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")

		if strings.EqualFold(r.URL.Query().Get("format"), "raw") {
			_, _ = w.Write([]byte(plain))
			return
		}
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(plain))))
	})
	return mux
}

func main() {
	listen := flag.String("listen", envOr("VALTIS_SUB_LISTEN", "127.0.0.1:8080"), "HTTP listen address")
	cfgPath := flag.String("config", envOr("VALTIS_SUB_CONFIG", "/etc/valtis/aegis-sub.json"), "Path to subscription JSON config")
	flag.Parse()

	raw, err := os.ReadFile(*cfgPath)
	if err != nil {
		log.Fatalf("read config %s: %v", *cfgPath, err)
	}
	var cfg ServerConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		log.Fatalf("parse config %s: %v", *cfgPath, err)
	}

	srv := &http.Server{
		Addr:              *listen,
		Handler:           NewHandler(cfg),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("VALTIS-Aegis Smart User-Agent Subscription Router listening on %s (%d users)", *listen, len(cfg.Users))
	log.Fatal(srv.ListenAndServe())
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
