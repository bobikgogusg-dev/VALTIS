package routing

import (
	"container/list"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const DefaultLRUCapacity = 1000

// Packet represents connection metadata evaluated by the Smart Routing Engine.
type Packet struct {
	Process string `json:"process,omitempty"`
	Domain  string `json:"domain,omitempty"`
	IP      string `json:"ip,omitempty"`
	Port    int    `json:"port,omitempty"`
}

// Decision is a cached routing verdict.
type Decision struct {
	Outbound OutboundRef `json:"outbound"`
	Action   Action      `json:"action"`
	RuleID   string      `json:"ruleId,omitempty"`
	RuleType RuleType    `json:"ruleType,omitempty"`
	Cached   bool        `json:"cached"`
}

type lruItem struct {
	key string
	val Decision
}

type decisionLRU struct {
	cap   int
	ll    *list.List
	index map[string]*list.Element
}

func newDecisionLRU(capacity int) *decisionLRU {
	if capacity <= 0 {
		capacity = DefaultLRUCapacity
	}
	return &decisionLRU{
		cap:   capacity,
		ll:    list.New(),
		index: make(map[string]*list.Element, capacity),
	}
}

func (c *decisionLRU) get(key string) (Decision, bool) {
	el, ok := c.index[key]
	if !ok {
		return Decision{}, false
	}
	c.ll.MoveToFront(el)
	d := el.Value.(*lruItem).val
	d.Cached = true
	return d, true
}

func (c *decisionLRU) put(key string, val Decision) {
	if el, ok := c.index[key]; ok {
		el.Value.(*lruItem).val = val
		c.ll.MoveToFront(el)
		return
	}
	if c.ll.Len() >= c.cap {
		oldest := c.ll.Back()
		if oldest != nil {
			c.ll.Remove(oldest)
			delete(c.index, oldest.Value.(*lruItem).key)
		}
	}
	el := c.ll.PushFront(&lruItem{key: key, val: val})
	c.index[key] = el
}

func (c *decisionLRU) clear() {
	c.ll.Init()
	c.index = make(map[string]*list.Element, c.cap)
}

func (c *decisionLRU) len() int {
	return c.ll.Len()
}

// Engine is the deterministic Smart Routing Engine with 1000-entry LRU cache,
// GeoDatabase integration, 5 built-in presets, provider custom profiles, and user-rules.json persistence.
type Engine struct {
	mu               sync.Mutex
	activeProfile    ProfileID
	lockedProfile    ProfileID
	geo              *GeoDatabase
	userRules        []Rule
	userRulesPath    string
	providerProfiles map[ProfileID]RoutingProfile
	activeRuleSet    RuleSet
	lru              *decisionLRU
}

// NewEngine creates a Smart Routing Engine defaulting to safe Smart mode (RU direct, blocked proxy, ads blocked).
func NewEngine(userRulesPath string) *Engine {
	return NewEngineWithGeo(userRulesPath, nil)
}

// NewEngineWithGeo creates a Smart Routing Engine reusing an existing synced GeoDatabase when provided.
func NewEngineWithGeo(userRulesPath string, geo *GeoDatabase) *Engine {
	if geo == nil {
		geo = NewGeoDatabase()
	}
	e := &Engine{
		activeProfile:    ProfileSmart,
		geo:              geo,
		userRulesPath:    userRulesPath,
		providerProfiles: make(map[ProfileID]RoutingProfile),
		lru:              newDecisionLRU(DefaultLRUCapacity),
	}
	if userRulesPath != "" {
		_ = e.loadUserRulesLocked()
	}
	e.rebuildActiveRuleSetLocked()
	return e
}

// Geo returns the underlying GeoDatabase.
func (e *Engine) Geo() *GeoDatabase {
	return e.geo
}

// ActiveProfileID returns the currently active routing preset.
func (e *Engine) ActiveProfileID() ProfileID {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.activeProfile
}

// IsProfileLocked reports whether Provider Mode locked the routing profile (Invariant #11/#14).
func (e *Engine) IsProfileLocked() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lockedProfile != ""
}

// Profiles lists all built-in + provider-registered routing profiles.
func (e *Engine) Profiles() []RoutingProfile {
	e.mu.Lock()
	defer e.mu.Unlock()
	list := BuiltinProfiles(e.userRules)
	for _, pp := range e.providerProfiles {
		list = append(list, pp)
	}
	return list
}

