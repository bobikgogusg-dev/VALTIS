package routing

// ProfileID identifies a named routing preset (built-in or provider-supplied).
type ProfileID string

const (
	ProfileGlobal   ProfileID = "global"
	ProfileDirect   ProfileID = "direct"
	ProfileRUDirect ProfileID = "ru_direct"
	ProfileSmart    ProfileID = "smart"
	ProfileCustom   ProfileID = "custom"
)

// RoutingProfile describes a complete preset selectable in UI or locked by Provider Mode.
type RoutingProfile struct {
	ID          ProfileID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Provider    bool      `json:"provider,omitempty"`
	RuleSet     RuleSet   `json:"ruleSet"`
}

// BuiltinProfiles returns the 5 standard VALTIS_NEXT routing presets:
// Global, Direct, RU Direct, Smart, and Custom.
func BuiltinProfiles(userRules []Rule) []RoutingProfile {
	return []RoutingProfile{
		{
			ID:          ProfileGlobal,
			Name:        "Global",
			Description: "Весь трафик через VPN (кроме локальных сетей)",
			RuleSet:     buildGlobalRuleSet(),
		},
		{
			ID:          ProfileDirect,
			Name:        "Direct",
			Description: "Весь трафик напрямую (обход туннеля)",
			RuleSet:     buildDirectRuleSet(),
		},
		{
			ID:          ProfileRUDirect,
			Name:        "RU Direct",
			Description: "РФ-сайты (банки, Госуслуги, Ozon, WB) напрямую, остальное через VPN",
			RuleSet:     buildRUDirectRuleSet(),
		},
		{
			ID:          ProfileSmart,
			Name:        "Smart",
			Description: "РФ напрямую, заблокированные сервисы через VPN, реклама блокируется",
			RuleSet:     buildSmartRuleSet(),
		},
		{
			ID:          ProfileCustom,
			Name:        "Custom",
			Description: "Пользовательские правила из user-rules.json",
			RuleSet:     buildCustomRuleSet(userRules),
		},
	}
}

func basePrivateRules() []Rule {
	return []Rule{
		{ID: "priv-10", Type: RuleCIDR, Value: "10.0.0.0/8", Action: ActionDirect},
		{ID: "priv-172", Type: RuleCIDR, Value: "172.16.0.0/12", Action: ActionDirect},
		{ID: "priv-192", Type: RuleCIDR, Value: "192.168.0.0/16", Action: ActionDirect},
		{ID: "priv-loop", Type: RuleCIDR, Value: "127.0.0.0/8", Action: ActionDirect},
	}
}

func buildGlobalRuleSet() RuleSet {
	rs := DefaultRuleSet()
	rs.Default = ActionProxy
	rs.Rules = basePrivateRules()
	_ = rs.Normalize()
	return rs
}

func buildDirectRuleSet() RuleSet {
	rs := DefaultRuleSet()
	rs.Default = ActionDirect
	rs.Rules = basePrivateRules()
	_ = rs.Normalize()
	return rs
}

func buildRUDirectRuleSet() RuleSet {
	rs := DefaultRuleSet()
	rs.Default = ActionProxy
	rules := append(basePrivateRules(),
		Rule{ID: "ru-gov", Type: RuleGeosite, Value: "category-gov-ru", Action: ActionDirect},
		Rule{ID: "ru-cat", Type: RuleGeosite, Value: "category-ru", Action: ActionDirect},
		Rule{ID: "ru-tld", Type: RuleDomainSuffix, Value: "ru", Action: ActionDirect},
		Rule{ID: "rf-tld", Type: RuleDomainSuffix, Value: "xn--p1ai", Action: ActionDirect},
		Rule{ID: "ru-ip", Type: RuleGeoIP, Value: "ru", Action: ActionDirect},
	)
	rs.Rules = rules
	_ = rs.Normalize()
	return rs
}

func buildSmartRuleSet() RuleSet {
	rs := DefaultRuleSet()
	rs.Default = ActionProxy
	rules := append(basePrivateRules(),
		// Explicit ad blocking evaluated before RU suffix so ad trackers on .ru are blocked
		Rule{ID: "smart-ads-yandex-mc", Type: RuleDomainSuffix, Value: "mc.yandex.ru", Action: ActionReject, Priority: 250},
		Rule{ID: "smart-ads-yandex-an", Type: RuleDomainSuffix, Value: "an.yandex.ru", Action: ActionReject, Priority: 250},
		Rule{ID: "smart-ads-geosite", Type: RuleGeosite, Value: "category-ads-all", Action: ActionReject, Priority: 260},
		// Blocked services explicitly routed to proxy
		Rule{ID: "smart-blocked", Type: RuleGeosite, Value: "blocked-ru", Action: ActionProxy, Priority: 280},
		// RU banking / gov / marketplaces direct
		Rule{ID: "smart-ru-gov", Type: RuleGeosite, Value: "category-gov-ru", Action: ActionDirect},
		Rule{ID: "smart-ru-cat", Type: RuleGeosite, Value: "category-ru", Action: ActionDirect},
		Rule{ID: "smart-ru-tld", Type: RuleDomainSuffix, Value: "ru", Action: ActionDirect},
		Rule{ID: "smart-rf-tld", Type: RuleDomainSuffix, Value: "xn--p1ai", Action: ActionDirect},
		Rule{ID: "smart-ru-ip", Type: RuleGeoIP, Value: "ru", Action: ActionDirect},
	)
	rs.Rules = rules
	_ = rs.Normalize()
	return rs
}

func buildCustomRuleSet(userRules []Rule) RuleSet {
	rs := DefaultRuleSet()
	rs.Default = ActionProxy
	rules := append(basePrivateRules(), userRules...)
	rs.Rules = rules
	_ = rs.Normalize()
	return rs
}
