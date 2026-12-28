package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport"
	"github.com/sagernet/sing-box/dns/transport/fakeip"
	"github.com/sagernet/sing-box/dns/transport/hosts"
	"github.com/sagernet/sing-box/dns/transport/local"
	sblog "github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/anytls"
	"github.com/sagernet/sing-box/protocol/block"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/http"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/mixed"
	"github.com/sagernet/sing-box/protocol/redirect"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/tun"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
	"github.com/sagernet/sing-box/protocol/wireguard"
	sjson "github.com/sagernet/sing/common/json"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/netselect"
	"valtis-next/backend/packet"
	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/routing"
)

// BuildCoreContext constructs a clean client-only sing-box context with the unified VALTIS-Aegis CustomOutbound
// plus standard interoperable protocols (VLESS, AnyTLS, VMess, Trojan, Shadowsocks, Hysteria2, TUIC, WireGuard).
func BuildCoreContext(ctx context.Context) context.Context {
	inReg := inbound.NewRegistry()
	mixed.RegisterInbound(inReg)
	socks.RegisterInbound(inReg)
	http.RegisterInbound(inReg)
	redirect.RegisterTProxy(inReg)
	tun.RegisterInbound(inReg)

	outReg := outbound.NewRegistry()
	direct.RegisterOutbound(outReg)
	block.RegisterOutbound(outReg)
	vless.RegisterOutbound(outReg)
	anytls.RegisterOutbound(outReg)
	vmess.RegisterOutbound(outReg)
	trojan.RegisterOutbound(outReg)
	shadowsocks.RegisterOutbound(outReg)
	hysteria2.RegisterOutbound(outReg)
	tuic.RegisterOutbound(outReg)
	socks.RegisterOutbound(outReg)
	http.RegisterOutbound(outReg)
	// Unified VALTIS-Aegis adaptive outbound + verified provider plugin protocols
	aegis.RegisterOutbound(outReg)
	ActiveCustomRegistry().RegisterWithSingBox(outReg)

	epReg := endpoint.NewRegistry()
	wireguard.RegisterEndpoint(epReg)

	dnsReg := dns.NewTransportRegistry()
	transport.RegisterUDP(dnsReg)
	transport.RegisterTCP(dnsReg)
	transport.RegisterTLS(dnsReg)
	transport.RegisterHTTPS(dnsReg)
	local.RegisterTransport(dnsReg)
	hosts.RegisterTransport(dnsReg)
	fakeip.RegisterTransport(dnsReg)

	svcReg := service.NewRegistry()
	certReg := certificate.NewRegistry()

	return box.Context(ctx, inReg, outReg, epReg, dnsReg, svcReg, certReg)
}

// RuntimeConfig defines the input needed to assemble a complete sing-box JSON configuration.
type RuntimeConfig struct {
	Profile       Profile              `json:"profile"`
	Mode          string               `json:"mode"`          // "tun" | "tproxy" | "socks5" | "http" | "system_proxy" | "mixed" | "proxy"
	MixedPort     int                  `json:"mixedPort"`     // default 2080
	Inbounds      []map[string]any     `json:"inbounds,omitempty"`
	RuleSet       routing.RuleSet      `json:"ruleSet"`
	RoutingEngine *routing.Engine      `json:"-"`
	KillSwitch    bool                 `json:"killSwitch"`
	ProtocolMode  string               `json:"protocolMode"`  // "native" | "compat"
	DNSMode       string               `json:"dnsMode"`       // "doh" | "default" | "fakedns" | "custom"
	CustomDNS     string               `json:"customDns"`
	DNSConfig     *dnsconfig.Config    `json:"dnsConfig,omitempty"`
	SplitMode            string                         `json:"splitMode"` // "off" | "on" | "bypass"
	SplitProcs           []string                       `json:"splitProcs"`
	PacketTuning         *packet.TuningConfig           `json:"packetTuning,omitempty"`
	XrayBypassHost       string                         `json:"xrayBypassHost,omitempty"`
	XrayBypassHosts        []string                       `json:"xrayBypassHosts,omitempty"`
	XrayBinaryPath         string                         `json:"xrayBinaryPath,omitempty"`
	ChainEntryOutbound     map[string]any                 `json:"chainEntryOutbound,omitempty"`
	ChainEntryPacketTuning *packet.TuningConfig           `json:"chainEntryPacketTuning,omitempty"`
	SRSCacheDir            string                         `json:"srsCacheDir,omitempty"`
	ServiceToggles       *routing.ServiceRoutingToggles `json:"serviceToggles,omitempty"`
	CustomRuleSets       []routing.CustomRuleSet        `json:"customRuleSets,omitempty"`
	ActiveRoutingProfile routing.ProfileID              `json:"activeRoutingProfile,omitempty"`
	BlockWebRTCSTUN      bool                           `json:"blockWebRtcStun,omitempty"`
	BlockIPv6            bool                           `json:"blockIpv6,omitempty"`
	AllowLAN             bool                           `json:"allowLan,omitempty"`
	HideServerIP         bool                           `json:"hideServerIp,omitempty"`
	PreviewOnly          bool                           `json:"previewOnly,omitempty"`
}

