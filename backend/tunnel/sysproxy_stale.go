package tunnel

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// ClearStaleLocalhostProxy inspects active OS system proxy settings and disables them ONLY when
// every configured endpoint points to loopback (127.0.0.1 / localhost / ::1) AND none of those
// local ports accept TCP connections (e.g. stale proxy left behind by a closed third-party client).
// Alive local proxies and non-loopback corporate proxies are never modified.
func (m *SystemProxyManager) ClearStaleLocalhostProxy() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.store == nil {
		return "", nil
	}
	snap, err := m.store.Read()
	if err != nil {
		return "", fmt.Errorf("tunnel: failed to read OS system proxy state: %w", err)
	}
	if snap.Enable == 0 {
		return "", nil
	}
	rawServer := strings.TrimSpace(snap.Server)
	if rawServer == "" {
		return "", nil
	}

	if !isDeadLoopbackProxy(rawServer) {
		return "", nil
	}

	// Preserve corporate AutoConfigURL / AutoDetect (PAC/WPAD) while clearing only the dead loopback ProxyServer.
	cleared := snap
	cleared.Enable = 0
	cleared.Server = ""
	if err := m.store.Write(cleared); err != nil {
		return "", fmt.Errorf("tunnel: failed to clear stale localhost proxy %q: %w", rawServer, err)
	}
	return rawServer, nil
}

// isDeadLoopbackProxy returns true when every configured proxy endpoint points to loopback
// and none of those local ports currently accept TCP connections.
func isDeadLoopbackProxy(rawServer string) bool {
	targets, allLoopback := extractLoopbackProxyTargets(strings.TrimSpace(rawServer))
	if !allLoopback || len(targets) == 0 {
		return false
	}
	for _, addr := range targets {
		conn, derr := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			return false
		}
	}
	return true
}

func extractLoopbackProxyTargets(raw string) ([]string, bool) {
	parts := strings.Split(raw, ";")
	seen := make(map[string]bool, len(parts))
	targets := make([]string, 0, len(parts))
	for _, part := range parts {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if eq := strings.IndexByte(entry, '='); eq >= 0 {
			entry = strings.TrimSpace(entry[eq+1:])
		}
		for _, prefix := range []string{"http://", "https://", "socks5://", "socks://"} {
			if strings.HasPrefix(strings.ToLower(entry), prefix) {
				entry = entry[len(prefix):]
				break
			}
		}
		if slash := strings.IndexByte(entry, '/'); slash >= 0 {
			entry = entry[:slash]
		}
		host, port, err := net.SplitHostPort(entry)
		if err != nil || strings.TrimSpace(port) == "" {
			return nil, false
		}
		if !isLoopbackHost(host) {
			return nil, false
		}
		norm := net.JoinHostPort(host, port)
		if !seen[norm] {
			seen[norm] = true
			targets = append(targets, norm)
		}
	}
	return targets, len(targets) > 0
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.Trim(host, "[]"))
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
