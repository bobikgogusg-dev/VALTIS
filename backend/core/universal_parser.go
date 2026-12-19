package core

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"valtis-next/backend/hwid"
)

const valtisCryptPrefix = "valtis://crypt/"

// valtisCryptKey derives a stable 32-byte AES-GCM key for valtis://crypt/ subscription containers.
func valtisCryptKey() []byte {
	sum := sha256.Sum256([]byte("VALTIS-NEXT-SUBSCRIPTION-CRYPT-V1-OPEN-SOURCE"))
	return sum[:]
}

type encryptedSubPayload struct {
	URL      string `json:"url"`
	HWIDLock string `json:"hwid,omitempty"`
	Title    string `json:"title,omitempty"`
}

// EncryptSubscriptionLink wraps a subscription URL or URI payload into a valtis://crypt/... link
// with optional device HWID binding (compatible with Happ-style protected links).
func (s *CoreService) EncryptSubscriptionLink(rawURL, hwidLock, title string) (string, error) {
	return EncryptSubscriptionURI(rawURL, hwidLock, title)
}

// EncryptSubscriptionURI encodes a subscription URL into an authenticated AES-256-GCM valtis://crypt/... URI.
func EncryptSubscriptionURI(rawURL, hwidLock, title string) (string, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return "", errors.New("empty subscription url")
	}
	rawJSON, err := json.Marshal(encryptedSubPayload{
		URL:      u,
		HWIDLock: strings.TrimSpace(hwidLock),
		Title:    strings.TrimSpace(title),
	})
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(valtisCryptKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, rawJSON, nil)
	return valtisCryptPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptSubscriptionURI validates and unpacks a valtis://crypt/... URI, enforcing optional HWID binding.
func DecryptSubscriptionURI(uri string) (string, error) {
	trimmed := strings.TrimSpace(uri)
	if !strings.HasPrefix(strings.ToLower(trimmed), valtisCryptPrefix) {
		return "", errors.New("not a valtis://crypt URI")
	}
	enc := trimmed[len(valtisCryptPrefix):]
	if idx := strings.IndexAny(enc, "#?"); idx >= 0 {
		enc = enc[:idx]
	}
	blob, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(enc))
	if err != nil {
		return "", fmt.Errorf("valtis-crypt: invalid base64: %w", err)
	}
	block, err := aes.NewCipher(valtisCryptKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(blob) <= ns {
		return "", errors.New("valtis-crypt: truncated payload")
	}
	plain, err := gcm.Open(nil, blob[:ns], blob[ns:], nil)
	if err != nil {
		return "", errors.New("valtis-crypt: authentication failed (corrupted or tampered link)")
	}
	var payload encryptedSubPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return "", err
	}
	if payload.HWIDLock != "" {
		localHWID := strings.TrimSpace(hwid.Get().HWID)
		if !strings.EqualFold(localHWID, payload.HWIDLock) {
			return "", fmt.Errorf("подписка привязана к другому устройству (HWID mismatch)")
		}
	}
	return strings.TrimSpace(payload.URL), nil
}

// parseWireGuardURI parses wireguard:// and wg:// URIs (including AmneziaWG jc/jmin/jmax/s1/s2/h1..h4 parameters).
func parseWireGuardURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("wireguard: invalid uri: %w", err)
	}
	privKey := strings.TrimSpace(u.User.Username())
	host := strings.TrimSpace(u.Hostname())
	port := parsePortOr(u.Port(), 51820)
	if privKey == "" || host == "" {
		return Profile{}, errors.New("wireguard: missing private key or server endpoint")
	}
	q := u.Query()
	pubKey := strings.TrimSpace(q.Get("publickey"))
	if pubKey == "" {
		pubKey = strings.TrimSpace(q.Get("peer_public_key"))
	}
	if pubKey == "" {
		pubKey = strings.TrimSpace(q.Get("pbk"))
	}
	if pubKey == "" {
		return Profile{}, errors.New("wireguard: missing peer publickey")
	}
	localAddrs := splitCSV(q.Get("address"))
	if len(localAddrs) == 0 {
		localAddrs = []string{"10.0.0.2/32"}
	}
	mtu := parsePortOr(q.Get("mtu"), 1280)
	name := decodeFrag(u.Fragment, "WireGuard "+host)

	proto := "wireguard"
	peer := map[string]any{
		"address":     host,
		"port":        port,
		"public_key":  pubKey,
		"allowed_ips": []string{"0.0.0.0/0", "::/0"},
	}
	if psk := strings.TrimSpace(q.Get("presharedkey")); psk != "" {
		peer["pre_shared_key"] = psk
	}
	if res := splitCSV(q.Get("reserved")); len(res) == 3 {
		nums := make([]int, 0, 3)
		for _, r := range res {
			if n, err := strconv.Atoi(r); err == nil {
				nums = append(nums, n)
			}
		}
		if len(nums) == 3 {
			peer["reserved"] = nums
		}
	}
	ob := map[string]any{
		"type":        "wireguard",
		"address":     localAddrs,
		"private_key": privKey,
		"mtu":         mtu,
		"peers":       []map[string]any{peer},
	}

	// Detect AmneziaWG anti-DPI junk parameters (jc/jmin/jmax/s1/s2/h1..h4)
	if q.Get("jc") != "" || q.Get("jmin") != "" || q.Get("h1") != "" {
		proto = "amneziawg"
		if !strings.Contains(strings.ToLower(name), "amnezia") && !strings.Contains(strings.ToLower(name), "awg") {
			name = "AWG · " + name
		}
	}

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: proto,
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

