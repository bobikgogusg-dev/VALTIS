package routing

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// RuleType defines the matching primitive and its canonical priority tier.
type RuleType string

const (
	RuleProcess      RuleType = "process"
	RuleFixedIP      RuleType = "fixed_ip"
	RuleCIDR         RuleType = "cidr"
	RuleFixedDomain  RuleType = "fixed_domain"
	RuleDomainSuffix RuleType = "domain_suffix"
	RulePort         RuleType = "port"
	RuleGeosite      RuleType = "geosite"
	RuleGeoIP        RuleType = "geoip"
	RuleDefault      RuleType = "default"
)

// OutboundRef is the high-level routing target matching Proxy / Direct / Block semantics.
type OutboundRef string

const (
	OutboundProxy  OutboundRef = "proxy"
	OutboundDirect OutboundRef = "direct"
	OutboundBlock  OutboundRef = "block"
)

// ToOutboundRef converts an Action into an OutboundRef.
func (a Action) ToOutboundRef() OutboundRef {
	switch a {
	case ActionDirect:
		return OutboundDirect
	case ActionReject:
		return OutboundBlock
	default:
		return OutboundProxy
	}
}

// Action defines the routing decision for a matched rule.
type Action string

const (
	ActionProxy  Action = "proxy"
	ActionDirect Action = "direct"
	ActionReject Action = "reject"
)

// Priority is a numeric precedence where lower values evaluate first.
type Priority int

const (
	PriorityProcess      Priority = 50
	PriorityFixedIP      Priority = 100
	PriorityCIDR         Priority = 200
	PriorityFixedDomain  Priority = 300
	PriorityDomainSuffix Priority = 400
	PriorityPort         Priority = 450
	PriorityGeosite      Priority = 500
	PriorityGeoIP        Priority = 600
	PriorityDefault      Priority = 999
)

// CanonicalPriority returns the deterministic precedence for a given RuleType.
func CanonicalPriority(rt RuleType) (Priority, error) {
	switch rt {
	case RuleProcess:
		return PriorityProcess, nil
	case RuleFixedIP:
		return PriorityFixedIP, nil
	case RuleCIDR:
		return PriorityCIDR, nil
	case RuleFixedDomain:
		return PriorityFixedDomain, nil
	case RuleDomainSuffix:
		return PriorityDomainSuffix, nil
	case RulePort:
		return PriorityPort, nil
	case RuleGeosite:
		return PriorityGeosite, nil
	case RuleGeoIP:
		return PriorityGeoIP, nil
	case RuleDefault:
		return PriorityDefault, nil
	default:
		return 0, fmt.Errorf("unsupported rule type: %q", rt)
	}
}

// Rule is a single deterministic routing entry.
type Rule struct {
	ID       string   `json:"id" yaml:"id"`
	Type     RuleType `json:"type" yaml:"type"`
	Value    string   `json:"value" yaml:"value"`
	Action   Action   `json:"action" yaml:"action"`
	Priority Priority `json:"priority,omitempty" yaml:"priority,omitempty"`
	Order    int      `json:"order,omitempty" yaml:"order,omitempty"`
}

// DNSConfig specifies split DNS behavior.
type DNSConfig struct {
	ProxyDoH        string `json:"proxyDoh" yaml:"proxyDoh"`
	DirectDNS       string `json:"directDns" yaml:"directDns"`
	BlockIPv6Leaks  bool   `json:"blockIpv6Leaks" yaml:"blockIpv6Leaks"`
	IndependentPool bool   `json:"independentCache" yaml:"independentCache"`
}

// FallbackStage defines one hop/transport in the VALTIS-Aegis routing fallback ladder.
type FallbackStage struct {
	Name     string `json:"name" yaml:"name"`
	Protocol string `json:"protocol" yaml:"protocol"`
	Cascade  bool   `json:"cascade,omitempty" yaml:"cascade,omitempty"`
}

// RuleSet is the normalized, deterministically ordered routing policy.
type RuleSet struct {
	Version  int             `json:"version" yaml:"version"`
	Default  Action          `json:"defaultAction" yaml:"defaultAction"`
	DNS      DNSConfig       `json:"dns" yaml:"dns"`
	Fallback []FallbackStage `json:"fallback" yaml:"fallback"`
	Rules    []Rule          `json:"rules" yaml:"rules"`
}

