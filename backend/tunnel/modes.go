package tunnel

import (
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
)

// TunnelMode enumerates all 6 supported VALTIS_NEXT tunnel delivery modes.
type TunnelMode string

const (
	ModeTUN         TunnelMode = "tun"
	ModeTProxy      TunnelMode = "tproxy"
	ModeSOCKS5      TunnelMode = "socks5"
	ModeHTTP        TunnelMode = "http"
	ModeSystemProxy TunnelMode = "system_proxy"
	ModeMixed       TunnelMode = "mixed"
)

// KillSwitchSupportLevel documents how strictly Kill Switch protects traffic in a mode.
type KillSwitchSupportLevel string

const (
	KillSwitchFull    KillSwitchSupportLevel = "full"
	KillSwitchPartial KillSwitchSupportLevel = "partial"
	KillSwitchNone    KillSwitchSupportLevel = "none"
)

// ModeInfo describes a tunnel mode for UI rendering and safety warnings.
type ModeInfo struct {
	ID                TunnelMode             `json:"id"`
	Name              string                 `json:"name"`
	ShortLabel        string                 `json:"shortLabel"`
	Description       string                 `json:"description"`
	RequiresAdmin     bool                   `json:"requiresAdmin"`
	KillSwitchSupport KillSwitchSupportLevel `json:"killSwitchSupport"`
	Warning           string                 `json:"warning,omitempty"`
}

// AllModes returns canonical metadata for all 6 supported tunnel modes.
func AllModes() []ModeInfo {
	return []ModeInfo{
		{
			ID:                ModeTUN,
			Name:              "TUN (виртуальный интерфейс)",
			ShortLabel:        "TUN",
			Description:       "Весь трафик системы (TCP + UDP + ICMP) через виртуальный сетевой адаптер. Полная поддержка WFP Kill Switch и Split Tunneling.",
			RequiresAdmin:     true,
			KillSwitchSupport: KillSwitchFull,
		},
		{
			ID:                ModeTProxy,
			Name:              "TProxy (Linux / локальный mixed на Windows)",
			ShortLabel:        "TProxy",
			Description:       "На Linux: прозрачный перехват TCP/UDP через iptables/nftables. На Windows: локальный mixed-порт без перехвата ОС (для всей ОС выберите TUN).",
			RequiresAdmin:     false,
			KillSwitchSupport: KillSwitchPartial,
			Warning:           "На Windows TProxy НЕ перехватывает системный трафик автоматически (только приложения, направленные на порт TProxy). Для полной защиты ОС используйте TUN.",
		},
		{
			ID:                ModeSOCKS5,
			Name:              "SOCKS5 прокси (без TUN)",
			ShortLabel:        "SOCKS5",
			Description:       "Локальный SOCKS5-сервер (TCP + UDP Associate) для Telegram, браузеров и отдельных приложений без виртуального адаптера. Права администратора не требуются.",
			RequiresAdmin:     false,
			KillSwitchSupport: KillSwitchNone,
			Warning:           "Kill Switch НЕ работает в режиме SOCKS5: приложения без прокси ходят напрямую.",
		},
		{
			ID:                ModeHTTP,
			Name:              "HTTP / HTTPS прокси (без TUN)",
			ShortLabel:        "HTTP",
			Description:       "Локальный HTTP CONNECT прокси для браузеров, curl, IDE и терминала без виртуального адаптера. Права администратора не требуются.",
			RequiresAdmin:     false,
			KillSwitchSupport: KillSwitchNone,
			Warning:           "Kill Switch НЕ работает в режиме HTTP: UDP-трафик и приложения без прокси не защищены.",
		},
		{
			ID:                ModeSystemProxy,
			Name:              "Обычный системный прокси ОС (без TUN)",
			ShortLabel:        "SysProxy",
			Description:       "Работает как обычный прокси без TUN-адаптера и без прав админа: автоматически прописывает локальный HTTP-прокси в ОС (Chrome, Edge, Яндекс, системные программы) и чисто возвращает настройки при отключении.",
			RequiresAdmin:     false,
			KillSwitchSupport: KillSwitchNone,
			Warning:           "Kill Switch НЕ работает в режиме System Proxy: часть программ игнорирует системный прокси ОС.",
		},
		{
			ID:                ModeMixed,
			Name:              "Mixed (комбинированный: Обычный прокси / TUN + порты)",
			ShortLabel:        "Mixed",
			Description:       "Гибкий запуск любых нужных входов одновременно: Обычный прокси без TUN (SysProxy + SOCKS5 + HTTP), только локальные порты, или Гибрид (TUN + SOCKS5 + HTTP).",
			RequiresAdmin:     false,
			KillSwitchSupport: KillSwitchFull,
		},
	}
}

