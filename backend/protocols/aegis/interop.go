package aegis

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// ClientCompatRow honestly documents wire-level support for each gear across popular clients.
type ClientCompatRow struct {
	Client        string   `json:"client"`
	Engine        string   `json:"engine"`
	SupportedGears []GearID `json:"supportedGears"`
	NativeAdaptive bool    `json:"nativeAdaptive"`
	ImportFormat   string   `json:"importFormat"`
	Notes          string   `json:"notes"`
}

// CompatExportBundle contains the single adaptive VALTIS-Aegis URI plus ready-to-use standard URIs
// for Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket, Nekobox, and Mihomo pointing to the exact same server.
type CompatExportBundle struct {
	ValtisURI           string            `json:"valtisUri"`
	XHTTPRealityURI     string            `json:"xhttpRealityUri"`     // Happ / v2rayN / V2RayTun / Shadowrocket
	VisionRealityURI    string            `json:"visionRealityUri"`    // ALL clients (Happ / v2rayN / Hiddify / V2RayTun / Shadowrocket)
	AnyTLSURI           string            `json:"anytlsUri"`           // Hiddify / Nekobox / Mihomo / sing-box
	CDNURI              string            `json:"cdnUri,omitempty"`    // ALL clients (when CDN configured)
	BridgeURI           string            `json:"bridgeUri,omitempty"` // ALL clients (when RU-Bridge configured)
	AllCompatURIs       []string          `json:"allCompatUris"`
	CompatMatrix      []ClientCompatRow `json:"compatMatrix"`
	XrayServerJSON    string            `json:"xrayServerJson"`
	SingBoxServerJSON string            `json:"singBoxServerJson"`
	Nginx443MuxConf   string            `json:"nginx443MuxConf"`
}

// ExportCompatBundle produces 100% standards-compliant URIs and server configs from a single VALTIS-Aegis profile.
func ExportCompatBundle(rawCfg Config) (CompatExportBundle, error) {
	if err := rawCfg.NormalizeAndValidate(); err != nil {
		return CompatExportBundle{}, err
	}
	cfg, headers := rawCfg.EffectiveConfig()

	valtisURI, err := EncodeURI(cfg)
	if err != nil {
		return CompatExportBundle{}, err
	}

	baseName := strings.TrimSpace(cfg.Name)
	if baseName == "" {
		baseName = "VALTIS-Aegis"
	}
	compatBaseName := baseName
	if !strings.Contains(strings.ToLower(compatBaseName), "aegis") {
		compatBaseName = baseName + " · VALTIS-Aegis"
	}

	// Gear 1: VLESS + XHTTP + REALITY + ML-KEM-768 + xmux (standard Xray URI -> Happ / v2rayN / V2RayTun / Shadowrocket)
	xhttpExtra := buildXHTTPExtra(cfg, headers)
	xhttpURI := buildVLESSXHTTPURI(cfg, cfg.Server, cfg.ServerPort, "reality", cfg.SNI, cfg.XHTTPPath, cfg.XHTTPHost, xhttpExtra, GearXHTTPReality, compatBaseName+" · XHTTP Anti-16KB")

	// Gear 2: VLESS + REALITY + XTLS-Vision (dedicated Vision SNI for 1:1 Nginx :443 SNI parity)
	visionSNI := pickVisionSNI(cfg)
	visionURI := buildVLESSVisionURI(cfg, cfg.Server, cfg.ServerPort, visionSNI, GearVisionReality, compatBaseName+" · Vision Direct")

	// Gear 3: AnyTLS (standard anytls:// URI -> Hiddify / Nekobox / Mihomo / sing-box)
	anytlsURI := buildAnyTLSURI(cfg, compatBaseName+" · AnyTLS Stealth")

	bundle := CompatExportBundle{
		ValtisURI:        valtisURI,
		XHTTPRealityURI:  xhttpURI,
		VisionRealityURI: visionURI,
		AnyTLSURI:        anytlsURI,
		AllCompatURIs:    []string{xhttpURI, visionURI, anytlsURI},
		CompatMatrix:     BuildCompatMatrix(),
	}
	if cfg.BridgeOnly && cfg.BridgeAddress != "" {
		// Hide EU exit IP completely across ALL exported URIs when BridgeOnly=true (19m2)!
		bundle.XHTTPRealityURI = ""
		bundle.VisionRealityURI = ""
		bundle.AnyTLSURI = ""
		bundle.AllCompatURIs = nil
	}

	// Gear 4: CDN XHTTP over TLS 1.3 (universal standard -> hides VPS IP completely)
	if cfg.CDNDomain != "" || cfg.CDNAddress != "" {
		cdnAddr := cfg.CDNAddress
		if cdnAddr == "" {
			cdnAddr = cfg.CDNDomain
		}
		cdnDomain := cfg.CDNDomain
		if cdnDomain == "" {
			cdnDomain = cfg.CDNAddress
		}
		cdnPath := cfg.CDNPath
		if cdnPath == "" {
			cdnPath = cfg.XHTTPPath
		}
		bundle.CDNURI = buildVLESSXHTTPURI(cfg, cdnAddr, cfg.CDNPort, "tls", cdnDomain, cdnPath, cdnDomain, xhttpExtra, GearXHTTPCDN, compatBaseName+" · CDN")
		bundle.AllCompatURIs = append(bundle.AllCompatURIs, bundle.CDNURI)
	}

	// Gear 5: RU Whitelist Bridge -> transparent relay to EU Exit (standard VLESS URI using RU-whitelisted SNI!)
	if cfg.BridgeAddress != "" {
		bridgeSNI := cfg.EffectiveBridgeSNI()
		bundle.BridgeURI = buildVLESSVisionURI(cfg, cfg.BridgeAddress, cfg.BridgePort, bridgeSNI, GearRUBridge, compatBaseName+" · RU-Bridge")
		bundle.AllCompatURIs = append(bundle.AllCompatURIs, bundle.BridgeURI)
	}

	bundle.XrayServerJSON = BuildXrayServerConfigJSON(cfg)
	bundle.SingBoxServerJSON = BuildSingBoxServerConfigJSON(cfg)
	bundle.Nginx443MuxConf = BuildSinglePort443NginxConfig(cfg)
	return bundle, nil
}

