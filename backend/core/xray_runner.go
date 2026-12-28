package core

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"valtis-next/backend/packet"
	"valtis-next/backend/probe"
	"valtis-next/backend/protocols/aegis"
)

// ExtractXrayOutboundHosts collects every unique physical server IP/domain from a profile
// (including all proxy outbounds inside a multi-outbound RawXrayJSON balancer config)
// so TUN route_exclude_address, dns-direct, and Windows WFP Kill Switch allow ALL real exits.
func ExtractXrayOutboundHosts(p Profile) []string {
	var hosts []string
	seen := map[string]bool{}
	add := func(raw string) {
		h := strings.TrimSpace(raw)
		if h == "" {
			return
		}
		if hostOnly, _, err := net.SplitHostPort(h); err == nil && hostOnly != "" {
			h = hostOnly
		}
		h = strings.Trim(h, "[]")
		if h == "" || strings.EqualFold(h, "localhost") || h == "127.0.0.1" || h == "::1" {
			return
		}
		k := strings.ToLower(h)
		if !seen[k] {
			seen[k] = true
			hosts = append(hosts, h)
		}
	}
	add(p.Address)
	if raw := strings.TrimSpace(p.RawXrayJSON); raw != "" {
		var doc map[string]any
		if json.Unmarshal([]byte(raw), &doc) == nil {
			if obs, ok := doc["outbounds"].([]any); ok {
				for _, it := range obs {
					m, _ := it.(map[string]any)
					if m == nil {
						continue
					}
					proto := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
					if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
						continue
					}
					if set, ok := m["settings"].(map[string]any); ok {
						add(asJSONString(set["address"]))
						add(asJSONString(set["server"]))
						if vn, ok := set["vnext"].([]any); ok {
							for _, v := range vn {
								if vm, ok := v.(map[string]any); ok {
									add(asJSONString(vm["address"]))
								}
							}
						}
						if srvs, ok := set["servers"].([]any); ok {
							for _, sv := range srvs {
								if sm, ok := sv.(map[string]any); ok {
									add(asJSONString(sm["address"]))
								}
							}
						}
						if peers, ok := set["peers"].([]any); ok {
							for _, pr := range peers {
								if pm, ok := pr.(map[string]any); ok {
									add(asJSONString(pm["endpoint"]))
									add(asJSONString(pm["address"]))
								}
							}
						}
					}
				}
			}
		}
	}
	return hosts
}

// isSingleProxyXrayJSON reports whether rawJSON is a single-outbound Xray JSON config
// (no balancers/observatory, no dialerProxy/proxySettings chains) that can safely share ONE fast xray.exe batch process!
func isSingleProxyXrayJSON(rawJSON string) bool {
	s := strings.TrimSpace(rawJSON)
	if s == "" {
		return false
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(s), &doc); err != nil {
		return false
	}
	if _, ok := doc["burstObservatory"].(map[string]any); ok {
		return false
	}
	if _, ok := doc["observatory"].(map[string]any); ok {
		return false
	}
	if rt, ok := doc["routing"].(map[string]any); ok {
		if bals, ok := rt["balancers"].([]any); ok && len(bals) > 0 {
			return false
		}
	}
	rawObs, ok := doc["outbounds"].([]any)
	if !ok || len(rawObs) == 0 {
		return false
	}
	proxyCount := 0
	for _, it := range rawObs {
		m, ok := it.(map[string]any)
		if !ok || m == nil {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
		if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
			continue
		}
		if proto == "hysteria" || proto == "hysteria2" {
			return false
		}
		if ss, ok := m["streamSettings"].(map[string]any); ok {
			if fm, fmOK, _ := jsonFieldCI(ss, "finalmask"); fmOK && fm != nil {
				return false
			}
			if ts, tsOK, _ := jsonFieldCI(ss, "tlsSettings"); tsOK {
				if tsm, ok := ts.(map[string]any); ok {
					if _, p1, _ := jsonFieldCI(tsm, "pinnedPeerCertificateChainSha256"); p1 {
						return false
					}
					if _, p2, _ := jsonFieldCI(tsm, "pinnedPeerCertSha256"); p2 {
						return false
					}
					if _, p3, _ := jsonFieldCI(tsm, "pinnedPeerCertificatePublicKeySha256"); p3 {
						return false
					}
				}
			}
			if so, ok := ss["sockopt"].(map[string]any); ok {
				if dp, dpOK, _ := jsonFieldCI(so, "dialerProxy"); dpOK && hasNonEmptyJSONValue(dp) {
					return false
				}
			}
		}
		if ps, psOK, _ := jsonFieldCI(m, "proxySettings"); psOK && ps != nil {
			if pm, ok := ps.(map[string]any); ok {
				if tv, tvOK, _ := jsonFieldCI(pm, "tag"); tvOK && hasNonEmptyJSONValue(tv) {
					return false
				}
			}
		}
		proxyCount++
		if proxyCount > 1 {
			return false
		}
	}
	return proxyCount == 1
}

// RequiresXrayCore reports whether a profile uses Xray-specific transports, encryption, or full Xray JSON balancers
// (e.g. XHTTP / SplitHTTP, VLESS ML-KEM-768, AUTO/LTE-AUTO Xray JSON balancers, or VALTIS-Aegis XHTTP/CDN gears).
func RequiresXrayCore(p Profile) bool {
	if strings.TrimSpace(p.RawXrayJSON) != "" {
		return true
	}
	if strings.EqualFold(p.Protocol, aegis.TypeName) || strings.EqualFold(p.Protocol, aegis.TypeAlias) {
		if cfg, err := aegis.ParseURI(p.RawURI); err == nil {
			// Only engage Xray sidecar for real remote endpoints with XHTTP/CDN gears when xray.exe exists.
			if aegis.UsesXraySidecar(cfg, cfg.ActiveGear) && FindXrayBinary() != "" {
				return true
			}
		}
		return false
	}
	if raw := strings.TrimSpace(p.RawURI); raw != "" {
		if u, _, _, err := parseTolerantProxyURI(raw); err == nil {
			q := u.Query()
			typ := strings.ToLower(strings.TrimSpace(q.Get("type")))
			if typ == "xhttp" || typ == "splithttp" {
				return true
			}
			enc := strings.ToLower(strings.TrimSpace(q.Get("encryption")))
			if strings.EqualFold(u.Scheme, "vless") && enc != "" && enc != "none" {
				return true
			}
		}
	}
	if p.Outbound != nil {
		if tr, ok := p.Outbound["transport"].(map[string]any); ok {
			t, _ := tr["type"].(string)
			tl := strings.ToLower(strings.TrimSpace(t))
			if tl == "xhttp" || tl == "splithttp" {
				return true
			}
		}
		if enc, _ := p.Outbound["encryption"].(string); strings.EqualFold(p.Protocol, "vless") && enc != "" && !strings.EqualFold(enc, "none") {
			return true
		}
	}
	return false
}