// SetProfile switches the active routing preset unless locked by Provider Mode, clearing LRU cache.
func (e *Engine) SetProfile(id ProfileID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lockedProfile != "" && id != e.lockedProfile {
		return fmt.Errorf("routing: profile locked to %q by provider policy", e.lockedProfile)
	}
	if !e.profileExistsLocked(id) {
		return fmt.Errorf("routing: unknown profile %q", id)
	}
	e.activeProfile = id
	e.rebuildActiveRuleSetLocked()
	return nil
}

// RegisterProviderProfile adds a custom routing profile supplied via Provider Remote Config (Invariant #11).
func (e *Engine) RegisterProviderProfile(p RoutingProfile, lock bool) error {
	if p.ID == "" {
		return fmt.Errorf("routing: provider profile id is empty")
	}
	if err := p.RuleSet.Normalize(); err != nil {
		return err
	}
	p.Provider = true
	e.mu.Lock()
	defer e.mu.Unlock()
	e.providerProfiles[p.ID] = p
	if lock {
		e.lockedProfile = p.ID
		e.activeProfile = p.ID
	}
	e.rebuildActiveRuleSetLocked()
	return nil
}

// ClearProviderLock removes provider profile lock when returning to vanilla mode.
func (e *Engine) ClearProviderLock() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lockedProfile = ""
	e.providerProfiles = make(map[ProfileID]RoutingProfile)
	if !e.profileExistsLocked(e.activeProfile) {
		e.activeProfile = ProfileSmart
	}
	e.rebuildActiveRuleSetLocked()
}

// UserRules returns a copy of user-defined custom rules.
func (e *Engine) UserRules() []Rule {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Rule(nil), e.userRules...)
}

// SetUserRules validates, saves to user-rules.json atomically, and hot-rebuilds the active rule set.
// Rolls back in-memory rules if disk persistence fails.
func (e *Engine) SetUserRules(rules []Rule) error {
	tmp := RuleSet{Default: ActionProxy, Rules: append([]Rule(nil), rules...)}
	if err := tmp.Normalize(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.userRulesPath != "" {
		dir := filepath.Dir(e.userRulesPath)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		data, err := json.MarshalIndent(rules, "", "  ")
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, ".rules-tmp-*")
		if err != nil {
			return err
		}
		tmpPath := f.Name()
		if _, werr := f.Write(data); werr != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return werr
		}
		if serr := f.Sync(); serr != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return serr
		}
		if cerr := f.Close(); cerr != nil {
			_ = os.Remove(tmpPath)
			return cerr
		}
		_ = os.Chmod(tmpPath, 0o600)
		if rerr := os.Rename(tmpPath, e.userRulesPath); rerr != nil {
			_ = os.Remove(tmpPath)
			return rerr
		}
	}
	e.userRules = append([]Rule(nil), rules...)
	e.rebuildActiveRuleSetLocked()
	return nil
}

// ActiveRuleSet returns a normalized snapshot of the currently active RuleSet.
func (e *Engine) ActiveRuleSet() RuleSet {
	e.mu.Lock()
	defer e.mu.Unlock()
	cp := e.activeRuleSet
	cp.Rules = append([]Rule(nil), e.activeRuleSet.Rules...)
	return cp
}

// Evaluate determines OutboundRef deterministically using hierarchy:
// process > fixed_ip/cidr > domain > domain_suffix > port > geosite > geoip > default,
// backed by a 1000-entry LRU cache.
func (e *Engine) Evaluate(_ context.Context, pkt Packet) Decision {
	proc := strings.ToLower(strings.TrimSpace(pkt.Process))
	dom := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(pkt.Domain), "."))
	ip := strings.TrimSpace(pkt.IP)
	cacheKey := fmt.Sprintf("%s|%s|%s|%d", proc, dom, ip, pkt.Port)

	e.mu.Lock()
	if cached, ok := e.lru.get(cacheKey); ok {
		e.mu.Unlock()
		return cached
	}
	rs := e.activeRuleSet
	e.mu.Unlock()

	req := MatchRequest{
		Process:  proc,
		Domain:   dom,
		IP:       ip,
		Port:     pkt.Port,
		Geosites: e.geo.LookupGeosites(dom),
		GeoIPs:   e.geo.LookupGeoIPs(ip),
	}
	act, matched := rs.Evaluate(req)
	dec := Decision{
		Outbound: act.ToOutboundRef(),
		Action:   act,
		Cached:   false,
	}
	if matched != nil {
		dec.RuleID = matched.ID
		dec.RuleType = matched.Type
	}

	e.mu.Lock()
	e.lru.put(cacheKey, dec)
	e.mu.Unlock()
	return dec
}