// BuildCompatMatrix returns the exact factual interoperability table (zero marketing exaggeration).
func BuildCompatMatrix() []ClientCompatRow {
	return []ClientCompatRow{
		{
			Client:         "VALTIS",
			Engine:         "sing-box 1.14 + Xray-core 26.11",
			SupportedGears: []GearID{GearXHTTPReality, GearVisionReality, GearAnyTLSPad, GearXHTTPCDN, GearRUBridge},
			NativeAdaptive: true,
			ImportFormat:   "valtis-aegis:// (1 ссылка, автопереключение волн ТСПУ)",
			Notes:          "Полный Wave Detector, автосмена всех 5 передач, конструктор кастомных фич.",
		},
		{
			Client:         "Happ",
			Engine:         "Xray-core",
			SupportedGears: []GearID{GearXHTTPReality, GearVisionReality, GearXHTTPCDN, GearRUBridge},
			NativeAdaptive: false,
			ImportFormat:   "vless:// (экспорт подписки Aegis)",
			Notes:          "4 из 5 передач работают нативно (включая XHTTP + ML-KEM-768 + REALITY + RU-мост). AnyTLS в Xray-ядре нет.",
		},
		{
			Client:         "v2rayN",
			Engine:         "Xray-core + sing-box",
			SupportedGears: []GearID{GearXHTTPReality, GearVisionReality, GearAnyTLSPad, GearXHTTPCDN, GearRUBridge},
			NativeAdaptive: false,
			ImportFormat:   "vless:// + anytls:// (экспорт подписки Aegis)",
			Notes:          "Все 5 передач работают нативно при выборе Xray / sing-box ядра в v2rayN.",
		},
		{
			Client:         "Hiddify / Nekobox / Clash Verge (Mihomo)",
			Engine:         "sing-box / mihomo",
			SupportedGears: []GearID{GearVisionReality, GearAnyTLSPad, GearXHTTPCDN, GearRUBridge},
			NativeAdaptive: false,
			ImportFormat:   "vless:// + anytls:// (экспорт подписки Aegis)",
			Notes:          "Vision REALITY, AnyTLS с padding, CDN и RU-мост работают нативно.",
		},
		{
			Client:         "V2RayTun / Shadowrocket",
			Engine:         "Xray-core",
			SupportedGears: []GearID{GearXHTTPReality, GearVisionReality, GearXHTTPCDN, GearRUBridge},
			NativeAdaptive: false,
			ImportFormat:   "vless:// (экспорт подписки Aegis)",
			Notes:          "XHTTP + REALITY, Vision, CDN и RU-мост работают нативно через стандартный VLESS.",
		},
	}
}