// FindXrayBinary locates the bundled official xray.exe next to the executable (strictly verified for PE arch).
// In production builds, untrusted CWD and PATH directories are NEVER searched to block executable hijacking.
func FindXrayBinary() string {
	binName := "xray"
	if runtime.GOOS == "windows" {
		binName = "xray.exe"
	}
	candidates := make([]string, 0, 8)
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "core", binName),
			filepath.Join(dir, binName),
		)
		if runtime.GOOS == "darwin" {
			// Standard macOS .app bundle layout: Contents/MacOS/ValtisNext -> Contents/Resources/core/xray
			candidates = append(candidates,
				filepath.Join(dir, "..", "Resources", "core", binName),
				filepath.Join(dir, "..", "Resources", binName),
			)
		} else if runtime.GOOS == "linux" {
			// Standard Linux .deb/.rpm/.AppImage package layouts
			candidates = append(candidates,
				filepath.Join(dir, "..", "lib", "valtis", "core", binName),
				"/usr/lib/valtis/core/"+binName,
			)
		}
	}
	if allowDevXrayLookup {
		if wd, err := os.Getwd(); err == nil {
			cur := wd
			for i := 0; i < 4; i++ {
				candidates = append(candidates,
					filepath.Join(cur, "build", "windows", "xray", runtime.GOARCH, binName),
					filepath.Join(cur, "core", binName),
					filepath.Join(cur, "bin", "core", binName),
				)
				parent := filepath.Dir(cur)
				if parent == cur {
					break
				}
				cur = parent
			}
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Size() > 0 {
			if VerifyPEArchMatch(c) == nil {
				return c
			}
		}
	}
	if allowDevXrayLookup {
		if p, err := exec.LookPath(binName); err == nil && VerifyPEArchMatch(p) == nil {
			return p
		}
	}
	return ""
}

// BuildXrayConfigJSON builds a valid Xray-core JSON config (compatible wrapper without auth).
func BuildXrayConfigJSON(p Profile, socksPort int) ([]byte, error) {
	return BuildXrayConfigJSONWithAuth(p, socksPort, "", "")
}

// BuildXrayConfigJSONWithAuth builds a hardened Xray-core JSON config with per-launch SOCKS5 authentication
// (blocking local spyware hijack of loopback Xray), strict TLS verification (ignoring untrusted allowInsecure=1),
// and real Xray TLS ClientHello fragmentation when configured on VALTIS-Aegis.
func BuildXrayConfigJSONWithAuth(p Profile, socksPort int, socksUser, socksPass string) ([]byte, error) {
	return BuildXrayConfigJSONWithOptions(p, socksPort, socksUser, socksPass, nil)
}

