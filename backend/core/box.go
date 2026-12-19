package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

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
	"valtis-next/backend/packet"
	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/apex"
	"valtis-next/backend/protocols/genup"
	"valtis-next/backend/protocols/ghost"
	"valtis-next/backend/routing"
)

// BuildCoreContext constructs a clean client-only sing-box context with all 3 VALTIS CustomOutbounds
// (valtis-ghost, valtis-anchor, valtis-apex) plus standard interoperable protocols registered.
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
	vmess.RegisterOutbound(outReg)
	trojan.RegisterOutbound(outReg)
	shadowsocks.RegisterOutbound(outReg)
	hysteria2.RegisterOutbound(outReg)
	tuic.RegisterOutbound(outReg)
	socks.RegisterOutbound(outReg)
	http.RegisterOutbound(outReg)
	// Custom VALTIS_NEXT outbounds + verified provider plugin protocols
	ghost.RegisterOutbound(outReg)
	anchor.RegisterOutbound(outReg)
	apex.RegisterOutbound(outReg)
	genup.RegisterOutbound(outReg)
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
	ChainEntryOutbound   map[string]any                 `json:"chainEntryOutbound,omitempty"`
	SRSCacheDir          string                         `json:"srsCacheDir,omitempty"`
	ServiceToggles       *routing.ServiceRoutingToggles `json:"serviceToggles,omitempty"`
	ActiveRoutingProfile routing.ProfileID              `json:"activeRoutingProfile,omitempty"`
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
			tunMTU := 1420
			if cfg.PacketTuning != nil && cfg.PacketTuning.MTU >= packet.MinMTU && cfg.PacketTuning.MTU <= packet.MaxMTU {
				tunMTU = cfg.PacketTuning.MTU
			}
			inbounds = append(inbounds, map[string]any{
				"type":           "tun",
				"tag":            "tun-in",
				"interface_name": "valtis-tun0",
				"address":        []string{"172.19.0.1/30"},
				"mtu":            tunMTU,
				"auto_route":     true,
				"strict_route":   true,
				"stack":          "mixed",
			})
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
		entryOb := cloneMap(cfg.ChainEntryOutbound)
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
	var cleanRules []map[string]any
	finalOb := "proxy"
	if cfg.RoutingEngine != nil {
		cleanRules, finalOb = cfg.RoutingEngine.ExportSingBoxRules("proxy")
		if cfg.SplitMode == "on" && len(cfg.SplitProcs) > 0 {
			// Mode "on": ONLY listed processes route through proxy, everything else direct
			procRules := []map[string]any{
				{"action": "sniff"},
				{"protocol": "dns", "action": "hijack-dns"},
				{"ip_is_private": true, "outbound": "direct"},
				{"process_name": cfg.SplitProcs, "outbound": "proxy"},
			}
			cleanRules = procRules
			finalOb = "direct"
		} else if (cfg.SplitMode == "bypass" || cfg.SplitMode == "") && len(cfg.SplitProcs) > 0 {
			for _, proc := range cfg.SplitProcs {
				if proc != "" {
					cleanRules = append(cleanRules, map[string]any{
						"process_name": []string{proc},
						"outbound":     "direct",
					})
				}
			}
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
		if rs.Default == routing.ActionDirect {
			finalOb = "direct"
		}
	}

	// Apply real sing-box binary .srs Rule-Sets (or curated domain fallback) for 1-click Service Toggles
	var srsRuleSets []map[string]any
	if cfg.ServiceToggles != nil {
		actProf := cfg.ActiveRoutingProfile
		if actProf == "" && cfg.RoutingEngine != nil {
			actProf = cfg.RoutingEngine.ActiveProfileID()
		}
		var srsRules []map[string]any
		srsRuleSets, srsRules = routing.BuildSingBoxSRSSection(cfg.SRSCacheDir, *cfg.ServiceToggles, actProf)
		if len(srsRules) > 0 {
			cleanRules = append(srsRules, cleanRules...)
		}
	}

	// Prevent TUN routing loops when sing-box chains into a local Xray-core sidecar process:
	// exclude the remote Xray server IP from TUN routes and route xray.exe + remote host direct.
	if bypassHost := strings.TrimSpace(cfg.XrayBypassHost); bypassHost != "" {
		xrayDirectRules := []map[string]any{
			{"process_name": []string{"xray.exe", "xray"}, "outbound": "direct"},
		}
		var excludeCIDRs []string
		if ip := net.ParseIP(bypassHost); ip != nil {
			if ip4 := ip.To4(); ip4 != nil {
				cidr := ip4.String() + "/32"
				excludeCIDRs = append(excludeCIDRs, cidr)
				xrayDirectRules = append(xrayDirectRules, map[string]any{"ip_cidr": []string{cidr}, "outbound": "direct"})
			} else {
				cidr := ip.String() + "/128"
				excludeCIDRs = append(excludeCIDRs, cidr)
				xrayDirectRules = append(xrayDirectRules, map[string]any{"ip_cidr": []string{cidr}, "outbound": "direct"})
			}
		} else {
			xrayDirectRules = append(xrayDirectRules, map[string]any{"domain": []string{bypassHost}, "outbound": "direct"})
			if ips, err := net.LookupIP(bypassHost); err == nil {
				for _, ip := range ips {
					if ip4 := ip.To4(); ip4 != nil {
						cidr := ip4.String() + "/32"
						excludeCIDRs = append(excludeCIDRs, cidr)
						xrayDirectRules = append(xrayDirectRules, map[string]any{"ip_cidr": []string{cidr}, "outbound": "direct"})
					}
				}
			}
		}
		if len(excludeCIDRs) > 0 {
			for i := range inbounds {
				if typ, _ := inbounds[i]["type"].(string); strings.EqualFold(typ, "tun") {
					existing, _ := inbounds[i]["route_exclude_address"].([]string)
					inbounds[i]["route_exclude_address"] = append(existing, excludeCIDRs...)
				}
			}
		}
		cleanRules = append(xrayDirectRules, cleanRules...)
	}

	// Guarantee protocol sniffing and DNS hijacking rules are at the front whenever TUN is active
	// so OS DNS queries entering valtis-tun0 are always resolved cleanly by sing-box.
	if cfg.Mode == "tun" || hasTUNInbound(inbounds) {
		hasSniff, hasHijack := false, false
		for _, r := range cleanRules {
			if a, _ := r["action"].(string); a == "sniff" {
				hasSniff = true
			} else if a == "hijack-dns" {
				hasHijack = true
			}
		}
		prefix := make([]map[string]any, 0, 2)
		if !hasSniff {
			prefix = append(prefix, map[string]any{"action": "sniff"})
		}
		if !hasHijack {
			prefix = append(prefix, map[string]any{"protocol": "dns", "action": "hijack-dns"})
		}
		if len(prefix) > 0 {
			cleanRules = append(prefix, cleanRules...)
		}
	}

	dnsBypassProcs := append([]string(nil), cfg.SplitProcs...)
	if strings.TrimSpace(cfg.XrayBypassHost) != "" {
		dnsBypassProcs = append(dnsBypassProcs, "xray.exe", "xray")
	}

	var dnsBlock map[string]any
	if cfg.DNSConfig != nil {
		dnsBlock = dnsconfig.BuildSingBoxDNS(*cfg.DNSConfig, dnsBypassProcs)
	} else {
		fallbackDNS := dnsconfig.DefaultConfig()
		if cfg.DNSMode != "" {
			fallbackDNS.Mode = dnsconfig.Mode(cfg.DNSMode)
		}
		if cfg.CustomDNS != "" {
			fallbackDNS.CustomURL = cfg.CustomDNS
		}
		if rs.DNS.DirectDNS != "" {
			fallbackDNS.LocalDirectDNS = rs.DNS.DirectDNS
		}
		dnsBlock = dnsconfig.BuildSingBoxDNS(fallbackDNS, dnsBypassProcs)
	}
	// If Xray sidecar connects to a domain-based server, resolve that host via dns-direct
	// to prevent DNS bootstrap deadlock when TUN intercepts system DNS queries.
	if bypassHost := strings.TrimSpace(cfg.XrayBypassHost); bypassHost != "" && net.ParseIP(bypassHost) == nil {
		existingRules, _ := dnsBlock["rules"].([]map[string]any)
		dnsBlock["rules"] = append([]map[string]any{
			{"domain": []string{bypassHost}, "server": "dns-direct"},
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
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