// AllModeIDs returns all 6 valid TunnelMode identifiers.
func AllModeIDs() []TunnelMode {
	return []TunnelMode{ModeTUN, ModeTProxy, ModeSOCKS5, ModeHTTP, ModeSystemProxy, ModeMixed}
}

// ParseMode validates and normalizes a string into a TunnelMode (accepting legacy "proxy" -> "system_proxy").
func ParseMode(raw string) (TunnelMode, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "tun":
		return ModeTUN, nil
	case "tproxy":
		return ModeTProxy, nil
	case "socks5", "socks":
		return ModeSOCKS5, nil
	case "http", "https":
		return ModeHTTP, nil
	case "system_proxy", "sysproxy", "proxy":
		return ModeSystemProxy, nil
	case "mixed":
		return ModeMixed, nil
	default:
		return "", fmt.Errorf("tunnel: unsupported mode %q", raw)
	}
}

// IsValidMode checks whether m is one of the 6 supported tunnel modes.
func IsValidMode(m TunnelMode) bool {
	_, err := ParseMode(string(m))
	return err == nil
}

// MixedOptions controls which inbounds run concurrently in ModeMixed.
type MixedOptions struct {
	EnableTUN         bool `json:"enableTun"`
	EnableSOCKS5      bool `json:"enableSocks5"`
	EnableHTTP        bool `json:"enableHttp"`
	EnableSystemProxy bool `json:"enableSystemProxy"`
}

// TunnelConfig holds persistent user/provider tunnel configuration.
type TunnelConfig struct {
	Mode         TunnelMode            `json:"mode"`
	SOCKS5Port   int                   `json:"socks5Port"`
	HTTPPort     int                   `json:"httpPort"`
	TProxyPort   int                   `json:"tproxyPort"`
	BindAddr     string                `json:"bindAddr"`
	AllowLAN     bool                  `json:"allowLan"`
	Username     string                `json:"username,omitempty"`
	Password     string                `json:"password,omitempty"`
	MTU          int                   `json:"mtu"`
	TUNStack     string                `json:"tunStack,omitempty"`    // "mixed" (default/auto) | "gvisor" | "system"
	StrictRoute  *bool                 `json:"strictRoute,omitempty"` // default true (Happ-style strict TUN routing)
	AutoRoute    *bool                 `json:"autoRoute,omitempty"`   // default true (auto OS route table for TUN)
	Mixed        MixedOptions          `json:"mixed"`
	ProfileModes map[string]TunnelMode `json:"profileModes,omitempty"`
}

// DefaultConfig returns safe defaults (TUN primary, localhost-only bind, standard ports).
func DefaultConfig() TunnelConfig {
	defStrict := true
	defAuto := true
	return TunnelConfig{
		Mode:        ModeTUN,
		SOCKS5Port:  1080,
		HTTPPort:    8080,
		TProxyPort:  1081,
		BindAddr:    "127.0.0.1",
		AllowLAN:    false,
		MTU:         1420,
		TUNStack:    "mixed",
		StrictRoute: &defStrict,
		AutoRoute:   &defAuto,
		Mixed: MixedOptions{
			EnableTUN:         true,
			EnableSOCKS5:      true,
			EnableHTTP:        true,
			EnableSystemProxy: false,
		},
		ProfileModes: map[string]TunnelMode{},
	}
}