// BuildXrayConfigJSONWithOptions builds a hardened Xray-core JSON config applying per-subscription / global
// packet.TuningConfig (HandshakeShield, Anti16KBGuard, Fragmentation, XHTTP 16KB padding, REALITY-safe 1-3 packet split).
// Supports: full Xray JSON configs (AUTO / LTE-AUTO multi-outbound balancers), valtis-aegis://, vless://, trojan://,
// and single-outbound JSON profiles with empty RawURI.
func BuildXrayConfigJSONWithOptions(p Profile, socksPort int, socksUser, socksPass string, tuning *packet.TuningConfig) ([]byte, error) {
	if socksPort <= 0 {
		return nil, errors.New("xray: invalid socks port")
	}
	if strings.TrimSpace(p.RawXrayJSON) != "" {
		return buildHardenedFullXrayConfig(p.RawXrayJSON, socksPort, socksUser, socksPass, tuning)
	}
	raw := strings.TrimSpace(p.RawURI)
	if raw == "" {
		if p.Outbound != nil {
			return buildXrayConfigFromOutboundMap(p, socksPort, socksUser, socksPass, tuning)
		}
		return nil, errors.New("xray: profile missing raw URI")
	}
	var aegisFrag aegis.TLSFragmentConfig
	if strings.HasPrefix(strings.ToLower(raw), aegis.URIScheme) || strings.HasPrefix(strings.ToLower(raw), aegis.AliasURIScheme) {
		cfg, err := aegis.ParseURI(raw)
		if err != nil {
			return nil, fmt.Errorf("xray: parse aegis uri: %w", err)
		}
		effCfg, _ := cfg.EffectiveConfig()
		aegisFrag = effCfg.TLSFragment
		vlessURI, err := aegis.BuildXrayClientURI(effCfg, effCfg.ActiveGear)
		if err != nil {
			return nil, fmt.Errorf("xray: build aegis xhttp uri: %w", err)
		}
		raw = vlessURI
	}
	u, _, _, err := parseTolerantProxyURI(raw)
	if err != nil {
		return nil, fmt.Errorf("xray: parse uri: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "vless" && scheme != "trojan" {
		return nil, fmt.Errorf("xray: unsupported scheme %q for xray sidecar", u.Scheme)
	}
	uid := ""
	if u.User != nil {
		uid = u.User.Username()
		if scheme == "trojan" {
			if pw, hasPw := u.User.Password(); hasPw {
				uid = uid + ":" + pw
			}
		}
		uid = strings.TrimSpace(uid)
	}
	host := strings.TrimSpace(u.Hostname())
	port := parsePortOr(u.Port(), 443)
	if uid == "" || host == "" {
		return nil, errors.New("xray: missing credentials or server host")
	}

	q := u.Query()
	enc := strings.TrimSpace(q.Get("encryption"))
	if enc == "" {
		enc = "none"
	}
	flow := strings.TrimSpace(q.Get("flow"))
	network := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if network == "" {
		network = "tcp"
	}
	if network == "splithttp" {
		network = "xhttp"
	}
	security := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if security == "" {
		if scheme == "trojan" {
			security = "tls"
		} else {
			security = "none"
		}
	}
	sni := strings.TrimSpace(q.Get("sni"))
	if sni == "" {
		sni = host
	}
	fp := strings.TrimSpace(q.Get("fp"))
	if fp == "" {
		if tuning != nil && strings.TrimSpace(tuning.UTLSFingerprint) != "" {
			fp = strings.TrimSpace(tuning.UTLSFingerprint)
		} else {
			fp = "chrome"
		}
	}

	streamSettings := map[string]any{
		"network":  network,
		"security": security,
	}

	switch security {
	case "tls":
		tlsCfg := map[string]any{
			"serverName":  sni,
			"fingerprint": fp,
		}
		if alpn := splitCSV(q.Get("alpn")); len(alpn) > 0 {
			tlsCfg["alpn"] = alpn
		}
		// Hardened: ignore untrusted allowInsecure=1 from imported URIs to prevent MITM downgrade.
		tlsCfg["allowInsecure"] = false
		streamSettings["tlsSettings"] = tlsCfg
	case "reality":
		realCfg := map[string]any{
			"serverName":  sni,
			"fingerprint": fp,
			"publicKey":   strings.TrimSpace(firstNonEmpty(q.Get("pbk"), q.Get("publicKey"))),
			"shortId":     strings.TrimSpace(firstNonEmpty(q.Get("sid"), q.Get("shortId"))),
			"spiderX":     strings.TrimSpace(q.Get("spx")),
		}
		if pqv := strings.TrimSpace(firstNonEmpty(q.Get("pqv"), q.Get("mldsa65Verify"))); pqv != "" {
			realCfg["mldsa65Verify"] = pqv
		}
		streamSettings["realitySettings"] = realCfg
	}

	switch network {
	case "xhttp":
		xhttpCfg := map[string]any{
			"path": strings.TrimSpace(q.Get("path")),
		}
		if xhttpCfg["path"] == "" {
			xhttpCfg["path"] = "/"
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			xhttpCfg["host"] = h
		}
		if m := strings.TrimSpace(q.Get("mode")); m != "" {
			xhttpCfg["mode"] = m
		}
		if extraRaw := strings.TrimSpace(q.Get("extra")); extraRaw != "" {
			var extraObj any
			if json.Unmarshal([]byte(extraRaw), &extraObj) == nil {
				xhttpCfg["extra"] = extraObj
			} else if unesc, uerr := url.QueryUnescape(extraRaw); uerr == nil && json.Unmarshal([]byte(unesc), &extraObj) == nil {
				xhttpCfg["extra"] = extraObj
			}
		}
		// Apply TSPU 16KB XHTTP padding obfuscation when Anti16KBGuard + XHTTPPadding are enabled
		// without clobbering existing author extra fields (e.g. xmux / downloadSettings).
		if tuning != nil && tuning.Anti16KBGuard && tuning.XHTTPPadding {
			var extraMap map[string]any
			if existing, ok := xhttpCfg["extra"].(map[string]any); ok {
				extraMap = existing
			} else {
				extraMap = map[string]any{}
			}
			if _, hasPad := extraMap["xPaddingBytes"]; !hasPad {
				extraMap["xPaddingBytes"] = "100-1000"
			}
			if _, hasObfs := extraMap["xPaddingObfsMode"]; !hasObfs {
				extraMap["xPaddingObfsMode"] = true
			}
			xhttpCfg["extra"] = extraMap
		}
		sanitizeXHTTPXmux(xhttpCfg)
		streamSettings["xhttpSettings"] = xhttpCfg
	case "ws":
		wsCfg := map[string]any{"path": q.Get("path")}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			wsCfg["host"] = h
		}
		streamSettings["wsSettings"] = wsCfg
	case "grpc":
		streamSettings["grpcSettings"] = map[string]any{
			"serviceName": q.Get("serviceName"),
		}
	}

	socksSettings := map[string]any{
		"auth": "noauth",
		"udp":  true,
	}
	if strings.TrimSpace(socksUser) != "" && strings.TrimSpace(socksPass) != "" {
		socksSettings["auth"] = "password"
		socksSettings["accounts"] = []map[string]any{
			{"user": socksUser, "pass": socksPass},
		}
	}

	var proxyOutbound map[string]any
	if scheme == "trojan" {
		proxyOutbound = map[string]any{
			"tag":      "proxy",
			"protocol": "trojan",
			"settings": map[string]any{
				"servers": []map[string]any{
					{
						"address":  host,
						"port":     port,
						"password": uid,
					},
				},
			},
			"streamSettings": streamSettings,
		}
	} else {
		userObj := map[string]any{
			"id":         uid,
			"encryption": enc,
		}
		if flow != "" && network == "tcp" {
			userObj["flow"] = flow
		}
		proxyOutbound = map[string]any{
			"tag":      "proxy",
			"protocol": "vless",
			"settings": map[string]any{
				"vnext": []map[string]any{
					{
						"address": host,
						"port":    port,
						"users":   []map[string]any{userObj},
					},
				},
			},
			"streamSettings": streamSettings,
		}
	}

	outbounds := []map[string]any{
		proxyOutbound,
		{
			"tag":      "direct",
			"protocol": "freedom",
		},
	}
	// Resolve Xray freedom TLS/TCP fragmentation from either VALTIS-Aegis or active per-subscription/global PacketTuning.
	aegisMode := strings.ToLower(strings.TrimSpace(aegisFrag.Mode))
	wantFrag := aegisMode == "stealth" || aegisMode == "disorder" || aegisMode == "aggressive"
	fragLen := strings.TrimSpace(aegisFrag.LengthRange)
	fragInt := strings.TrimSpace(aegisFrag.IntervalRange)
	packetsMode := "auto"
	isAggressive := aegisMode == "aggressive"
	anti16KB := false

	if tuning != nil {
		tMode := strings.ToLower(strings.TrimSpace(tuning.Fragmentation))
		anti16KB = tuning.Anti16KBGuard
		if tMode == "off" && !tuning.HandshakeShield && !tuning.Anti16KBGuard {
			wantFrag = false
		} else if tMode != "off" || tuning.HandshakeShield || tuning.Anti16KBGuard {
			wantFrag = true
			isAggressive = tMode == "aggressive"
			if packet.ValidateFragLengthRange(tuning.FragmentLength) {
				fragLen = strings.TrimSpace(tuning.FragmentLength)
			}
			if packet.ValidateFragDelayRange(tuning.FragmentDelay) {
				fragInt = strings.TrimSpace(tuning.FragmentDelay)
			}
			if pm := strings.ToLower(strings.TrimSpace(tuning.PacketsMode)); pm != "" {
				packetsMode = pm
			}
		}
	}

	if wantFrag && (security == "tls" || security == "reality") {
		if fragLen == "" {
			if isAggressive {
				fragLen = "10-30"
			} else {
				fragLen = "40-90"
			}
		}
		if fragInt == "" {
			if isAggressive {
				fragInt = "5-20"
			} else {
				fragInt = "10-35"
			}
		}
		// Pick REALITY-safe TCP packet split ("1-3") by default on REALITY (avoids tlshello handshake stalls),
		// or when Anti16KB + Aggressive is active; use "tlshello" on standard TLS unless "1-3" requested.
		xrayPackets := "tlshello"
		switch packetsMode {
		case "1-3":
			xrayPackets = "1-3"
		case "tlshello":
			xrayPackets = "tlshello"
		default:
			if security == "reality" || (anti16KB && isAggressive) {
				xrayPackets = "1-3"
			}
		}
		streamSettings["sockopt"] = map[string]any{"dialerProxy": "frag"}
		// Also attach dialerProxy to split downloadSettings when configured on XHTTP.
		if xhttpMap, ok := streamSettings["xhttpSettings"].(map[string]any); ok {
			if extraMap, ok := xhttpMap["extra"].(map[string]any); ok {
				if dlMap, ok := extraMap["downloadSettings"].(map[string]any); ok {
					dlSock, _ := dlMap["sockopt"].(map[string]any)
					if dlSock == nil {
						dlSock = map[string]any{}
					}
					dlSock["dialerProxy"] = "frag"
					dlMap["sockopt"] = dlSock
				}
			}
		}
		outbounds = append(outbounds, map[string]any{
			"tag":      "frag",
			"protocol": "freedom",
			"settings": map[string]any{
				"fragment": map[string]any{
					"packets":  xrayPackets,
					"length":   fragLen,
					"interval": fragInt,
				},
			},
		})
	}

	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{
			{
				"tag":      "socks-in",
				"listen":   "127.0.0.1",
				"port":     socksPort,
				"protocol": "socks",
				"settings": socksSettings,
			},
		},
		"outbounds": outbounds,
	}

	return json.MarshalIndent(doc, "", "  ")
}