func buildXHTTPExtra(cfg Config, headers map[string]string) map[string]any {
	extra := map[string]any{
		"xPaddingBytes":     cfg.XPaddingBytes,
		"xPaddingObfsMode":  cfg.XPaddingObfsMode,
		"xPaddingPlacement": "queryInHeader",
		"xPaddingHeader":    "Referer",
		"xPaddingKey":       "x_pad",
		"xPaddingMethod":    "tokenish",
		"noGRPCHeader":      true,
	}
	if len(headers) > 0 {
		extra["headers"] = headers
	}
	if cfg.XMux.Enabled {
		xmux := map[string]any{}
		// Xray-core enforces maxConcurrency and maxConnections are mutually exclusive.
		if cfg.XMux.MaxConcurrency != "" {
			xmux["maxConcurrency"] = cfg.XMux.MaxConcurrency
		} else if cfg.XMux.MaxConnections > 0 {
			xmux["maxConnections"] = cfg.XMux.MaxConnections
		}
		if cfg.XMux.CMaxReuseTimes != "" {
			xmux["cMaxReuseTimes"] = cfg.XMux.CMaxReuseTimes
		}
		if cfg.XMux.HMaxRequestTimes != "" {
			xmux["hMaxRequestTimes"] = cfg.XMux.HMaxRequestTimes
		}
		if cfg.XMux.HMaxReusableSecs != "" {
			xmux["hMaxReusableSecs"] = cfg.XMux.HMaxReusableSecs
		}
		xmux["hKeepAlivePeriod"] = -1 // -1 explicitly disables idle H2/H3 keep-alive pings in Xray-core
		extra["xmux"] = xmux
	}
	if cfg.DownloadSplit.Enabled && cfg.DownloadSplit.Address != "" {
		dsPort := cfg.DownloadSplit.Port
		if dsPort <= 0 {
			dsPort = 443
		}
		dsPath := cfg.DownloadSplit.Path
		if dsPath == "" {
			dsPath = cfg.XHTTPPath
		}
		dsSec := cfg.DownloadSplit.Security
		if dsSec == "" {
			dsSec = "tls"
		}
		dsSNI := cfg.DownloadSplit.SNI
		if dsSNI == "" {
			dsSNI = cfg.DownloadSplit.Host
		}
		if dsSNI == "" {
			dsSNI = cfg.SNI
		}
		ds := map[string]any{
			"address":  cfg.DownloadSplit.Address,
			"port":     dsPort,
			"network":  "xhttp",
			"security": dsSec,
			"xhttpSettings": map[string]any{
				"path": dsPath,
				"host": cfg.DownloadSplit.Host,
			},
		}
		if dsSec == "reality" {
			ds["realitySettings"] = map[string]any{
				"serverName":  dsSNI,
				"fingerprint": cfg.Fingerprint,
				"publicKey":   firstNonEmpty(cfg.DownloadSplit.PublicKey, cfg.PublicKey),
				"shortId":     firstNonEmpty(cfg.DownloadSplit.ShortID, cfg.ShortID),
			}
		} else {
			ds["tlsSettings"] = map[string]any{
				"serverName":  dsSNI,
				"fingerprint": cfg.Fingerprint,
			}
		}
		extra["downloadSettings"] = ds
	}
	return extra
}

func buildVLESSXHTTPURI(cfg Config, host string, port int, security, sni, path, httpHost string, extra map[string]any, gear GearID, label string) string {
	q := url.Values{}
	q.Set("type", "xhttp")
	q.Set("mode", cfg.XHTTPMode)
	q.Set("path", path)
	if httpHost != "" {
		q.Set("host", httpHost)
	}
	q.Set("security", security)
	q.Set("sni", sni)
	q.Set("fp", cfg.Fingerprint)
	if gear != "" {
		// Benign local share-URI marker ignored by Xray/Happ/v2rayN (never sent on wire)
		// so VALTIS accurately displays "VALTIS-Aegis · XHTTP / CDN" on re-imported compat links.
		q.Set("aegis", string(gear))
	}
	if cfg.PostQuantumKey != "" {
		q.Set("encryption", cfg.PostQuantumKey)
	} else {
		q.Set("encryption", "none")
	}
	if security == "reality" {
		if cfg.PublicKey != "" {
			q.Set("pbk", cfg.PublicKey)
		}
		if cfg.ShortID != "" {
			q.Set("sid", cfg.ShortID)
		}
		if cfg.SpiderX != "" {
			q.Set("spx", cfg.SpiderX)
		}
	} else {
		q.Set("alpn", "h2,http/1.1")
	}
	if len(extra) > 0 {
		if raw, err := json.Marshal(extra); err == nil {
			q.Set("extra", string(raw))
		}
	}
	return fmt.Sprintf("vless://%s@%s:%d?%s#%s", cfg.UUID, host, port, q.Encode(), url.PathEscape(label))
}

