package provider

import (
	"errors"
	"net/url"
	"strings"
)

// ResolveSubscriptionURL substitutes `{uuid}` inside a provider subscription URL template
// while preventing query/path injection, plaintext HTTP downgrade, and private/loopback SSRF.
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
		if strings.Contains(cleanUUID, "..") || strings.ContainsAny(cleanUUID, "/\\?#\r\n") {
			return "", errors.New("provider: uuid contains forbidden path or query characters")
		}
		tmpl = strings.ReplaceAll(tmpl, "{uuid}", url.QueryEscape(cleanUUID))
	}
	u, err := url.Parse(tmpl)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return "", errors.New("provider: resolved subscription_url must be a valid https URL")
	}
	if isDisallowedProviderHost(u.Hostname()) {
		return "", errors.New("provider: subscription_url targets a disallowed local or private host")
	}
	return tmpl, nil
}