// sanitizeXHTTPXmux enforces Xray 26.x mutual exclusion between xmux.maxConcurrency and xmux.maxConnections.
func sanitizeXHTTPXmux(xhttpCfg map[string]any) {
	if xhttpCfg == nil {
		return
	}
	extra, ok := xhttpCfg["extra"].(map[string]any)
	if !ok || extra == nil {
		return
	}
	xmux, ok := extra["xmux"].(map[string]any)
	if !ok || xmux == nil {
		return
	}
	if mc, hasMC := xmux["maxConcurrency"]; hasMC && mc != nil && mc != "" && mc != 0 && mc != float64(0) {
		delete(xmux, "maxConnections")
	}
}

func containsGeoAssetRef(vals []any) bool {
	for _, v := range vals {
		if s, ok := v.(string); ok {
			ls := strings.ToLower(strings.TrimSpace(s))
			if strings.HasPrefix(ls, "geosite:") || strings.HasPrefix(ls, "geoip:") || strings.HasPrefix(ls, "ext:") {
				return true
			}
		}
	}
	return false
}

func filterNonGeoStrings(vals []any) []any {
	out := make([]any, 0, len(vals))
	for _, v := range vals {
		if s, ok := v.(string); ok {
			ls := strings.ToLower(strings.TrimSpace(s))
			if strings.HasPrefix(ls, "geosite:") || strings.HasPrefix(ls, "geoip:") || strings.HasPrefix(ls, "ext:") {
				continue
			}
			out = append(out, s)
		}
	}
	return out
}

func deleteKeyCI(m map[string]any, target string) {
	if m == nil {
		return
	}
	for k := range m {
		if strings.EqualFold(k, target) {
			delete(m, k)
		}
	}
}

func sanitizeStreamSettingsSecurity(ss map[string]any, tuning *packet.TuningConfig) {
	if ss == nil {
		return
	}
	for k, v := range ss {
		switch strings.ToLower(k) {
		case "tlssettings":
			if tlsSet, ok := v.(map[string]any); ok {
				// Enforce strict TLS verification and block arbitrary file writes via masterKeyLog!
				deleteKeyCI(tlsSet, "masterKeyLog")
				deleteKeyCI(tlsSet, "allowInsecure")
				tlsSet["allowInsecure"] = false
				if tuning != nil && strings.TrimSpace(tuning.UTLSFingerprint) != "" {
					if strings.TrimSpace(asJSONString(tlsSet["fingerprint"])) == "" {
						tlsSet["fingerprint"] = strings.TrimSpace(tuning.UTLSFingerprint)
					}
				}
			}
		case "realitysettings":
			if realSet, ok := v.(map[string]any); ok {
				deleteKeyCI(realSet, "masterKeyLog")
				if tuning != nil && strings.TrimSpace(tuning.UTLSFingerprint) != "" {
					if strings.TrimSpace(asJSONString(realSet["fingerprint"])) == "" {
						realSet["fingerprint"] = strings.TrimSpace(tuning.UTLSFingerprint)
					}
				}
			}
		case "xhttpsettings", "splithttpsettings":
			if xh, ok := v.(map[string]any); ok {
				if tuning != nil && tuning.Anti16KBGuard && tuning.XHTTPPadding {
					extraMap, ok := xh["extra"].(map[string]any)
					if !ok || extraMap == nil {
						extraMap = map[string]any{}
					}
					if _, hasPad := extraMap["xPaddingBytes"]; !hasPad {
						extraMap["xPaddingBytes"] = "100-1000"
					}
					if _, hasObfs := extraMap["xPaddingObfsMode"]; !hasObfs {
						extraMap["xPaddingObfsMode"] = true
					}
					xh["extra"] = extraMap
				}
				sanitizeXHTTPXmux(xh)
				if extraMap, ok := xh["extra"].(map[string]any); ok {
					if dlMap, ok := extraMap["downloadSettings"].(map[string]any); ok {
						sanitizeStreamSettingsSecurity(dlMap, tuning)
					}
				}
			}
		}
	}
}

func sanitizeObservatoryURL(raw string) string {
	// Allow valid public HTTP and HTTPS probe endpoints configured by the VPN provider
	// (e.g. http://www.gstatic.com/generate_204 or https://cp.cloudflare.com/generate_204)
	// while strictly blocking loopback, RFC1918 LAN, link-local metadata, and non-HTTP schemes (SSRF protection).
	clean, err := probe.ValidateProbeURL(raw, false, false)
	if err != nil {
		return "https://cp.cloudflare.com/generate_204"
	}
	low := strings.ToLower(clean)
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
		return "https://cp.cloudflare.com/generate_204"
	}
	return clean
}

func isClientInboundTag(ts string) bool {
	switch ts {
	case "socks", "socks-in", "http", "http-in", "mixed", "mixed-in", "tun", "tun-in", "proxy", "proxy-in", "redir", "tproxy":
		return true
	}
	return strings.HasPrefix(ts, "in-") || strings.HasPrefix(ts, "socks") || strings.HasPrefix(ts, "mixed") || strings.HasPrefix(ts, "tun")
}