// MatchRequest represents a single connection lookup for deterministic evaluation.
type MatchRequest struct {
	Process  string
	Domain   string
	IP       string
	Port     int
	Geosites []string
	GeoIPs   []string
}

// DefaultRuleSet returns the curated VALTIS_NEXT baseline policy.
func DefaultRuleSet() RuleSet {
	rs := RuleSet{
		Version: 1,
		Default: ActionProxy,
		DNS: DNSConfig{
			ProxyDoH:        "https://1.1.1.1/dns-query",
			DirectDNS:       "77.88.8.8",
			BlockIPv6Leaks:  true,
			IndependentPool: true,
		},
		Fallback: []FallbackStage{
			{Name: "aegis-xhttp-reality", Protocol: "valtis-aegis", Cascade: false},
			{Name: "aegis-ru-bridge", Protocol: "valtis-aegis", Cascade: true},
			{Name: "compat-vless-reality", Protocol: "vless", Cascade: false},
			{Name: "compat-anytls", Protocol: "anytls", Cascade: false},
		},
		Rules: []Rule{
			{ID: "private-10", Type: RuleCIDR, Value: "10.0.0.0/8", Action: ActionDirect},
			{ID: "private-192", Type: RuleCIDR, Value: "192.168.0.0/16", Action: ActionDirect},
			{ID: "ru-suffix", Type: RuleDomainSuffix, Value: "ru", Action: ActionDirect},
			{ID: "rf-suffix", Type: RuleDomainSuffix, Value: "xn--p1ai", Action: ActionDirect},
			{ID: "geosite-ru", Type: RuleGeosite, Value: "geosite-ru", Action: ActionDirect},
			{ID: "geoip-ru", Type: RuleGeoIP, Value: "geoip-ru", Action: ActionDirect},
		},
	}
	_ = rs.Normalize()
	return rs
}

// Normalize validates all rules, fills canonical priorities, and sorts deterministically.
func (rs *RuleSet) Normalize() error {
	if rs.Default == "" {
		rs.Default = ActionProxy
	}
	if rs.Default != ActionProxy && rs.Default != ActionDirect && rs.Default != ActionReject {
		return fmt.Errorf("invalid default action: %q", rs.Default)
	}
	for i := range rs.Rules {
		r := &rs.Rules[i]
		r.Value = strings.TrimSpace(r.Value)
		if r.Type != RuleDefault && r.Value == "" {
			return fmt.Errorf("rule %d (%s) has empty value", i, r.Type)
		}
		if r.Action != ActionProxy && r.Action != ActionDirect && r.Action != ActionReject {
			return fmt.Errorf("rule %d has invalid action: %q", i, r.Action)
		}
		prio, err := CanonicalPriority(r.Type)
		if err != nil {
			return err
		}
		if r.Priority == 0 {
			r.Priority = prio
		}
		if r.Order == 0 {
			r.Order = i + 1
		}
		switch r.Type {
		case RuleFixedIP:
			addr, err := netip.ParseAddr(r.Value)
			if err != nil || addr.Zone() != "" {
				return fmt.Errorf("invalid fixed_ip %q", r.Value)
			}
			r.Value = addr.String()
		case RuleCIDR:
			pfx, err := netip.ParsePrefix(r.Value)
			if err != nil {
				return fmt.Errorf("invalid cidr %q: %w", r.Value, err)
			}
			r.Value = pfx.String()
		case RulePort:
			pn, err := strconv.Atoi(r.Value)
			if err != nil || pn < 1 || pn > 65535 {
				return fmt.Errorf("invalid port %q (must be 1..65535)", r.Value)
			}
			r.Value = strconv.Itoa(pn)
		case RuleProcess, RuleFixedDomain, RuleDomainSuffix, RuleGeosite, RuleGeoIP:
			r.Value = strings.ToLower(strings.TrimPrefix(r.Value, "."))
		}
	}

	sort.SliceStable(rs.Rules, func(i, j int) bool {
		if rs.Rules[i].Priority != rs.Rules[j].Priority {
			return rs.Rules[i].Priority < rs.Rules[j].Priority
		}
		return rs.Rules[i].Order < rs.Rules[j].Order
	})
	return nil
}