// NormalizeAndValidate fills safe defaults and rejects broken ports or empty Mixed selection.
func (c *TunnelConfig) NormalizeAndValidate() error {
	if c.Mode == "" {
		c.Mode = ModeTUN
	}
	parsed, err := ParseMode(string(c.Mode))
	if err != nil {
		return err
	}
	c.Mode = parsed

	if c.SOCKS5Port == 0 {
		c.SOCKS5Port = 1080
	}
	if c.HTTPPort == 0 {
		c.HTTPPort = 8080
	}
	if c.TProxyPort == 0 {
		c.TProxyPort = 1081
	}
	if c.SOCKS5Port < 1 || c.SOCKS5Port > 65535 {
		return fmt.Errorf("tunnel: invalid socks5Port %d", c.SOCKS5Port)
	}
	if c.HTTPPort < 1 || c.HTTPPort > 65535 {
		return fmt.Errorf("tunnel: invalid httpPort %d", c.HTTPPort)
	}
	if c.TProxyPort < 1 || c.TProxyPort > 65535 {
		return fmt.Errorf("tunnel: invalid tproxyPort %d", c.TProxyPort)
	}
	if c.AllowLAN {
		c.BindAddr = "0.0.0.0"
	} else {
		bindTrim := strings.TrimSpace(c.BindAddr)
		if bindTrim == "" || bindTrim == "0.0.0.0" || bindTrim == "::" {
			c.BindAddr = "127.0.0.1"
		} else {
			c.BindAddr = bindTrim
		}
	}
	// Validate BindAddr is a strict IP literal (sing-box rejects hostnames like "localhost" in listen)
	bind := strings.TrimSpace(c.BindAddr)
	if ip := net.ParseIP(bind); ip == nil {
		return fmt.Errorf("tunnel: invalid bindAddr %q (must be a valid IPv4 or IPv6 address)", bind)
	}
	isLoopback := bind == "127.0.0.1" || bind == "::1"
	if (c.AllowLAN || !isLoopback) && (strings.TrimSpace(c.Username) == "" || strings.TrimSpace(c.Password) == "") {
		return errors.New("tunnel: LAN / non-loopback proxy listener requires both username and password")
	}
	if c.MTU == 0 {
		c.MTU = 1420
	}
	if c.MTU < 576 || c.MTU > 9000 {
		return fmt.Errorf("tunnel: mtu %d out of range [576..9000]", c.MTU)
	}
	switch strings.ToLower(strings.TrimSpace(c.TUNStack)) {
	case "mixed", "gvisor", "system":
		c.TUNStack = strings.ToLower(strings.TrimSpace(c.TUNStack))
	default:
		c.TUNStack = "mixed"
	}
	if c.StrictRoute == nil {
		v := true
		c.StrictRoute = &v
	}
	if c.AutoRoute == nil {
		v := true
		c.AutoRoute = &v
	}
	if c.ProfileModes == nil {
		c.ProfileModes = map[string]TunnelMode{}
	}
	if c.Mode == ModeMixed {
		if !c.Mixed.EnableTUN && !c.Mixed.EnableSOCKS5 && !c.Mixed.EnableHTTP && !c.Mixed.EnableSystemProxy {
			return errors.New("tunnel: mixed mode requires at least one enabled inbound")
		}
		if c.Mixed.EnableSOCKS5 && (c.Mixed.EnableHTTP || c.Mixed.EnableSystemProxy) && c.SOCKS5Port == c.HTTPPort {
			return fmt.Errorf("tunnel: mixed mode port collision (socks5Port == httpPort == %d)", c.SOCKS5Port)
		}
	}
	return nil
}

// EffectiveListenAddr returns "0.0.0.0" when AllowLAN is enabled, else BindAddr (default 127.0.0.1).
func (c TunnelConfig) EffectiveListenAddr() string {
	if c.AllowLAN {
		return "0.0.0.0"
	}
	if strings.TrimSpace(c.BindAddr) == "" {
		return "127.0.0.1"
	}
	return strings.TrimSpace(c.BindAddr)
}