// buildHardenedFullXrayConfig takes an imported full Xray JSON profile (e.g. AUTO #1..#5, LTE-AUTO, or Happ multi-outbound
// balancer config) and hardens it for VALTIS sidecar execution:
//   - Replaces all inbounds with ONE authenticated loopback 127.0.0.1:<socksPort> SOCKS5 inbound ("socks-in").
//   - Replaces log with warning-only stdout (zero arbitrary file write paths).
//   - Strips masterKeyLog, api/stats/fakedns, burstObservatory.pingConfig.connectivity (SSRF), and ALL geosite:/geoip:/ext: refs.
//   - Drops any untrusted routing rules targeting freedom/direct outbounds (preventing direct-route leaks).
//   - Enforces allowInsecure=false on all TLS outbounds, fixes Xray 26.x xmux mutual exclusion, and applies tuning.
//   - Guarantees "socks-in" routes cleanly to the profile's primary balancerTag (or primary proxy outbound).
func isLTEBalancerCandidate(tag string, selectorRaw any) bool {
	if isLTEToken(tag) {
		return true
	}
	if arr, ok := selectorRaw.([]any); ok && len(arr) > 0 {
		allLTE := true
		for _, item := range arr {
			if !isLTEToken(asJSONString(item)) {
				allLTE = false
				break
			}
		}
		return allLTE
	}
	return false
}