// ParseRuleSetJSON parses and normalizes a JSON routing policy.
func ParseRuleSetJSON(data []byte) (RuleSet, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return RuleSet{}, errors.New("empty routing json")
	}
	var rs RuleSet
	if err := json.Unmarshal(data, &rs); err != nil {
		return RuleSet{}, err
	}
	if err := rs.Normalize(); err != nil {
		return RuleSet{}, err
	}
	return rs, nil
}

// ParseRuleSetYAML parses and normalizes a YAML routing policy.
func ParseRuleSetYAML(data []byte) (RuleSet, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return RuleSet{}, errors.New("empty routing yaml")
	}
	var rs RuleSet
	if err := yaml.Unmarshal(data, &rs); err != nil {
		return RuleSet{}, err
	}
	if err := rs.Normalize(); err != nil {
		return RuleSet{}, err
	}
	return rs, nil
}

// Evaluate applies the normalized priority hierarchy deterministically to a request.
func (rs *RuleSet) Evaluate(req MatchRequest) (Action, *Rule) {
	proc := strings.ToLower(strings.TrimSpace(req.Process))
	dom := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Domain), "."))
	var parsedIP netip.Addr
	hasIP := false
	if req.IP != "" {
		if addr, err := netip.ParseAddr(strings.TrimSpace(req.IP)); err == nil {
			parsedIP = addr
			hasIP = true
		}
	}

	for i := range rs.Rules {
		r := &rs.Rules[i]
		switch r.Type {
		case RuleProcess:
			if proc != "" && proc == r.Value {
				return r.Action, r
			}
		case RuleFixedIP:
			if hasIP {
				if target, err := netip.ParseAddr(r.Value); err == nil && parsedIP == target {
					return r.Action, r
				}
			}
		case RuleCIDR:
			if hasIP {
				if pfx, err := netip.ParsePrefix(r.Value); err == nil && pfx.Contains(parsedIP) {
					return r.Action, r
				}
			}
		case RuleFixedDomain:
			if dom != "" && dom == r.Value {
				return r.Action, r
			}
		case RuleDomainSuffix:
			if dom != "" && (dom == r.Value || strings.HasSuffix(dom, "."+r.Value)) {
				return r.Action, r
			}
		case RulePort:
			if req.Port > 0 && fmt.Sprintf("%d", req.Port) == r.Value {
				return r.Action, r
			}
		case RuleGeosite:
			for _, gs := range req.Geosites {
				if strings.EqualFold(gs, r.Value) {
					return r.Action, r
				}
			}
		case RuleGeoIP:
			for _, gi := range req.GeoIPs {
				if strings.EqualFold(gi, r.Value) {
					return r.Action, r
				}
			}
		case RuleDefault:
			return r.Action, r
		}
	}
	return rs.Default, nil
}

// ExportSingBoxRules converts the normalized RuleSet into sing-box 1.13+/1.14 route rule objects.
func (rs *RuleSet) ExportSingBoxRules(proxyTag string) []map[string]any {
	if proxyTag == "" {
		proxyTag = "proxy"
	}
	out := []map[string]any{
		{"action": "sniff"},
		{"protocol": "dns", "action": "hijack-dns"},
		{"ip_is_private": true, "outbound": "direct"},
	}
	for _, r := range rs.Rules {
		entry := map[string]any{}
		switch r.Type {
		case RuleProcess:
			entry["process_name"] = []string{r.Value}
		case RuleFixedIP:
			if addr, err := netip.ParseAddr(r.Value); err == nil {
				bits := 32
				if addr.Is6() {
					bits = 128
				}
				entry["ip_cidr"] = []string{fmt.Sprintf("%s/%d", addr.String(), bits)}
			} else {
				continue
			}
		case RuleCIDR:
			entry["ip_cidr"] = []string{r.Value}
		case RuleFixedDomain:
			entry["domain"] = []string{r.Value}
		case RuleDomainSuffix:
			entry["domain_suffix"] = []string{r.Value}
		case RuleGeosite, RuleGeoIP:
			entry["rule_set"] = []string{r.Value}
		default:
			continue
		}

		switch r.Action {
		case ActionReject:
			entry["action"] = "reject"
		case ActionDirect:
			entry["outbound"] = "direct"
		case ActionProxy:
			entry["outbound"] = proxyTag
		}
		out = append(out, entry)
	}
	return out
}