// BuildSingBoxJSON builds a validated sing-box 1.14 configuration JSON from a Profile and RuntimeConfig.
func BuildSingBoxJSON(cfg RuntimeConfig) ([]byte, error) {
	if cfg.Profile.Outbound == nil {
		return nil, fmt.Errorf("core: profile %q has nil outbound", cfg.Profile.Name)
	}
	port := cfg.MixedPort
	if port <= 0 {
		port = 2080
	}

	var inbounds []map[string]any
	if len(cfg.Inbounds) > 0 {
		inbounds = make([]map[string]any, 0, len(cfg.Inbounds))
		for _, in := range cfg.Inbounds {
			inbounds = append(inbounds, cloneMap(in))
		}
	} else {
		inbounds = []map[string]any{
			{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": port,
			},
		}
		if cfg.Mode == "tun" {
			tunMTU := 1380
			if cfg.PacketTuning != nil && cfg.PacketTuning.MTU >= packet.MinMTU && cfg.PacketTuning.MTU <= packet.MaxMTU {
				tunMTU = cfg.PacketTuning.MTU
			}
			// LTE/5G cellular uplinks carry extra GTP/IPv6 encapsulation; clamp TUN MTU to <= 1360 to prevent stalls.
			if nt := netselect.DetectNetworkType(); (nt == netselect.NetworkLTE || nt == netselect.Network5G) && tunMTU > 1360 {
				tunMTU = 1360
			}
			inbounds = append(inbounds, map[string]any{
				"type":           "tun",
				"tag":            "tun-in",
				"interface_name": "valtis-tun0",
				"address":        []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"mtu":            tunMTU,
				"auto_route":     true,
				"strict_route":   true,
				"stack":          "mixed",
			})
		}
	}

	// Apply LTE-safe MTU clamping on mobile/cellular uplinks even when tunnel.Engine or JSON generated inbounds.
	if nt := netselect.DetectNetworkType(); nt == netselect.NetworkLTE || nt == netselect.Network5G {
		for i := range inbounds {
			if typ, _ := inbounds[i]["type"].(string); strings.EqualFold(typ, "tun") {
				if mtu, ok := extractNumericInt(inbounds[i]["mtu"]); ok && mtu > 1360 {
					inbounds[i]["mtu"] = 1360
				}
			}
		}
	}

	proxyOb := cloneMap(cfg.Profile.Outbound)
	if cfg.PacketTuning != nil {
		proxyOb = cfg.PacketTuning.ApplyToOutbound(proxyOb)
	}
	proxyOb["tag"] = "proxy"

	var endpoints []map[string]any
	var outbounds []map[string]any

	// Multi-Hop / Proxy Chain: emit optional entry hop ("hop-entry") and route proxy outbound via detour.
	if cfg.ChainEntryOutbound != nil {
		if obType, _ := proxyOb["type"].(string); strings.EqualFold(obType, "valtis-aegis") {
			return nil, fmt.Errorf("Multi-Hop detour is not supported directly on native valtis-aegis outbound; use compat VLESS/Vision/AnyTLS exit")
		}
		entryOb := cloneMap(cfg.ChainEntryOutbound)
		if cfg.ChainEntryPacketTuning != nil {
			entryOb = cfg.ChainEntryPacketTuning.ApplyToOutbound(entryOb)
		} else if cfg.PacketTuning != nil {
			entryOb = cfg.PacketTuning.ApplyToOutbound(entryOb)
		}
		entryOb["tag"] = "hop-entry"
		delete(entryOb, "detour")
		proxyOb["detour"] = "hop-entry"
		if et, _ := entryOb["type"].(string); strings.EqualFold(et, "wireguard") {
			endpoints = append(endpoints, normalizeWireGuardEndpoint(entryOb, "hop-entry"))
		} else {
			outbounds = append(outbounds, entryOb)
		}
	}

	if obType, _ := proxyOb["type"].(string); strings.EqualFold(obType, "wireguard") {
		endpoints = append(endpoints, normalizeWireGuardEndpoint(proxyOb, "proxy"))
		outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
	} else {
		outbounds = append([]map[string]any{proxyOb}, outbounds...)
		outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
	}

	rs := cfg.RuleSet
	if len(rs.Rules) == 0 && rs.Default == "" {
		rs = routing.DefaultRuleSet()
	}
	for _, proc := range cfg.SplitProcs {
		if proc != "" {
			rs.Rules = append(rs.Rules, routing.Rule{
				Type:   routing.RuleProcess,
				Value:  proc,
				Action: routing.ActionDirect,
			})
		}
	}
	_ = rs.Normalize()

	// Export rules via Smart Routing Engine when present (offline-expanded geosite/geoip),
	// otherwise fall back to RuleSet.ExportSingBoxRules.
	splitProcRules := func(procs []string, outbound string) []map[string]any {
		var paths, names []string
		for _, p := range procs {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if strings.ContainsAny(p, `/\`) {
				paths = append(paths, p)
			} else {
				names = append(names, p)
			}
		}
		var out []map[string]any
		if len(paths) > 0 {
			out = append(out, map[string]any{"process_path": paths, "outbound": outbound})
		}
		if len(names) > 0 {
			out = append(out, map[string]any{"process_name": names, "outbound": outbound})
		}
		return out
	}

	var cleanRules []map[string]any
	var splitBypassRules []map[string]any
	finalOb := "proxy"
	if cfg.RoutingEngine != nil {
		cleanRules, finalOb = cfg.RoutingEngine.ExportSingBoxRules("proxy")
		if cfg.SplitMode == "on" {
			// Mode "on": ONLY listed processes route through proxy, everything else direct (even if list is empty!).
			// H1 fix: VALTIS's own autopilot wave probe requests MUST still exit via "proxy" so they never escape to ISP!
			procRules := []map[string]any{
				{"action": "sniff"},
				{"protocol": "dns", "action": "hijack-dns"},
				{"ip_is_private": true, "outbound": "direct"},
				{
					"process_name": []string{"ValtisNext.exe", "ValtisNext", "valtis-cli.exe", "valtis-cli"},
					"domain":       []string{"speed.cloudflare.com", "cp.cloudflare.com", "www.gstatic.com"},
					"outbound":     "proxy",
				},
			}
			if len(cfg.SplitProcs) > 0 {
				procRules = append(procRules, splitProcRules(cfg.SplitProcs, "proxy")...)
			}
			cleanRules = procRules
			finalOb = "direct"
		} else if (cfg.SplitMode == "bypass" || cfg.SplitMode == "") && len(cfg.SplitProcs) > 0 {
			// Split Tunneling bypass rules MUST sit BEFORE SRS/geosite rules so bypassed apps (e.g. Telegram/Discord) actually go direct!
			splitBypassRules = splitProcRules(cfg.SplitProcs, "direct")
		}
	} else {
		rawRules := rs.ExportSingBoxRules("proxy")
		cleanRules = make([]map[string]any, 0, len(rawRules))
		for _, r := range rawRules {
			if _, hasRuleSet := r["rule_set"]; hasRuleSet {
				continue
			}
			cleanRules = append(cleanRules, r)
		}
		if cfg.SplitMode == "on" {
			cleanRules = append([]map[string]any{
				{"action": "sniff"},
				{"protocol": "dns", "action": "hijack-dns"},
				{"ip_is_private": true, "outbound": "direct"},
			}, splitProcRules(cfg.SplitProcs, "proxy")...)
			finalOb = "direct"
		} else {
			if cfg.SplitMode == "bypass" && len(cfg.SplitProcs) > 0 {
				splitBypassRules = splitProcRules(cfg.SplitProcs, "direct")
			}
			if rs.Default == routing.ActionDirect {
				finalOb = "direct"
			}
		}
	}

	// Apply real sing-box binary .srs Rule-Sets (or curated domain fallback) for 1-click Service Toggles
	// Skip SRS rules in SplitMode "on", ProfileGlobal, or ProfileCustom (user rules win).
	var srsRuleSets []map[string]any
	actProf := cfg.ActiveRoutingProfile
	if actProf == "" && cfg.RoutingEngine != nil {
		actProf = cfg.RoutingEngine.ActiveProfileID()
	}
	if cfg.ServiceToggles != nil && cfg.SplitMode != "on" && actProf != routing.ProfileGlobal && actProf != routing.ProfileCustom {
		var srsRules []map[string]any
		srsRuleSets, srsRules = routing.BuildSingBoxSRSSection(cfg.SRSCacheDir, *cfg.ServiceToggles, actProf)
		if len(srsRules) > 0 {
			cleanRules = append(srsRules, cleanRules...)
		}
	}
	// Prepend Split Tunneling bypass rules ahead of SRS/geosite/routing rules so bypassed processes ALWAYS go direct.
	if len(splitBypassRules) > 0 {
		cleanRules = append(splitBypassRules, cleanRules...)
	}
	// Apply user- or provider-imported Custom Routing Rule-Sets (GitHub .srs / sing-box JSON / Happ routing / domain lists)
	// Excluded in ProfileGlobal (preserves 100% full-tunnel guarantee) and ProfileDirect / SplitMode "on".
	// Appended AFTER explicit user rules so user rules always retain top priority.
	if len(cfg.CustomRuleSets) > 0 && cfg.SplitMode != "on" && actProf != routing.ProfileGlobal && actProf != routing.ProfileDirect {
		customRS, customRules, cErr := routing.BuildCustomSingBoxRuleSets(cfg.CustomRuleSets, cfg.Profile.SubID)
		if cErr != nil {
			return nil, cErr
		}
		if len(customRS) > 0 {
			srsRuleSets = append(srsRuleSets, customRS...)
		}
		if len(customRules) > 0 {
			cleanRules = append(cleanRules, customRules...)
		}
	}

	// Build security guard rules that MUST sit right after sniff + hijack-dns:
	// 1) Anti-LAN-SSRF when AllowLAN is enabled (prevent Wi-Fi clients hitting localhost/private host services)
	// 2) Multicast / mDNS / LLMNR / NetBIOS / SSDP leak rejection (before ip_is_private -> direct)
	// 3) IPv6 untunneled leak rejection in TUN / Strict mode
	// 4) WebRTC / STUN UDP leak blocking (3478, 5349, 19302-19309) when enabled
	var guardRules []map[string]any
	// H1 fix: guarantee VALTIS's own live wave probes ALWAYS exit via "proxy" even under Split Tunneling or custom direct rules.
	guardRules = append(guardRules, map[string]any{
		"process_name": []string{"ValtisNext.exe", "ValtisNext", "valtis-cli.exe", "valtis-cli"},
		"domain":       []string{"speed.cloudflare.com", "cp.cloudflare.com", "www.gstatic.com"},
		"outbound":     "proxy",
	})
	if cfg.AllowLAN {
		guardRules = append(guardRules, map[string]any{
			"source_ip_cidr": []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "fc00::/7", "fe80::/10"},
			"ip_cidr":        []string{"0.0.0.0/8", "127.0.0.0/8", "::1/128", "169.254.0.0/16", "fe80::/10", "fc00::/7"},
			"action":         "reject",
		})
	}
	if cfg.Mode == "tun" || hasTUNInbound(inbounds) || cfg.BlockIPv6 || cfg.BlockWebRTCSTUN {
		guardRules = append(guardRules,
			map[string]any{
				"ip_cidr": []string{"224.0.0.0/4", "255.255.255.255/32", "ff00::/8"},
				"action":  "reject",
			},
			map[string]any{
				"network": "udp",
				"port":    []int{137, 138, 1900, 5353, 5355},
				"action":  "reject",
			},
			map[string]any{
				"ip_version": 6,
				"action":     "reject",
			},
		)
	}
	if cfg.BlockWebRTCSTUN {
		guardRules = append(guardRules, map[string]any{
			"network": "udp",
			"port":    []int{3478, 5349, 19302, 19303, 19304, 19305, 19306, 19307, 19308, 19309},
			"action":  "reject",
		})
	}

	// Prevent TUN routing loops when sing-box chains into our bundled Xray-core sidecar process:
	// prefer exact canonical process_path (prevents basename spoofing by spyware renamed xray.exe),
	// and exclude ALL physical transport endpoints (including multi-outbound JSON balancer servers).
	var allXrayBypassHosts []string
	seenBypassHost := map[string]bool{}
	addBypassHost := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" {
			return
		}
		k := strings.ToLower(h)
		if seenBypassHost[k] {
			return
		}
		seenBypassHost[k] = true
		allXrayBypassHosts = append(allXrayBypassHosts, h)
	}
	addBypassHost(cfg.XrayBypassHost)
	for _, h := range cfg.XrayBypassHosts {
		addBypassHost(h)
	}

	var xrayDirectRules []map[string]any
	var xrayBypassDomains []string
	if len(allXrayBypassHosts) > 0 || strings.TrimSpace(cfg.XrayBinaryPath) != "" {
		if xp := strings.TrimSpace(cfg.XrayBinaryPath); xp != "" {
			xrayDirectRules = append(xrayDirectRules, map[string]any{"process_path": []string{xp}, "outbound": "direct"})
		} else {
			xrayDirectRules = append(xrayDirectRules, map[string]any{"process_name": []string{"xray.exe", "xray"}, "outbound": "direct"})
		}
		var excludeCIDRs []string
		seenCIDR := map[string]bool{}
		addCIDR := func(c string) {
			if c != "" && !seenCIDR[c] {
				seenCIDR[c] = true
				excludeCIDRs = append(excludeCIDRs, c)
			}
		}
		var pendingDomains []string
		for _, bypassHost := range allXrayBypassHosts {
			if ip := net.ParseIP(bypassHost); ip != nil {
				if ip4 := ip.To4(); ip4 != nil {
					addCIDR(ip4.String() + "/32")
				} else {
					addCIDR(ip.String() + "/128")
				}
			} else {
				xrayBypassDomains = append(xrayBypassDomains, bypassHost)
				pendingDomains = append(pendingDomains, bypassHost)
			}
		}
		if !cfg.PreviewOnly && len(pendingDomains) > 0 {
			// Bounded parallel DNS lookup with a single 3s total deadline (prevents 60s stall on 40 unreachable domains!)
			dnsCtx, dnsCancel := context.WithTimeout(context.Background(), 3*time.Second)
			var dnsMu sync.Mutex
			var dnsWG sync.WaitGroup
			sem := make(chan struct{}, 8)
			for _, dom := range pendingDomains {
				dnsWG.Add(1)
				go func(host string) {
					defer dnsWG.Done()
					select {
					case sem <- struct{}{}:
						defer func() { <-sem }()
					case <-dnsCtx.Done():
						return
					}
					ips, err := net.DefaultResolver.LookupIPAddr(dnsCtx, host)
					if err == nil {
						dnsMu.Lock()
						for _, ipAddr := range ips {
							if ip4 := ipAddr.IP.To4(); ip4 != nil {
								addCIDR(ip4.String() + "/32")
							} else if len(ipAddr.IP) == net.IPv6len {
								addCIDR(ipAddr.IP.String() + "/128")
							}
						}
						dnsMu.Unlock()
					}
				}(dom)
			}
			dnsWG.Wait()
			dnsCancel()
		}
		if len(xrayBypassDomains) > 0 {
			rule := map[string]any{"domain": xrayBypassDomains, "outbound": "direct"}
			if xp := strings.TrimSpace(cfg.XrayBinaryPath); xp != "" {
				rule["process_path"] = []string{xp}
			} else {
				rule["process_name"] = []string{"xray.exe", "xray"}
			}
			xrayDirectRules = append(xrayDirectRules, rule)
		}
		if len(excludeCIDRs) > 0 {
			rule := map[string]any{"ip_cidr": excludeCIDRs, "outbound": "direct"}
			if xp := strings.TrimSpace(cfg.XrayBinaryPath); xp != "" {
				rule["process_path"] = []string{xp}
			} else {
				rule["process_name"] = []string{"xray.exe", "xray"}
			}
			xrayDirectRules = append(xrayDirectRules, rule)
			for i := range inbounds {
				if typ, _ := inbounds[i]["type"].(string); strings.EqualFold(typ, "tun") {
					existing, _ := inbounds[i]["route_exclude_address"].([]string)
					inbounds[i]["route_exclude_address"] = append(existing, excludeCIDRs...)
				}
			}
		}
	}

	// ALWAYS strip scattered sniff/hijack-dns entries and place them strictly at indices 0 and 1!
	// Previously prepending srsRules/xrayDirectRules buried sniff/hijack-dns behind geoip-ru/geosite rules!
	filteredRules := make([]map[string]any, 0, len(cleanRules))
	for _, r := range cleanRules {
		if a, _ := r["action"].(string); a == "sniff" || a == "hijack-dns" {
			continue
		}
		filteredRules = append(filteredRules, r)
	}
	orderedRules := make([]map[string]any, 0, 2+len(xrayDirectRules)+len(guardRules)+len(filteredRules))
	orderedRules = append(orderedRules,
		map[string]any{"action": "sniff"},
		map[string]any{"protocol": "dns", "action": "hijack-dns"},
	)
	orderedRules = append(orderedRules, xrayDirectRules...)
	orderedRules = append(orderedRules, guardRules...)
	orderedRules = append(orderedRules, filteredRules...)
	cleanRules = orderedRules

	var xrayDNSProcs []string
	if len(allXrayBypassHosts) > 0 || strings.TrimSpace(cfg.XrayBinaryPath) != "" {
		xrayDNSProcs = []string{"xray.exe", "xray"}
	}
	effSplitMode := strings.ToLower(strings.TrimSpace(cfg.SplitMode))
	if effSplitMode == "" && len(cfg.SplitProcs) > 0 {
		effSplitMode = "bypass"
	}

	var effDNSCfg dnsconfig.Config
	if cfg.DNSConfig != nil {
		effDNSCfg = *cfg.DNSConfig
	} else {
		effDNSCfg = dnsconfig.DefaultConfig()
		if cfg.DNSMode != "" {
			effDNSCfg.Mode = dnsconfig.Mode(cfg.DNSMode)
		}
		if cfg.CustomDNS != "" {
			effDNSCfg.CustomURL = cfg.CustomDNS
		}
		if rs.DNS.DirectDNS != "" {
			effDNSCfg.LocalDirectDNS = rs.DNS.DirectDNS
		}
	}
	// Never leak .ru DNS queries over ISP in ProfileGlobal or Multi-Hop (e.g. Moscow -> Italy)!
	if actProf == routing.ProfileGlobal || cfg.ChainEntryOutbound != nil {
		effDNSCfg.RUDirectDNS = false
	}
	dnsBlock := dnsconfig.BuildSingBoxDNSWithMode(effDNSCfg, effSplitMode, cfg.SplitProcs, xrayDNSProcs)
	// sing-box v1.12+ rejects DNS servers with detour pointing to an empty "direct" outbound.
	// Only strip detour="proxy" when the primary outbound is literally a plain direct outbound.
	if obType, _ := proxyOb["type"].(string); strings.EqualFold(obType, "direct") {
		if servers, ok := dnsBlock["servers"].([]map[string]any); ok {
			for _, srv := range servers {
				if d, _ := srv["detour"].(string); d == "proxy" {
					delete(srv, "detour")
				}
			}
		}
	}
	// If Xray sidecar connects to any domain-based server(s), resolve ALL of them via dns-direct
	// to prevent DNS bootstrap deadlock when TUN intercepts system DNS queries.
	if len(xrayBypassDomains) > 0 {
		existingRules, _ := dnsBlock["rules"].([]map[string]any)
		dnsBlock["rules"] = append([]map[string]any{
			{"domain": xrayBypassDomains, "server": "dns-direct"},
		}, existingRules...)
	}

	routeObj := map[string]any{
		"rules":                   cleanRules,
		"final":                   finalOb,
		"auto_detect_interface":   true,
		"default_domain_resolver": "dns-direct",
	}
	if len(srsRuleSets) > 0 {
		routeObj["rule_set"] = srsRuleSets
	}

	doc := map[string]any{
		"log": map[string]any{
			"level":     "info",
			"timestamp": true,
		},
		"dns":       dnsBlock,
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route":     routeObj,
	}
	if len(endpoints) > 0 {
		doc["endpoints"] = endpoints
	}

	return json.MarshalIndent(doc, "", "  ")
}

// normalizeWireGuardEndpoint converts either modern sing-box 1.14 endpoint maps or legacy
// outbound-style maps into a valid sing-box WireGuardEndpointOptions JSON object.
func normalizeWireGuardEndpoint(ob map[string]any, tag string) map[string]any {
	ep := map[string]any{
		"type": "wireguard",
		"tag":  tag,
	}
	if _, hasPeers := ob["peers"]; hasPeers {
		for k, v := range ob {
			if k == "server" || k == "server_port" || k == "peer_public_key" || k == "local_address" {
				continue
			}
			ep[k] = v
		}
		ep["type"] = "wireguard"
		ep["tag"] = tag
		return ep
	}
	if addr, ok := ob["address"]; ok {
		ep["address"] = addr
	} else if laddr, ok := ob["local_address"]; ok {
		ep["address"] = laddr
	} else {
		ep["address"] = []string{"10.0.0.2/32"}
	}
	if priv, ok := ob["private_key"]; ok {
		ep["private_key"] = priv
	}
	if mtu, ok := ob["mtu"]; ok {
		ep["mtu"] = mtu
	}
	if detour, ok := ob["detour"]; ok {
		ep["detour"] = detour
	}
	peer := map[string]any{
		"allowed_ips": []string{"0.0.0.0/0", "::/0"},
	}
	if srv, ok := ob["server"]; ok {
		peer["address"] = srv
	}
	if sp, ok := ob["server_port"]; ok {
		peer["port"] = sp
	}
	if pub, ok := ob["peer_public_key"]; ok {
		peer["public_key"] = pub
	}
	if psk, ok := ob["pre_shared_key"]; ok {
		peer["pre_shared_key"] = psk
	}
	if res, ok := ob["reserved"]; ok {
		peer["reserved"] = res
	}
	ep["peers"] = []map[string]any{peer}
	return ep
}

// extractNumericInt converts Go numeric types (int, int64, float64, json.Number) to int.
func extractNumericInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

// ParseSingBoxOptions validates raw JSON against sing-box's typed option parser with all VALTIS outbounds registered.
func ParseSingBoxOptions(ctx context.Context, rawJSON []byte) (option.Options, error) {
	bctx := BuildCoreContext(ctx)
	opts, err := sjson.UnmarshalExtendedContext[option.Options](bctx, rawJSON)
	if err != nil {
		return option.Options{}, fmt.Errorf("core: parse sing-box options: %w", err)
	}
	return opts, nil
}

// NewSingBoxInstance constructs a ready-to-start sing-box *box.Box from RuntimeConfig.
func NewSingBoxInstance(ctx context.Context, cfg RuntimeConfig) (*box.Box, context.CancelFunc, error) {
	return NewSingBoxInstanceWithLogger(ctx, cfg, nil)
}

var singBoxCacheSeq atomic.Uint64

// resolveWritableCachePath picks an app-private writable path for sing-box's bbolt cache-file
// (%LOCALAPPDATA%\VALTIS_NEXT\cache first, then os.TempDir) and verifies actual file creation
// so antivirus/HIPS sandboxes blocking %TEMP% never crash VPN startup.
func resolveWritableCachePath() string {
	candidates := make([]string, 0, 3)
	if la := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); la != "" {
		candidates = append(candidates, filepath.Join(la, "VALTIS_NEXT", "cache"))
	}
	if uc, err := os.UserConfigDir(); err == nil && strings.TrimSpace(uc) != "" {
		candidates = append(candidates, filepath.Join(uc, "VALTIS_NEXT", "cache"))
	}
	if td := strings.TrimSpace(os.TempDir()); td != "" {
		candidates = append(candidates, td)
	}

	seq := singBoxCacheSeq.Add(1)
	name := fmt.Sprintf("valtis-sb-cache-%d-%d.db", os.Getpid(), seq)
	for _, dir := range candidates {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		probePath := filepath.Join(dir, fmt.Sprintf(".valtis-cache-probe-%d-%d", os.Getpid(), seq))
		f, err := os.OpenFile(probePath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
		if err != nil {
			continue
		}
		_, werr := f.Write([]byte("ok"))
		_ = f.Close()
		_ = os.Remove(probePath)
		if werr != nil {
			continue
		}
		return filepath.Join(dir, name)
	}
	return ""
}

// NewSingBoxInstanceWithLogger constructs a sing-box *box.Box capturing all core logs into logWriter.
// When logWriter is nil, Experimental.CacheFile is omitted so sing-box runs 100% in-memory with zero disk .db files.
func NewSingBoxInstanceWithLogger(ctx context.Context, cfg RuntimeConfig, logWriter sblog.PlatformWriter) (*box.Box, context.CancelFunc, error) {
	raw, err := BuildSingBoxJSON(cfg)
	if err != nil {
		return nil, nil, err
	}
	runCtx, baseCancel := context.WithCancel(BuildCoreContext(ctx))
	opts, err := sjson.UnmarshalExtendedContext[option.Options](runCtx, raw)
	if err != nil {
		baseCancel()
		return nil, nil, fmt.Errorf("core: unmarshal sing-box config: %w", err)
	}
	var tempCachePath string
	effectiveLogWriter := logWriter
	if effectiveLogWriter != nil {
		// sing-box automatically enables cache-file whenever PlatformLogWriter is set;
		// prefer app-private %LOCALAPPDATA%\VALTIS_NEXT\cache over %TEMP% (which AV/HIPS may restrict).
		// If no writable directory is allowed by host policy, run pure in-memory without PlatformLogWriter.
		tempCachePath = resolveWritableCachePath()
		if tempCachePath != "" {
			if opts.Experimental == nil {
				opts.Experimental = &option.ExperimentalOptions{}
			}
			if opts.Experimental.CacheFile == nil {
				opts.Experimental.CacheFile = &option.CacheFileOptions{}
			}
			opts.Experimental.CacheFile.Path = tempCachePath
		} else {
			effectiveLogWriter = nil
			opts.Experimental = nil
		}
	} else {
		opts.Experimental = nil
	}
	cancel := func() {
		baseCancel()
		if tempCachePath != "" {
			_ = os.Remove(tempCachePath)
		}
	}
	inst, err := box.New(box.Options{
		Context:           runCtx,
		Options:           opts,
		PlatformLogWriter: effectiveLogWriter,
	})
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("core: box.New failed: %w", err)
	}
	return inst, cancel, nil
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneMap(x)
	case []string:
		return append([]string(nil), x...)
	case []any:
		cp := make([]any, len(x))
		for i := range x {
			cp[i] = cloneValue(x[i])
		}
		return cp
	default:
		return v
	}
}

// sanitizeSingBoxOutboundMap strips dangerous untrusted fields (tls.insecure, file path reads, direct detour)
// from user-edited or subscription-imported sing-box outbound JSON objects.
func sanitizeSingBoxOutboundMap(ob map[string]any) {
	if ob == nil {
		return
	}
	if det, ok := ob["detour"].(string); ok && strings.EqualFold(strings.TrimSpace(det), "direct") {
		delete(ob, "detour")
	}
	var scrub func(node any)
	scrub = func(node any) {
		switch m := node.(type) {
		case map[string]any:
			for k, v := range m {
				kl := strings.ToLower(strings.TrimSpace(k))
				if kl == "insecure" {
					m[k] = false
					continue
				}
				if kl == "certificate_path" || kl == "key_path" || kl == "config_path" || kl == "private_key_path" || kl == "password_path" {
					delete(m, k)
					continue
				}
				scrub(v)
			}
		case []any:
			for _, elem := range m {
				scrub(elem)
			}
		}
	}
	scrub(ob)
}