func isLTEToken(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	if low == "" {
		return false
	}
	for _, kw := range []string{"lte", "лте", "mobile", "cellular", "whitelist", "белые", "белый", "4g", "5g"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func getCIValue(m map[string]any, name string) (any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok, _ := jsonFieldCI(m, name)
	return v, ok
}

func getCIMap(m map[string]any, name string) (map[string]any, bool) {
	v, ok := getCIValue(m, name)
	if !ok || v == nil {
		return nil, false
	}
	mm, ok := v.(map[string]any)
	return mm, ok && mm != nil
}

func getCISlice(m map[string]any, name string) ([]any, bool) {
	v, ok := getCIValue(m, name)
	if !ok || v == nil {
		return nil, false
	}
	sl, ok := v.([]any)
	return sl, ok
}

func getCIString(m map[string]any, name string) string {
	v, ok := getCIValue(m, name)
	if !ok {
		return ""
	}
	return asJSONString(v)
}

func buildHardenedFullXrayConfig(rawJSON string, socksPort int, socksUser, socksPass string, tuning *packet.TuningConfig) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		return nil, fmt.Errorf("xray: invalid full json config: %w", err)
	}
	rawObs, ok := getCISlice(doc, "outbounds")
	if !ok || len(rawObs) == 0 {
		return nil, errors.New("xray: full json config missing outbounds")
	}

	// Sanitize outbounds (case-insensitive): enforce allowInsecure=false, strip masterKeyLog, sanitize xmux, track freedom tags & primary proxy tag.
	firstProxyTag := ""
	freedomTags := map[string]bool{}
	for i, it := range rawObs {
		m, ok := it.(map[string]any)
		if !ok || m == nil {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(getCIString(m, "protocol")))
		tag := strings.TrimSpace(getCIString(m, "tag"))
		if tag == "" {
			tag = fmt.Sprintf("out-%d", i)
			deleteKeyCI(m, "tag")
			m["tag"] = tag
		}
		if proto == "freedom" {
			freedomTags[strings.ToLower(tag)] = true
		}
		if firstProxyTag == "" && proto != "" && proto != "freedom" && proto != "blackhole" && proto != "dns" && proto != "loopback" {
			firstProxyTag = tag
		}
		if ss, ok := getCIMap(m, "streamSettings"); ok {
			sanitizeStreamSettingsSecurity(ss, tuning)
		}
	}
	if firstProxyTag == "" {
		return nil, errors.New("xray: full json config contains no proxy outbound")
	}

	// Sanitize DNS block (case-insensitive): drop geosite:/geoip:/ext: from domains, expectIPs, expectedIPs, unexpectedIPs.
	var sanitizedDNS any
	if dnsObj, ok := getCIMap(doc, "dns"); ok {
		if srvs, ok := getCISlice(dnsObj, "servers"); ok {
			cleanSrvs := make([]any, 0, len(srvs))
			for _, sv := range srvs {
				if sm, ok := sv.(map[string]any); ok {
					dropServer := false
					for _, dk := range []string{"domains", "expectIPs", "expectedIPs", "unexpectedIPs"} {
						if vals, ok := getCIValue(sm, dk); ok {
							if sl, isSlice := vals.([]any); isSlice && containsGeoAssetRef(sl) {
								filtered := filterNonGeoStrings(sl)
								deleteKeyCI(sm, dk)
								if len(filtered) == 0 {
									if dk == "domains" {
										dropServer = true
										break
									}
								} else {
									sm[dk] = filtered
								}
							}
						}
					}
					if !dropServer {
						cleanSrvs = append(cleanSrvs, sm)
					}
				} else {
					cleanSrvs = append(cleanSrvs, sv)
				}
			}
			if len(cleanSrvs) > 0 {
				deleteKeyCI(dnsObj, "servers")
				dnsObj["servers"] = cleanSrvs
				sanitizedDNS = dnsObj
			}
		} else {
			sanitizedDNS = dnsObj
		}
	}

	// Sanitize routing rules (case-insensitive):
	// - NEVER allow untrusted subscription rules to route traffic to freedom/direct (prevents direct-route leaks!)
	// - Strip geosite:/geoip:/ext: across domain/domains/ip/source/sourceIP/localIP
	// - Detect authoritative default balancerTag from original rules (including port 0-65535 / network tcp),
	//   and NEVER silently fall back to an LTE balancer when a non-LTE balancer exists!
	firstBalancer := ""
	firstNonLTEBalancer := ""
	inferredDefaultBalancer := ""
	validBalancers := map[string]bool{}
	var cleanRules []any
	var cleanBalancers []any
	domainStrategy := "AsIs"
	if rt, ok := getCIMap(doc, "routing"); ok {
		if ds := strings.TrimSpace(getCIString(rt, "domainStrategy")); ds != "" {
			domainStrategy = ds
		}
		if bals, ok := getCISlice(rt, "balancers"); ok {
			for _, b := range bals {
				if bm, ok := b.(map[string]any); ok {
					bt := strings.TrimSpace(getCIString(bm, "tag"))
					if bt != "" {
						validBalancers[bt] = true
						if firstBalancer == "" {
							firstBalancer = bt
						}
						selVal, _ := getCIValue(bm, "selector")
						if firstNonLTEBalancer == "" && !isLTEBalancerCandidate(bt, selVal) {
							firstNonLTEBalancer = bt
						}
					}
					cleanBalancers = append(cleanBalancers, bm)
				}
			}
		}
		if rules, ok := getCISlice(rt, "rules"); ok {
			for _, r := range rules {
				rm, ok := r.(map[string]any)
				if !ok || rm == nil {
					continue
				}
				// Security #1: reject any untrusted routing rule targeting a freedom outbound (case-insensitive)!
				if outTag := strings.TrimSpace(getCIString(rm, "outboundTag")); outTag != "" && freedomTags[strings.ToLower(outTag)] {
					continue
				}
				// Remap client inbound tags cleanly to our hardened "socks-in" (drop rules targeting unrelated removed inbounds)
				matchesClientInbound := true
				if inTags, ok := getCISlice(rm, "inboundTag"); ok && len(inTags) > 0 {
					var newIn []string
					seenIn := map[string]bool{}
					for _, t := range inTags {
						ts := strings.ToLower(strings.TrimSpace(asJSONString(t)))
						if ts == "dns-proxy" {
							if !seenIn["dns-proxy"] {
								seenIn["dns-proxy"] = true
								newIn = append(newIn, "dns-proxy")
							}
						} else if isClientInboundTag(ts) {
							if !seenIn["socks-in"] {
								seenIn["socks-in"] = true
								newIn = append(newIn, "socks-in")
							}
						}
					}
					if len(newIn) == 0 {
						matchesClientInbound = false
						continue
					}
					// A rule scoped strictly to dns-proxy MUST NOT qualify as the default client balancer!
					matchesClientInbound = seenIn["socks-in"]
					deleteKeyCI(rm, "inboundTag")
					rm["inboundTag"] = newIn
				}
				// Infer authoritative default balancer from the FIRST broad client-scoped balancer rule
				// (honoring Xray's top-to-bottom rule precedence; accepts port "0-65535"/"1-65535" and network "tcp"/"tcp,udp").
				if inferredDefaultBalancer == "" && matchesClientInbound {
					if bt := strings.TrimSpace(getCIString(rm, "balancerTag")); bt != "" && validBalancers[bt] {
						_, hasDom := getCIValue(rm, "domain")
						_, hasDoms := getCIValue(rm, "domains")
						_, hasIP := getCIValue(rm, "ip")
						portVal, hasPort := getCIValue(rm, "port")
						portStr := strings.TrimSpace(asJSONString(portVal))
						isBroadPort := !hasPort || portStr == "" || portStr == "0-65535" || portStr == "1-65535"
						_, hasSrc := getCIValue(rm, "source")
						_, hasSrcIP := getCIValue(rm, "sourceIP")
						_, hasLocalIP := getCIValue(rm, "localIP")
						_, hasProto := getCIValue(rm, "protocol")
						_, hasUser := getCIValue(rm, "user")
						_, hasAttrs := getCIValue(rm, "attrs")
						netStr := strings.ToLower(strings.TrimSpace(getCIString(rm, "network")))
						isBroadNet := netStr == "" || netStr == "tcp" || (strings.Contains(netStr, "tcp") && strings.Contains(netStr, "udp"))
						if !hasDom && !hasDoms && !hasIP && isBroadPort && !hasSrc && !hasSrcIP && !hasLocalIP && !hasProto && !hasUser && !hasAttrs && isBroadNet {
							inferredDefaultBalancer = bt
						}
					}
				}
				// Security #6: strip geosite:/geoip:/ext: across all domain and IP rule fields (case-insensitive)
				dropRule := false
				for _, rk := range []string{"domain", "domains", "ip", "source", "sourceIP", "localIP"} {
					if vals, ok := getCIValue(rm, rk); ok {
						if sl, isSlice := vals.([]any); isSlice && containsGeoAssetRef(sl) {
							filtered := filterNonGeoStrings(sl)
							if len(filtered) == 0 {
								dropRule = true
								break
							}
							deleteKeyCI(rm, rk)
							rm[rk] = filtered
						}
					}
				}
				if dropRule {
					continue
				}
				cleanRules = append(cleanRules, rm)
			}
		}
	}

	primaryBalancer := inferredDefaultBalancer
	if primaryBalancer == "" {
		if firstNonLTEBalancer != "" {
			primaryBalancer = firstNonLTEBalancer
		} else if firstBalancer != "" && (firstProxyTag == "" || isLTEToken(getCIString(doc, "remarks"))) {
			// Never auto-route a non-LTE profile through an LTE-only balancer when a regular non-LTE outbound exists!
			primaryBalancer = firstBalancer
		}
	}

	// Ensure final catch-all rule routes "socks-in" into primaryBalancer (if configured) or firstProxyTag.
	catchAll := map[string]any{
		"type":       "field",
		"inboundTag": []string{"socks-in"},
	}
	if primaryBalancer != "" {
		catchAll["balancerTag"] = primaryBalancer
	} else {
		catchAll["outboundTag"] = firstProxyTag
	}
	cleanRules = append(cleanRules, catchAll)

	// Avoid local DNS hangs inside Xray when all geoip/IP routing rules were stripped (common in Happ JSON exports).
	hasIPRule := false
	for _, cr := range cleanRules {
		if rm, ok := cr.(map[string]any); ok {
			if _, ok := getCIValue(rm, "ip"); ok {
				hasIPRule = true
				break
			}
		}
	}
	if !hasIPRule && strings.EqualFold(domainStrategy, "IPIfNonMatch") {
		domainStrategy = "AsIs"
	}

	routingOut := map[string]any{
		"domainStrategy": domainStrategy,
		"rules":          cleanRules,
	}
	if len(cleanBalancers) > 0 {
		routingOut["balancers"] = cleanBalancers
	}

	socksSettings := map[string]any{
		"auth": "noauth",
		"udp":  true,
	}
	if strings.TrimSpace(socksUser) != "" && strings.TrimSpace(socksPass) != "" {
		socksSettings["auth"] = "password"
		socksSettings["accounts"] = []map[string]any{
			{"user": socksUser, "pass": socksPass},
		}
	}

	outDoc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{
			{
				"tag":      "socks-in",
				"listen":   "127.0.0.1",
				"port":     socksPort,
				"protocol": "socks",
				"settings": socksSettings,
			},
		},
		"outbounds": rawObs,
		"routing":   routingOut,
	}
	// Sanitize burstObservatory & observatory (case-insensitive): strip pingConfig.connectivity (SSRF) and enforce public HTTPS probe URL!
	if bo, ok := getCIMap(doc, "burstObservatory"); ok {
		if pc, ok := getCIMap(bo, "pingConfig"); ok {
			deleteKeyCI(pc, "connectivity")
			dest := getCIString(pc, "destination")
			deleteKeyCI(pc, "destination")
			pc["destination"] = sanitizeObservatoryURL(dest)
		}
		outDoc["burstObservatory"] = bo
	}
	if ob, ok := getCIMap(doc, "observatory"); ok {
		pu := getCIString(ob, "probeURL")
		deleteKeyCI(ob, "probeURL")
		ob["probeURL"] = sanitizeObservatoryURL(pu)
		outDoc["observatory"] = ob
	}
	if pol, ok := getCIValue(doc, "policy"); ok && pol != nil {
		outDoc["policy"] = pol
	}
	if sanitizedDNS != nil {
		outDoc["dns"] = sanitizedDNS
	}
	return json.MarshalIndent(outDoc, "", "  ")
}