// UsesTUN returns true if the active configuration creates a TUN adapter.
func (c TunnelConfig) UsesTUN() bool {
	return c.Mode == ModeTUN || (c.Mode == ModeMixed && c.Mixed.EnableTUN)
}

// UsesSystemProxy returns true if the active configuration modifies OS System Proxy (WinINET).
func (c TunnelConfig) UsesSystemProxy() bool {
	return c.Mode == ModeSystemProxy || (c.Mode == ModeMixed && c.Mixed.EnableSystemProxy)
}

// SysProxyPort returns the loopback HTTP port pointed to by OS System Proxy.
// When LAN sharing is enabled (0.0.0.0 with mandatory auth), allocates a dedicated unauthenticated
// loopback-only port so local browsers/OS apps never receive HTTP 407 Proxy Authentication Required.
func (c TunnelConfig) SysProxyPort() int {
	if c.UsesSystemProxy() && c.AllowLAN && strings.TrimSpace(c.Username) != "" {
		cand := c.HTTPPort + 10
		if cand > 49150 {
			cand = c.HTTPPort - 10
		}
		if cand == c.SOCKS5Port || cand == c.HTTPPort || cand < 1024 {
			cand = 20819
		}
		if cand == c.SOCKS5Port || cand == c.HTTPPort {
			cand = 20829
		}
		return cand
	}
	return c.HTTPPort
}

// KillSwitchSupport computes the honest kill-switch protection level of this config.
func (c TunnelConfig) KillSwitchSupport() KillSwitchSupportLevel {
	switch c.Mode {
	case ModeTUN:
		return KillSwitchFull
	case ModeTProxy:
		if runtime.GOOS == "linux" {
			return KillSwitchPartial
		}
		return KillSwitchNone
	case ModeMixed:
		if c.Mixed.EnableTUN {
			return KillSwitchFull
		}
		return KillSwitchNone
	default:
		return KillSwitchNone
	}
}

// ProviderPolicy restricts selectable tunnel modes via signed Provider Remote Config (Invariant #20).
type ProviderPolicy struct {
	AllowedModes []TunnelMode `json:"allowedModes,omitempty"`
	DefaultMode  TunnelMode   `json:"defaultMode,omitempty"`
	Locked       bool         `json:"locked,omitempty"`
	DenyAll      bool         `json:"denyAll,omitempty"`
}

// IsAllowed returns true if mode is allowed under the active provider policy.
func (p ProviderPolicy) IsAllowed(mode TunnelMode) bool {
	if p.DenyAll {
		return false
	}
	if len(p.AllowedModes) == 0 {
		return true
	}
	for _, m := range p.AllowedModes {
		if m == mode {
			return true
		}
	}
	return false
}

// TunnelStatus is the live snapshot exposed to React via Wails bindings.
type TunnelStatus struct {
	Active              bool                   `json:"active"`
	ActiveMode          TunnelMode             `json:"activeMode"`
	Config              TunnelConfig           `json:"config"`
	EffectiveListenAddr string                 `json:"effectiveListenAddr"`
	ActivePorts         map[string]int         `json:"activePorts"`
	KillSwitchSupport   KillSwitchSupportLevel `json:"killSwitchSupport"`
	KillSwitchActive    bool                   `json:"killSwitchActive"`
	KillSwitchWarning   string                 `json:"killSwitchWarning,omitempty"`
	SystemProxyApplied  bool                   `json:"systemProxyApplied"`
	SystemProxyAddress  string                 `json:"systemProxyAddress,omitempty"`
	ConflictKind        string                 `json:"conflictKind,omitempty"` // "" | "port" | "tun" | "provider"
	ConflictPortLabel   string                 `json:"conflictPortLabel,omitempty"`
	ConflictMessage     string                 `json:"conflictMessage,omitempty"`
	SuggestedPort       int                    `json:"suggestedPort,omitempty"`
	SuggestedMode       TunnelMode             `json:"suggestedMode,omitempty"`
	AllowedModes        []TunnelMode           `json:"allowedModes"`
	ProviderLocked      bool                   `json:"providerLocked"`
	Modes               []ModeInfo             `json:"modes"`
}
