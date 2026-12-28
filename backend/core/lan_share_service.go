package core

import (
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"strings"

	"valtis-next/backend/tunnel"
)

// LANShareInfo reports the host's private Wi-Fi/LAN IPv4 addresses, proxy ports, AllowLAN status,
// credentials, and a ready QR code for sharing VALTIS VPN with phones, consoles, or Smart TVs on the same Wi-Fi.
type LANShareInfo struct {
	LocalIP        string   `json:"localIp"`
	AllLANIPs      []string `json:"allLanIps"`
	AllowLAN       bool     `json:"allowLan"`
	HTTPPort       int      `json:"httpPort"`
	SOCKS5Port     int      `json:"socks5Port"`
	HTTPProxyURL   string   `json:"httpProxyUrl"`
	SOCKS5ProxyURL string   `json:"socks5ProxyUrl"`
	Username       string   `json:"username,omitempty"`
	Password       string   `json:"password,omitempty"`
	QRDataURL      string   `json:"qrDataUrl"`
	Mode           string   `json:"mode"`
}

func detectLANIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var preferred []string
	var fallback []string
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		nameLow := strings.ToLower(ifc.Name)
		if strings.Contains(nameLow, "valtis") || strings.Contains(nameLow, "wintun") ||
			strings.Contains(nameLow, "tun") || strings.Contains(nameLow, "vethernet") ||
			strings.Contains(nameLow, "wsl") || strings.Contains(nameLow, "docker") ||
			strings.Contains(nameLow, "tailscale") || strings.Contains(nameLow, "zerotier") {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			ipStr := ip4.String()
			if strings.HasPrefix(ipStr, "192.168.") || strings.HasPrefix(ipStr, "10.") {
				preferred = append(preferred, ipStr)
			} else if ip4.IsPrivate() {
				fallback = append(fallback, ipStr)
			}
		}
	}
	return append(preferred, fallback...)
}

// GetLANShareInfo gathers active LAN IPs, listening proxy ports, AllowLAN state, and a proxy QR code.
func (s *CoreService) GetLANShareInfo() LANShareInfo {
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	tEng := s.tunnelEng
	mixedPort := s.settings.MixedPort
	s.mu.Unlock()

	allowLAN := false
	httpPort := 20809
	socksPort := 20808
	mode := "mixed"
	if tEng != nil {
		cfg := tEng.Config()
		allowLAN = cfg.AllowLAN
		mode = string(cfg.Mode)
		if cfg.HTTPPort > 0 {
			httpPort = cfg.HTTPPort
		}
		if cfg.SOCKS5Port > 0 {
			socksPort = cfg.SOCKS5Port
		}
	} else if mixedPort > 0 {
		httpPort = mixedPort
		socksPort = mixedPort
	}

	ips := detectLANIPv4Addresses()
	primary := "127.0.0.1"
	if len(ips) > 0 {
		primary = ips[0]
	} else {
		ips = []string{}
	}

	httpURL := fmt.Sprintf("http://%s:%d", primary, httpPort)
	socksURL := fmt.Sprintf("socks5://%s:%d", primary, socksPort)
	var lanUser, lanPass string
	if tEng != nil {
		c := tEng.Config()
		if allowLAN && strings.TrimSpace(c.Username) != "" && strings.TrimSpace(c.Password) != "" {
			lanUser = strings.TrimSpace(c.Username)
			lanPass = c.Password
			creds := url.UserPassword(lanUser, lanPass).String()
			httpURL = fmt.Sprintf("http://%s@%s:%d", creds, primary, httpPort)
			socksURL = fmt.Sprintf("socks5://%s@%s:%d", creds, primary, socksPort)
		}
	}
	qrTarget := httpURL
	if mode == string(tunnel.ModeSOCKS5) {
		qrTarget = socksURL
	}
	qr, _ := GenerateQRDataURL(qrTarget)

	return LANShareInfo{
		LocalIP:        primary,
		AllLANIPs:      ips,
		AllowLAN:       allowLAN,
		HTTPPort:       httpPort,
		SOCKS5Port:     socksPort,
		HTTPProxyURL:   httpURL,
		SOCKS5ProxyURL: socksURL,
		Username:       lanUser,
		Password:       lanPass,
		QRDataURL:      qr,
		Mode:           mode,
	}
}

// SetAllowLANSharing toggles LAN sharing (0.0.0.0 bind on local HTTP/SOCKS5 listeners) with mandatory
// auto-generated proxy authentication (never opens an unauthenticated proxy to the Wi-Fi network).
func (s *CoreService) SetAllowLANSharing(enabled bool) (LANShareInfo, error) {
	s.mu.Lock()
	s.ensureTunnelEngineLocked()
	tEng := s.tunnelEng
	s.mu.Unlock()
	if tEng != nil {
		cfg := tEng.Config()
		cfg.AllowLAN = enabled
		if enabled && (strings.TrimSpace(cfg.Username) == "" || strings.TrimSpace(cfg.Password) == "") {
			var b [12]byte
			_, _ = crand.Read(b[:])
			cfg.Username = "valtis"
			cfg.Password = hex.EncodeToString(b[:])
		}
		if _, err := tEng.UpdateConfig(cfg); err != nil {
			return s.GetLANShareInfo(), err
		}
	}
	s.hotReloadIfConnected()
	return s.GetLANShareInfo(), nil
}