// buildXrayConfigFromOutboundMap builds an Xray-core config for a single-outbound JSON-imported profile
// whose RawURI is empty (e.g. bare VLESS/Trojan XHTTP JSON outbound).
func buildXrayConfigFromOutboundMap(p Profile, socksPort int, socksUser, socksPass string, tuning *packet.TuningConfig) ([]byte, error) {
	ob := p.Outbound
	typ := strings.ToLower(strings.TrimSpace(asJSONString(ob["type"])))
	host := strings.TrimSpace(firstNonEmpty(asJSONString(ob["server"]), p.Address))
	port := asJSONInt(ob["server_port"], p.Port)
	if port <= 0 {
		port = 443
	}
	if host == "" {
		return nil, errors.New("xray: outbound missing server host")
	}

	streamSettings := map[string]any{"network": "tcp", "security": "none"}
	if tlsMap, ok := ob["tls"].(map[string]any); ok {
		if enabled, _ := tlsMap["enabled"].(bool); enabled {
			sni := firstNonEmpty(strings.TrimSpace(asJSONString(tlsMap["server_name"])), host)
			fp := "chrome"
			if utlsMap, ok := tlsMap["utls"].(map[string]any); ok {
				if f := strings.TrimSpace(asJSONString(utlsMap["fingerprint"])); f != "" {
					fp = f
				}
			}
			if realMap, ok := tlsMap["reality"].(map[string]any); ok {
				if re, _ := realMap["enabled"].(bool); re {
					streamSettings["security"] = "reality"
					streamSettings["realitySettings"] = map[string]any{
						"serverName":  sni,
						"fingerprint": fp,
						"publicKey":   strings.TrimSpace(asJSONString(realMap["public_key"])),
						"shortId":     strings.TrimSpace(asJSONString(realMap["short_id"])),
					}
				}
			}
			if streamSettings["security"] == "none" {
				streamSettings["security"] = "tls"
				streamSettings["tlsSettings"] = map[string]any{
					"serverName":    sni,
					"fingerprint":   fp,
					"allowInsecure": false,
				}
			}
		}
	}
	if trMap, ok := ob["transport"].(map[string]any); ok {
		tt := strings.ToLower(strings.TrimSpace(asJSONString(trMap["type"])))
		if tt == "xhttp" || tt == "splithttp" {
			streamSettings["network"] = "xhttp"
			xh := map[string]any{
				"path": firstNonEmpty(strings.TrimSpace(asJSONString(trMap["path"])), "/"),
				"mode": firstNonEmpty(strings.TrimSpace(asJSONString(trMap["mode"])), "auto"),
			}
			if h := strings.TrimSpace(asJSONString(trMap["host"])); h != "" {
				xh["host"] = h
			}
			if extra, ok := trMap["extra"]; ok && extra != nil {
				xh["extra"] = extra
			}
			streamSettings["xhttpSettings"] = xh
		} else if tt == "grpc" {
			streamSettings["network"] = "grpc"
			streamSettings["grpcSettings"] = map[string]any{"serviceName": asJSONString(trMap["service_name"])}
		} else if tt == "ws" {
			streamSettings["network"] = "ws"
			streamSettings["wsSettings"] = map[string]any{"path": firstNonEmpty(asJSONString(trMap["path"]), "/")}
		}
	}
	sanitizeStreamSettingsSecurity(streamSettings, tuning)

	var proxyOb map[string]any
	switch typ {
	case "vless":
		uid := strings.TrimSpace(asJSONString(ob["uuid"]))
		if uid == "" {
			return nil, errors.New("xray: vless outbound missing uuid")
		}
		u := map[string]any{"id": uid, "encryption": firstNonEmpty(asJSONString(ob["encryption"]), "none")}
		if flow := strings.TrimSpace(asJSONString(ob["flow"])); flow != "" && streamSettings["network"] == "tcp" {
			u["flow"] = flow
		}
		proxyOb = map[string]any{
			"tag":      "proxy",
			"protocol": "vless",
			"settings": map[string]any{
				"vnext": []map[string]any{{"address": host, "port": port, "users": []map[string]any{u}}},
			},
			"streamSettings": streamSettings,
		}
	case "trojan":
		pass := strings.TrimSpace(asJSONString(ob["password"]))
		if pass == "" {
			return nil, errors.New("xray: trojan outbound missing password")
		}
		proxyOb = map[string]any{
			"tag":      "proxy",
			"protocol": "trojan",
			"settings": map[string]any{
				"servers": []map[string]any{{"address": host, "port": port, "password": pass}},
			},
			"streamSettings": streamSettings,
		}
	default:
		return nil, fmt.Errorf("xray: unsupported outbound type %q", typ)
	}

	socksSettings := map[string]any{"auth": "noauth", "udp": true}
	if strings.TrimSpace(socksUser) != "" && strings.TrimSpace(socksPass) != "" {
		socksSettings["auth"] = "password"
		socksSettings["accounts"] = []map[string]any{{"user": socksUser, "pass": socksPass}}
	}
	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{{
			"tag": "socks-in", "listen": "127.0.0.1", "port": socksPort, "protocol": "socks", "settings": socksSettings,
		}},
		"outbounds": []map[string]any{proxyOb, {"tag": "direct", "protocol": "freedom"}},
	}
	return json.MarshalIndent(doc, "", "  ")
}

type lockedBytesBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBytesBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() > 64*1024 {
		// Prevent unbounded memory growth from verbose child stderr
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *lockedBytesBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// XraySidecar manages a child xray.exe process feeding an authenticated local SOCKS5 port into sing-box.
type XraySidecar struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	port     int
	binPath  string
	user     string
	pass     string
	done     chan struct{}
	waitErr  error
	stopping bool
	stderr   lockedBytesBuffer
}