// parseAmneziaVPNURI decodes AmneziaVPN `vpn://` links (base64url -> 4-byte length + zlib JSON config).
func parseAmneziaVPNURI(raw string) (Profile, error) {
	trimmed := strings.TrimSpace(raw)
	body := trimmed[len("vpn://"):]
	if idx := strings.Index(body, "#"); idx >= 0 {
		body = body[:idx]
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(body, "="))
	if err != nil {
		data, err = base64.StdEncoding.DecodeString(body)
		if err != nil {
			return Profile{}, fmt.Errorf("amnezia vpn:// invalid base64: %w", err)
		}
	}
	var jsonBytes []byte
	if len(data) > 4 {
		// Qt qCompress format: 4-byte big-endian uncompressed size + zlib stream
		_ = binary.BigEndian.Uint32(data[:4])
		if zr, zerr := zlib.NewReader(bytes.NewReader(data[4:])); zerr == nil {
			jsonBytes, _ = io.ReadAll(io.LimitReader(zr, 2*1024*1024))
			_ = zr.Close()
		}
	}
	if len(jsonBytes) == 0 {
		jsonBytes = data
	}

	var doc map[string]any
	if err := json.Unmarshal(jsonBytes, &doc); err != nil {
		return Profile{}, fmt.Errorf("amnezia vpn:// invalid json: %w", err)
	}
	host, _ := doc["hostName"].(string)
	desc, _ := doc["description"].(string)
	if desc == "" {
		desc = "AmneziaWG " + host
	}
	// Extract nested awg/wireguard last_config if present
	containers, _ := doc["containers"].([]any)
	for _, c := range containers {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"awg", "wireguard"} {
			if sub, ok := cm[key].(map[string]any); ok {
				if lc, ok := sub["last_config"].(string); ok && lc != "" {
					var inner map[string]any
					if json.Unmarshal([]byte(lc), &inner) == nil {
						epHost, _ := inner["hostName"].(string)
						if epHost == "" {
							epHost = host
						}
						epPort := 51820
						if pf, ok := inner["port"].(float64); ok && pf > 0 {
							epPort = int(pf)
						}
						priv, _ := inner["client_priv_key"].(string)
						pub, _ := inner["server_pub_key"].(string)
						ipAddr, _ := inner["client_ip"].(string)
						if ipAddr == "" {
							ipAddr = "10.8.1.2/32"
						} else if !strings.Contains(ipAddr, "/") {
							ipAddr += "/32"
						}
						if epHost != "" && priv != "" && pub != "" {
							return Profile{
								ID:       shortID(raw),
								Name:     desc,
								Protocol: "amneziawg",
								Address:  epHost,
								Port:     epPort,
								Country:  DetectCountry(desc),
								RawURI:   raw,
								Outbound: map[string]any{
									"type":        "wireguard",
									"address":     []string{ipAddr},
									"private_key": priv,
									"mtu":         1280,
									"peers": []map[string]any{
										{
											"address":     epHost,
											"port":        epPort,
											"public_key":  pub,
											"allowed_ips": []string{"0.0.0.0/0", "::/0"},
										},
									},
								},
							}, nil
						}
					}
				}
			}
		}
	}
	return Profile{}, errors.New("amnezia vpn:// does not contain a supported WireGuard/AmneziaWG container")
}

// isClashYAML checks whether raw subscription text is a Clash / Mihomo YAML profile.
func isClashYAML(raw string) bool {
	low := strings.ToLower(raw)
	return strings.Contains(low, "proxies:") && (strings.Contains(low, "server:") || strings.Contains(low, "type:"))
}

