package provider

import (
	"errors"
	"net/url"
	"strings"
)

// ResolveSubscriptionURL substitutes `{uuid}` inside a provider subscription URL template.
func ResolveSubscriptionURL(template, uuid string) (string, error) {
	tmpl := strings.TrimSpace(template)
	if tmpl == "" {
		return "", errors.New("provider: empty subscription_url template")
	}
	if strings.Contains(tmpl, "{uuid}") {
		cleanUUID := strings.TrimSpace(uuid)
		if cleanUUID == "" {
			return "", errors.New("provider: uuid is required for subscription_url template")
		}
		tmpl = strings.ReplaceAll(tmpl, "{uuid}", url.PathEscape(cleanUUID))
	}
	u, err := url.Parse(tmpl)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("provider: resolved subscription_url must be a valid http(s) URL")
	}
	return tmpl, nil
}