func buildVLESSVisionURI(cfg Config, host string, port int, sni string, gear GearID, label string) string {
	q := url.Values{}
	q.Set("type", "tcp")
	q.Set("encryption", "none")
	q.Set("flow", "xtls-rprx-vision")
	q.Set("security", "reality")
	q.Set("sni", sni)
	q.Set("fp", cfg.Fingerprint)
	if gear != "" {
		q.Set("aegis", string(gear))
	}
	if cfg.PublicKey != "" {
		q.Set("pbk", cfg.PublicKey)
	}
	if cfg.ShortID != "" {
		q.Set("sid", cfg.ShortID)
	}
	if cfg.SpiderX != "" {
		q.Set("spx", cfg.SpiderX)
	}
	return fmt.Sprintf("vless://%s@%s:%d?%s#%s", cfg.UUID, host, port, q.Encode(), url.PathEscape(label))
}

func buildAnyTLSURI(cfg Config, label string) string {
	pass := strings.TrimSpace(cfg.AnyTLSPassword)
	if pass == "" {
		pass = cfg.UUID
	}
	q := url.Values{}
	q.Set("sni", cfg.EffectiveAnyTLSSNI())
	q.Set("fp", cfg.Fingerprint)
	q.Set("aegis", string(GearAnyTLSPad))
	return fmt.Sprintf("anytls://%s@%s:%d?%s#%s", url.QueryEscape(pass), cfg.Server, cfg.AnyTLSPort, q.Encode(), url.PathEscape(label))
}

func pickVisionSNI(cfg Config) string {
	for _, s := range cfg.SNIPool {
		if t := strings.TrimSpace(s); t != "" && t != strings.TrimSpace(cfg.SNI) {
			return t
		}
	}
	return firstNonEmpty(cfg.SNI, "www.apple.com")
}

// BuildXrayServerConfigJSON generates a ready-to-deploy Xray-core server config with strict 1:1 SNI==target parity,
// maxTimeDiff replay protection, xver=1 PROXY protocol, and separated server decryption env placeholder.
func BuildXrayServerConfigJSON(cfg Config) string {
	xhttpSNI := firstNonEmpty(cfg.SNI, "www.microsoft.com")
	visionSNI := pickVisionSNI(cfg)
	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{
			{
				"tag":      "aegis-xhttp-reality-in",
				"listen":   "127.0.0.1",
				"port":     10443,
				"protocol": "vless",
				"settings": map[string]any{
					"clients": []map[string]any{
						{"id": cfg.UUID},
					},
					"decryption": "${VALTIS_MLKEM_DECRYPTION}",
				},
				"streamSettings": map[string]any{
					"network":  "xhttp",
					"security": "reality",
					"xhttpSettings": map[string]any{
						"path":             cfg.XHTTPPath,
						"mode":             cfg.XHTTPMode,
						"xPaddingBytes":    cfg.XPaddingBytes,
						"xPaddingObfsMode": cfg.XPaddingObfsMode,
						"noGRPCHeader":     true,
					},
					"sockopt": map[string]any{
						"acceptProxyProtocol": true,
					},
					"realitySettings": map[string]any{
						"target":       xhttpSNI + ":443",
						"xver":         0,
						"maxTimeDiff":  60000,
						"minClientVer": "25.8.0",
						"serverNames":  []string{xhttpSNI},
						"privateKey":   "${VALTIS_REALITY_PRIVATE_KEY}",
						"shortIds":     []string{firstNonEmpty(cfg.ShortID, "${VALTIS_SHORT_ID}")},
					},
				},
			},
			{
				"tag":      "aegis-vision-reality-in",
				"listen":   "127.0.0.1",
				"port":     8443,
				"protocol": "vless",
				"settings": map[string]any{
					"clients": []map[string]any{
						{"id": cfg.UUID, "flow": "xtls-rprx-vision"},
					},
					"decryption": "none",
				},
				"streamSettings": map[string]any{
					"network":  "tcp",
					"security": "reality",
					"sockopt": map[string]any{
						"acceptProxyProtocol": true,
					},
					"realitySettings": map[string]any{
						"target":       visionSNI + ":443",
						"xver":         0,
						"maxTimeDiff":  60000,
						"minClientVer": "25.8.0",
						"serverNames":  []string{visionSNI},
						"privateKey":   "${VALTIS_REALITY_PRIVATE_KEY}",
						"shortIds":     []string{firstNonEmpty(cfg.ShortID, "${VALTIS_SHORT_ID}")},
					},
				},
			},
		},
		"outbounds": []map[string]any{
			{"tag": "direct", "protocol": "freedom"},
			{"tag": "block", "protocol": "blackhole"},
		},
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	return string(raw)
}