func randomSidecarCred() string {
	var b [16]byte
	_, _ = crand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func allocateLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// StartXraySidecar launches bundled xray.exe with per-launch random SOCKS5 auth and waits until ready.
func StartXraySidecar(p Profile) (*XraySidecar, error) {
	return StartXraySidecarWithTuning(p, nil)
}

// StartXraySidecarWithTuning launches bundled xray.exe applying active per-subscription / global TSPU 16KB tuning.
func StartXraySidecarWithTuning(p Profile, tuning *packet.TuningConfig) (*XraySidecar, error) {
	bin := FindXrayBinary()
	if bin == "" {
		return nil, errors.New("xray.exe не найден (переустановите VALTIS для поддержки XHTTP и ML-KEM-768)")
	}
	port, err := allocateLocalPort()
	if err != nil {
		return nil, fmt.Errorf("xray: allocate local port: %w", err)
	}
	user := "v-" + randomSidecarCred()[:12]
	pass := randomSidecarCred()
	cfgBytes, err := BuildXrayConfigJSONWithOptions(p, port, user, pass, tuning)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(bin, "run", "-c", "stdin:")
	cmd.Dir = filepath.Dir(bin)
	hideChildWindow(cmd)
	cmd.Stdin = bytes.NewReader(cfgBytes)

	doneCh := make(chan struct{})
	sc := &XraySidecar{cmd: cmd, port: port, binPath: bin, user: user, pass: pass, done: doneCh}
	cmd.Stdout = io.Discard
	cmd.Stderr = &sc.stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("xray start failed: %w", err)
	}
	go func() {
		werr := cmd.Wait()
		sc.mu.Lock()
		sc.waitErr = werr
		sc.mu.Unlock()
		close(doneCh)
	}()

	deadline := time.Now().Add(4 * time.Second)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for time.Now().Before(deadline) {
		select {
		case <-doneCh:
			errText := strings.TrimSpace(sc.stderr.String())
			if len(errText) > 260 {
				errText = errText[len(errText)-260:]
			}
			if errText != "" {
				return nil, fmt.Errorf("xray exited immediately: %s", errText)
			}
			return nil, errors.New("xray exited before opening local socks port")
		default:
		}
		conn, derr := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			return sc, nil
		}
		time.Sleep(50 * time.Millisecond)
	}

	sc.Stop()
	errText := strings.TrimSpace(sc.stderr.String())
	if len(errText) > 220 {
		errText = errText[len(errText)-220:]
	}
	if errText != "" {
		return nil, fmt.Errorf("xray failed to start: %s", errText)
	}
	return nil, errors.New("xray failed to open local socks port in time")
}

// Port returns the local 127.0.0.1 SOCKS5 port exposed by the running Xray sidecar.
func (s *XraySidecar) Port() int {
	if s == nil {
		return 0
	}
	return s.port
}

func (s *XraySidecar) BinaryPath() string {
	if s == nil {
		return ""
	}
	return s.binPath
}

func (s *XraySidecar) Username() string {
	if s == nil {
		return ""
	}
	return s.user
}

func (s *XraySidecar) Password() string {
	if s == nil {
		return ""
	}
	return s.pass
}

// PID returns the OS process ID of the running Xray sidecar (0 when stopped).
func (s *XraySidecar) PID() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil && s.cmd.Process != nil {
		return s.cmd.Process.Pid
	}
	return 0
}

// WatchExit monitors the child xray.exe process after startup and invokes onUnexpected
// if xray crashes or is killed externally (never fires on intentional Stop()).
func (s *XraySidecar) WatchExit(onUnexpected func(stderrText string)) {
	if s == nil || onUnexpected == nil {
		return
	}
	s.mu.Lock()
	ch := s.done
	s.mu.Unlock()
	if ch == nil {
		return
	}
	go func() {
		<-ch
		s.mu.Lock()
		intentional := s.stopping
		s.cmd = nil
		err := s.waitErr
		errText := strings.TrimSpace(s.stderr.String())
		s.mu.Unlock()
		if intentional {
			return
		}
		if len(errText) > 220 {
			errText = errText[len(errText)-220:]
		}
		if errText == "" && err != nil {
			errText = err.Error()
		}
		onUnexpected(errText)
	}()
}

// Stop terminates the child xray.exe process cleanly.
func (s *XraySidecar) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stopping = true
	cmd := s.cmd
	doneCh := s.done
	s.cmd = nil
	s.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-time.After(2 * time.Second):
			}
		} else {
			_ = cmd.Wait()
		}
	}
}

// ProbeXrayProfile measures true end-to-end latency through bundled Xray-core for XHTTP/ML-KEM-768 profiles.
func ProbeXrayProfile(ctx context.Context, p Profile, timeout time.Duration) (int, string, error) {
	return ProbeXrayProfileWithEndpoint(ctx, p, timeout, "")
}

// ProbeXrayProfileWithEndpoint measures end-to-end latency via bundled xray.exe across the full fallback chain
// (provider endpoint -> cloudflare -> gstatic -> 1.1.1.1/cdn-cgi/trace -> ipify) and rejects HTTP 4xx/5xx errors.
func ProbeXrayProfileWithEndpoint(ctx context.Context, p Profile, timeout time.Duration, providerEndpoint string) (int, string, error) {
	if timeout <= 0 {
		timeout = 3500 * time.Millisecond
	}
	sc, err := StartXraySidecar(p)
	if err != nil {
		return -1, "", err
	}
	defer sc.Stop()

	var auth *proxy.Auth
	if sc.Username() != "" && sc.Password() != "" {
		auth = &proxy.Auth{User: sc.Username(), Password: sc.Password()}
	}
	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", sc.Port()), auth, proxy.Direct)
	if err != nil {
		return -1, "", err
	}
	cd, ok := dialer.(proxy.ContextDialer)
	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
			if ok {
				return cd.DialContext(c, network, addr)
			}
			return dialer.Dial(network, addr)
		},
	}
	defer tr.CloseIdleConnections()

	endpoints := buildEndpointChain(providerEndpoint)

	probeClient := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var lastErr error
	for _, ep := range endpoints {
		if ctx.Err() != nil {
			return -1, "", ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, ep.url, nil)
		start := time.Now()
		resp, rerr := probeClient.Do(req)
		cancel()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("xray probe HTTP %d from %s", resp.StatusCode, ep.label)
			continue
		}
		ms := int(time.Since(start).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		return ms, ep.label, nil
	}
	if lastErr == nil {
		lastErr = errors.New("xray probe timeout")
	}
	return -1, "", lastErr
}