// parseClashYAMLSubscription parses standard Clash / Mihomo YAML subscriptions (VLESS, VMess, Trojan, SS, Hysteria2, TUIC, WireGuard).
func parseClashYAMLSubscription(raw string) ([]Profile, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("clash yaml parse: %w", err)
	}
	if len(doc.Proxies) == 0 {
		return nil, errors.New("clash yaml: no proxies found")
	}

	strOf := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok && v != nil {
				s := strings.TrimSpace(fmt.Sprintf("%v", v))
				if s != "" && s != "<nil>" {
					return s
				}
			}
		}
		return ""
	}
	intOf := func(m map[string]any, def int, keys ...string) int {
		for _, k := range keys {
			if v, ok := m[k]; ok && v != nil {
				switch n := v.(type) {
				case int:
					if n > 0 {
						return n
					}
				case int64:
					if n > 0 {
						return int(n)
					}
				case float64:
					if n > 0 {
						return int(n)
					}
				case string:
					if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && parsed > 0 {
						return parsed
					}
				}
			}
		}
		return def
	}

	out := make([]Profile, 0, len(doc.Proxies))
	for _, pm := range doc.Proxies {
		typ := strings.ToLower(strOf(pm, "type"))
		server := strOf(pm, "server")
		port := intOf(pm, 443, "port")
		name := strOf(pm, "name")
		if name == "" {
			name = strings.ToUpper(typ) + " " + server
		}
		if server == "" {
			continue
		}

		var ob map[string]any
		proto := typ
		switch typ {
		case "vless":
			uuidStr := strOf(pm, "uuid")
			if uuidStr == "" {
				continue
			}
			ob = map[string]any{
				"type":        "vless",
				"server":      server,
				"server_port": port,
				"uuid":        uuidStr,
			}
			if flow := strOf(pm, "flow"); flow != "" {
				ob["flow"] = flow
			}
			sni := strOf(pm, "servername", "sni")
			if sni == "" {
				sni = server
			}
			tlsObj := map[string]any{"enabled": true, "server_name": sni}
			if fp := strOf(pm, "client-fingerprint", "fp"); fp != "" {
				tlsObj["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
			}
			if ro, ok := pm["reality-opts"].(map[string]any); ok {
				tlsObj["reality"] = map[string]any{
					"enabled":    true,
					"public_key": strOf(ro, "public-key"),
					"short_id":   strOf(ro, "short-id"),
				}
			}
			if strings.EqualFold(strOf(pm, "tls"), "true") || pm["reality-opts"] != nil {
				ob["tls"] = tlsObj
			}
		case "vmess":
			uuidStr := strOf(pm, "uuid")
			if uuidStr == "" {
				continue
			}
			ob = map[string]any{
				"type":        "vmess",
				"server":      server,
				"server_port": port,
				"uuid":        uuidStr,
				"security":    "auto",
			}
		case "trojan":
			pass := strOf(pm, "password")
			if pass == "" {
				continue
			}
			sni := strOf(pm, "sni", "servername")
			if sni == "" {
				sni = server
			}
			ob = map[string]any{
				"type":        "trojan",
				"server":      server,
				"server_port": port,
				"password":    pass,
				"tls":         map[string]any{"enabled": true, "server_name": sni},
			}
		case "ss", "shadowsocks":
			proto = "shadowsocks"
			method := strOf(pm, "cipher", "method")
			pass := strOf(pm, "password")
			if method == "" || pass == "" {
				continue
			}
			ob = map[string]any{
				"type":        "shadowsocks",
				"server":      server,
				"server_port": port,
				"method":      method,
				"password":    pass,
			}
		case "hysteria2", "hy2":
			proto = "hysteria2"
			pass := strOf(pm, "password", "auth")
			if pass == "" {
				continue
			}
			sni := strOf(pm, "sni")
			if sni == "" {
				sni = server
			}
			ob = map[string]any{
				"type":        "hysteria2",
				"server":      server,
				"server_port": port,
				"password":    pass,
				"tls":         map[string]any{"enabled": true, "server_name": sni},
			}
		case "tuic":
			ob = map[string]any{
				"type":        "tuic",
				"server":      server,
				"server_port": port,
				"uuid":        strOf(pm, "uuid"),
				"password":    strOf(pm, "password"),
				"tls":         map[string]any{"enabled": true, "server_name": strOf(pm, "sni")},
			}
		case "wireguard":
			addr := strOf(pm, "ip")
			if addr == "" {
				addr = "10.0.0.2/32"
			} else if !strings.Contains(addr, "/") {
				addr += "/32"
			}
			ob = map[string]any{
				"type":        "wireguard",
				"address":     []string{addr},
				"private_key": strOf(pm, "private-key"),
				"mtu":         intOf(pm, 1280, "mtu"),
				"peers": []map[string]any{
					{
						"address":     server,
						"port":        port,
						"public_key":  strOf(pm, "public-key"),
						"allowed_ips": []string{"0.0.0.0/0", "::/0"},
					},
				},
			}
		default:
			continue
		}

		rawMarker := fmt.Sprintf("clash://%s@%s:%d#%s", proto, server, port, url.QueryEscape(name))
		out = append(out, Profile{
			ID:       shortID(rawMarker),
			Name:     name,
			Protocol: proto,
			Address:  server,
			Port:     port,
			Country:  DetectCountry(name),
			RawURI:   rawMarker,
			Outbound: ob,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("clash yaml: no supported proxies converted")
	}
	return out, nil
}