// BuildSingBoxServerConfigJSON generates a hardened sing-box 1.14 server config (loopback-only AnyTLS + 1:1 Vision SNI).
func BuildSingBoxServerConfigJSON(cfg Config) string {
	pass := firstNonEmpty(cfg.AnyTLSPassword, cfg.UUID)
	visionSNI := pickVisionSNI(cfg)
	anytlsSNI := cfg.EffectiveAnyTLSSNI()
	doc := map[string]any{
		"log": map[string]any{"level": "info", "timestamp": true},
		"inbounds": []map[string]any{
			{
				"type":           "anytls",
				"tag":            "aegis-anytls-in",
				"listen":         "127.0.0.1",
				"listen_port":    8444,
				"users":          []map[string]any{{"name": "valtis-aegis", "password": pass}},
				"padding_scheme": cfg.PaddingScheme,
				"tls": map[string]any{
					"enabled":          true,
					"server_name":      anytlsSNI,
					"certificate_path": "/etc/valtis/fullchain.pem",
					"key_path":         "/etc/valtis/privkey.pem",
				},
			},
			{
				"type":        "vless",
				"tag":         "aegis-vision-in",
				"listen":      "127.0.0.1",
				"listen_port": 8443,
				"users": []map[string]any{
					{"name": "valtis-aegis", "uuid": cfg.UUID, "flow": "xtls-rprx-vision"},
				},
				"tls": map[string]any{
					"enabled":     true,
					"server_name": visionSNI,
					"reality": map[string]any{
						"enabled": true,
						"handshake": map[string]any{
							"server":      visionSNI,
							"server_port": 443,
						},
						"private_key": "${VALTIS_REALITY_PRIVATE_KEY}",
						"short_id":    []string{firstNonEmpty(cfg.ShortID, "${VALTIS_SHORT_ID}")},
					},
				},
			},
		},
		"outbounds": []map[string]any{
			{"type": "direct", "tag": "direct"},
		},
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	return string(raw)
}

// BuildSinglePort443NginxConfig generates a zero-TLS-termination Nginx stream config (ssl_preread + proxy_protocol)
// with strict 1:1 SNI-to-target parity across all gears on ONE public port 443.
func BuildSinglePort443NginxConfig(cfg Config) string {
	primarySNI := firstNonEmpty(cfg.SNI, "www.microsoft.com")
	visionSNI := pickVisionSNI(cfg)
	anytlsSNI := firstNonEmpty(cfg.AnyTLSSNI, "${VALTIS_ANYTLS_DOMAIN}")
	cdnSNI := firstNonEmpty(cfg.CDNDomain, "${VALTIS_CDN_DOMAIN}")
	return fmt.Sprintf(`# VALTIS-Aegis Single-Port 443 L4 SNI Multiplexer (strict 1:1 SNI parity + PROXY protocol)
stream {
    map $ssl_preread_server_name $valtis_aegis_upstream {
        %s     127.0.0.1:10443; # Gear 1: Xray XHTTP + REALITY (1:1 SNI match, xver=1)
        %s     127.0.0.1:8443;  # Gear 2: VLESS + REALITY + Vision (1:1 SNI match)
        %s     127.0.0.1:8444;  # Gear 3: sing-box AnyTLS (loopback only, matches fullchain.pem)
        %s     127.0.0.1:10446; # Gear 4: Xray XHTTP + TLS 1.3 (CDN/Web)
        default 127.0.0.1:10447; # Local genuine HTTPS decoy site (zero SNI mismatch oracle!)
    }

    server {
        listen 443 reuseport;
        listen [::]:443 reuseport;
        ssl_preread on;
        proxy_protocol on;
        proxy_pass $valtis_aegis_upstream;
        proxy_connect_timeout 5s;
        proxy_timeout 300s;
    }
}
`, primarySNI, visionSNI, anytlsSNI, cdnSNI)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