// CacheSize returns current number of entries in the 1000-entry LRU decision cache.
func (e *Engine) CacheSize() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lru.len()
}

// ExportSingBoxRules expands active rules (including offline geosite/geoip datasets)
// into self-contained sing-box 1.14 route rules valid without external .srs downloads.
func (e *Engine) ExportSingBoxRules(proxyTag string) ([]map[string]any, string) {
	if proxyTag == "" {
		proxyTag = "proxy"
	}
	e.mu.Lock()
	rs := e.activeRuleSet
	e.mu.Unlock()

	out := []map[string]any{
		{"action": "sniff"},
		{"protocol": "dns", "action": "hijack-dns"},
		{"ip_is_private": true, "outbound": "direct"},
	}
	for _, r := range rs.Rules {
		target := func(entry map[string]any) map[string]any {
			switch r.Action {
			case ActionDirect:
				entry["outbound"] = "direct"
			case ActionReject:
				entry["action"] = "reject"
			default:
				entry["outbound"] = proxyTag
			}
			return entry
		}
		switch r.Type {
		case RuleProcess:
			if strings.ContainsAny(r.Value, `/\`) {
				out = append(out, target(map[string]any{"process_path": []string{r.Value}}))
			} else {
				out = append(out, target(map[string]any{"process_name": []string{r.Value}}))
			}
		case RuleFixedIP:
			mask := "/32"
			if strings.Contains(r.Value, ":") {
				mask = "/128"
			}
			out = append(out, target(map[string]any{"ip_cidr": []string{r.Value + mask}}))
		case RuleCIDR:
			out = append(out, target(map[string]any{"ip_cidr": []string{r.Value}}))
		case RuleFixedDomain:
			out = append(out, target(map[string]any{"domain": []string{r.Value}}))
		case RuleDomainSuffix:
			out = append(out, target(map[string]any{"domain_suffix": []string{r.Value}}))
		case RulePort:
			var p int
			if _, err := fmt.Sscanf(r.Value, "%d", &p); err == nil && p >= 1 && p <= 65535 {
				out = append(out, target(map[string]any{"port": []int{p}}))
			}
		case RuleGeosite:
			if domains := e.geo.CategoryDomains(r.Value); len(domains) > 0 {
				out = append(out, target(map[string]any{"domain_suffix": domains}))
			}
		case RuleGeoIP:
			if cidrs := e.geo.CategoryCIDRs(r.Value); len(cidrs) > 0 {
				out = append(out, target(map[string]any{"ip_cidr": cidrs}))
			}
		}
	}

	finalOb := proxyTag
	if rs.Default == ActionDirect {
		finalOb = "direct"
	} else if rs.Default == ActionReject {
		out = append(out, map[string]any{"action": "reject"})
	}
	return out, finalOb
}

func (e *Engine) loadUserRulesLocked() error {
	raw, err := os.ReadFile(e.userRulesPath)
	if err != nil {
		return err
	}
	var rules []Rule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return err
	}
	e.userRules = rules
	return nil
}

func (e *Engine) profileExistsLocked(id ProfileID) bool {
	switch id {
	case ProfileGlobal, ProfileDirect, ProfileRUDirect, ProfileSmart, ProfileCustom:
		return true
	}
	_, ok := e.providerProfiles[id]
	return ok
}

func (e *Engine) rebuildActiveRuleSetLocked() {
	if pp, ok := e.providerProfiles[e.activeProfile]; ok {
		e.activeRuleSet = pp.RuleSet
		e.lru.clear()
		return
	}
	for _, p := range BuiltinProfiles(e.userRules) {
		if p.ID == e.activeProfile {
			e.activeRuleSet = p.RuleSet
			// ProfileGlobal guarantees 100% full-tunnel routing (never inject user direct overrides into Global!).
			// Append user custom overrides only on Smart / RU Direct.
			if e.activeProfile != ProfileGlobal && e.activeProfile != ProfileCustom && e.activeProfile != ProfileDirect && len(e.userRules) > 0 {
				for i, ur := range e.userRules {
					if ur.Priority == 0 {
						ur.Priority = 40
					}
					if ur.ID == "" {
						ur.ID = fmt.Sprintf("user-%d", i+1)
					}
					e.activeRuleSet.Rules = append(e.activeRuleSet.Rules, ur)
				}
				_ = e.activeRuleSet.Normalize()
			}
			e.lru.clear()
			return
		}
	}
	e.activeRuleSet = buildSmartRuleSet()
	e.lru.clear()
}
