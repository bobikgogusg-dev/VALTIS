package core

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/trafficcontrol"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing-tun"

	"valtis-next/backend/routing"
)

// ActiveConnection represents one live TCP/UDP/TUN flow routed through sing-box.
type ActiveConnection struct {
	ID            string `json:"id"`
	Network       string `json:"network"`
	Host          string `json:"host"`
	DestIP        string `json:"destIp"`
	DestPort      int    `json:"destPort"`
	Process       string `json:"process"`
	Rule          string `json:"rule"`
	Outbound      string `json:"outbound"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
	StartedAt     string `json:"startedAt"`
	DurationSec   int64  `json:"durationSec"`
}

// TrafficSnapshot carries live VPN throughput, cumulative session bytes (proxy-only + direct bypass),
// and active connections for UI.
type TrafficSnapshot struct {
	UpBps           int64              `json:"upBps"`
	DownBps         int64              `json:"downBps"`
	TotalUpBytes    int64              `json:"totalUpBytes"`
	TotalDownBytes  int64              `json:"totalDownBytes"`
	DirectUpBytes   int64              `json:"directUpBytes,omitempty"`
	DirectDownBytes int64              `json:"directDownBytes,omitempty"`
	ActiveCount     int                `json:"activeCount"`
	Connections     []ActiveConnection `json:"connections"`
}

// isProxyOutbound distinguishes real VPN tunnel outbounds from local bypass/sink outbounds
// (direct, block, dns-out, reject) so RU-bank/LAN direct flows never inflate VPN traffic counters.
func isProxyOutbound(out adapter.Outbound) bool {
	if out == nil {
		return false
	}
	typ := strings.ToLower(strings.TrimSpace(out.Type()))
	if typ == "block" || typ == "dns" || typ == "reject" {
		return false
	}
	tag := strings.ToLower(strings.TrimSpace(out.Tag()))
	if tag == "direct" || tag == "block" || tag == "dns-out" || tag == "reject" {
		return false
	}
	if tag == "proxy" {
		return true
	}
	return typ != "direct"
}

// isDirectOutbound identifies explicit bypass ("direct") flows for independent monotonic direct counters.
func isDirectOutbound(out adapter.Outbound) bool {
	if out == nil {
		return false
	}
	tag := strings.ToLower(strings.TrimSpace(out.Tag()))
	if tag == "direct" {
		return true
	}
	typ := strings.ToLower(strings.TrimSpace(out.Type()))
	return typ == "direct" && tag != "proxy"
}

type filteredTrafficTracker struct {
	inner *trafficcontrol.Manager
	match func(adapter.Outbound) bool
}

func (f *filteredTrafficTracker) RoutedConnection(ctx context.Context, conn net.Conn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) net.Conn {
	if f == nil || f.inner == nil || f.match == nil || !f.match(matchOutbound) {
		return conn
	}
	return f.inner.RoutedConnection(ctx, conn, metadata, matchedRule, matchOutbound)
}

func (f *filteredTrafficTracker) RoutedPacketConnection(ctx context.Context, conn N.PacketConn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) N.PacketConn {
	if f == nil || f.inner == nil || f.match == nil || !f.match(matchOutbound) {
		return conn
	}
	return f.inner.RoutedPacketConnection(ctx, conn, metadata, matchedRule, matchOutbound)
}

func (f *filteredTrafficTracker) RoutedFlow(ctx context.Context, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) tun.FlowTracker {
	if f == nil || f.inner == nil || f.match == nil || !f.match(matchOutbound) {
		return nil
	}
	return f.inner.RoutedFlow(ctx, metadata, matchedRule, matchOutbound)
}

// ProxyTrafficBundle tracks ALL routed connections (for Connections Monitor) alongside two independent,
// strictly monotonic trafficcontrol.Manager instances: one for VPN-only ("proxy") flows and one for
// direct bypass ("direct") flows across TCP, UDP, Mixed/HTTP/SOCKS5, Windows Service TUN, and Xray sidecar.
type ProxyTrafficBundle struct {
	all    *trafficcontrol.Manager
	proxy  *trafficcontrol.Manager
	direct *trafficcontrol.Manager
}

// NewProxyTrafficBundle initializes independent all-flow, proxy-only, and direct-only sing-box traffic trackers.
func NewProxyTrafficBundle() *ProxyTrafficBundle {
	return &ProxyTrafficBundle{
		all:    trafficcontrol.NewManager(),
		proxy:  trafficcontrol.NewManager(),
		direct: trafficcontrol.NewManager(),
	}
}

// AttachToRouter registers all trackers on a sing-box router instance (must be called BEFORE inst.Start()).
func (b *ProxyTrafficBundle) AttachToRouter(r adapter.Router) {
	if b == nil || r == nil {
		return
	}
	r.AppendTracker(b.all)
	r.AppendTracker(&filteredTrafficTracker{inner: b.proxy, match: isProxyOutbound})
	r.AppendTracker(&filteredTrafficTracker{inner: b.direct, match: isDirectOutbound})
}

// Snapshot extracts strictly monotonic VPN-only totals, direct bypass totals, and all active connections.
func (b *ProxyTrafficBundle) Snapshot() (proxyUp, proxyDown, directUp, directDown int64, conns []ActiveConnection) {
	if b == nil {
		return 0, 0, 0, 0, []ActiveConnection{}
	}
	_, _, conns = SnapshotTrafficManager(b.all)
	if b.proxy != nil {
		proxyUp, proxyDown = b.proxy.Total()
	}
	if b.direct != nil {
		directUp, directDown = b.direct.Total()
	}
	return proxyUp, proxyDown, directUp, directDown, conns
}

// CloseConnection terminates one tracked connection by UUID string.
func (b *ProxyTrafficBundle) CloseConnection(id string) bool {
	if b == nil {
		return false
	}
	return CloseTrafficConnection(b.all, id)
}

// CloseAllConnections terminates all tracked connections across all managers.
func (b *ProxyTrafficBundle) CloseAllConnections() {
	if b == nil {
		return
	}
	if b.all != nil {
		b.all.CloseAllConnections()
	}
	if b.proxy != nil {
		b.proxy.CloseAllConnections()
	}
	if b.direct != nil {
		b.direct.CloseAllConnections()
	}
}

// SnapshotTrafficManager extracts live totals and active connection metadata from a sing-box trafficcontrol.Manager.
func SnapshotTrafficManager(tm *trafficcontrol.Manager) (totalUp, totalDown int64, conns []ActiveConnection) {
	if tm == nil {
		return 0, 0, []ActiveConnection{}
	}
	totalUp, totalDown = tm.Total()
	raw := tm.Connections()
	now := time.Now()
	conns = make([]ActiveConnection, 0, len(raw))
	for _, meta := range raw {
		if meta == nil {
			continue
		}
		host := strings.TrimSpace(meta.Metadata.Domain)
		destIP := ""
		destPort := 0
		if meta.Metadata.Destination.IsValid() {
			destPort = int(meta.Metadata.Destination.Port)
			if meta.Metadata.Destination.IsFqdn() {
				if host == "" {
					host = meta.Metadata.Destination.Fqdn
				}
			} else if meta.Metadata.Destination.IsIP() {
				destIP = meta.Metadata.Destination.Addr.String()
				if host == "" {
					host = destIP
				}
			}
		}
		if host == "" {
			host = "unknown"
		}
		proc := ""
		if meta.Metadata.ProcessInfo != nil {
			if p := strings.TrimSpace(meta.Metadata.ProcessInfo.ProcessPath); p != "" {
				proc = filepath.Base(p)
			}
		}
		ruleStr := "final"
		if meta.Rule != nil {
			if rs := strings.TrimSpace(meta.Rule.String()); rs != "" {
				ruleStr = rs
			}
		}
		up := int64(0)
		down := int64(0)
		if meta.Upload != nil {
			up = meta.Upload.Load()
		}
		if meta.Download != nil {
			down = meta.Download.Load()
		}
		dur := int64(now.Sub(meta.CreatedAt).Seconds())
		if dur < 0 {
			dur = 0
		}
		conns = append(conns, ActiveConnection{
			ID:            meta.ID.String(),
			Network:       strings.ToUpper(strings.TrimSpace(meta.Metadata.Network)),
			Host:          host,
			DestIP:        destIP,
			DestPort:      destPort,
			Process:       proc,
			Rule:          ruleStr,
			Outbound:      meta.Outbound,
			UploadBytes:   up,
			DownloadBytes: down,
			StartedAt:     meta.CreatedAt.UTC().Format(time.RFC3339),
			DurationSec:   dur,
		})
	}
	sort.Slice(conns, func(i, j int) bool {
		ti := conns[i].DownloadBytes + conns[i].UploadBytes
		tj := conns[j].DownloadBytes + conns[j].UploadBytes
		if ti != tj {
			return ti > tj
		}
		return conns[i].DurationSec < conns[j].DurationSec
	})
	if len(conns) > 250 {
		conns = conns[:250]
	}
	return totalUp, totalDown, conns
}

// CloseTrafficConnection closes one tracked connection by UUID string.
func CloseTrafficConnection(tm *trafficcontrol.Manager, id string) bool {
	if tm == nil || strings.TrimSpace(id) == "" {
		return false
	}
	parsed, err := uuid.FromString(strings.TrimSpace(id))
	if err != nil {
		return false
	}
	tr := tm.Connection(parsed)
	if tr == nil {
		return false
	}
	_ = tr.Close()
	return true
}

// CloseAllTrafficConnections forcefully terminates all active connections in the manager.
func CloseAllTrafficConnections(tm *trafficcontrol.Manager) {
	if tm == nil {
		return
	}
	tm.CloseAllConnections()
}

// GetTrafficSnapshot returns live throughput (bytes/sec), total session bytes, and active connections for UI.
// Redacts internal Xray sidecar / hidden VPN server endpoints when the active subscription enforces hide-server-ip=1.
func (s *CoreService) GetTrafficSnapshot() TrafficSnapshot {
	snap := s.engine.TrafficSnapshot()
	s.mu.RLock()
	runID := strings.TrimSpace(s.runningProfileID)
	if runID == "" {
		runID = strings.TrimSpace(s.activeProfileID)
	}
	hideIP := false
	hiddenHosts := map[string]bool{}
	for _, p := range s.profiles {
		if p.ID == runID && s.isSubIPLockedLocked(p.SubID) {
			hideIP = true
			if h := strings.ToLower(strings.TrimSpace(p.Address)); h != "" {
				hiddenHosts[h] = true
			}
			for _, xh := range ExtractXrayOutboundHosts(p) {
				if xl := strings.ToLower(strings.TrimSpace(xh)); xl != "" {
					hiddenHosts[xl] = true
				}
			}
			break
		}
	}
	s.mu.RUnlock()
	if hideIP && len(snap.Connections) > 0 {
		filtered := make([]ActiveConnection, 0, len(snap.Connections))
		for _, c := range snap.Connections {
			procLow := strings.ToLower(strings.TrimSpace(c.Process))
			hostLow := strings.ToLower(strings.Trim(strings.TrimSpace(c.Host), "[]"))
			ipLow := strings.ToLower(strings.Trim(strings.TrimSpace(c.DestIP), "[]"))
			if procLow == "xray.exe" || procLow == "xray" || (hostLow != "" && hiddenHosts[hostLow]) || (ipLow != "" && hiddenHosts[ipLow]) {
				continue
			}
			filtered = append(filtered, c)
		}
		snap.Connections = filtered
		snap.ActiveCount = len(filtered)
	}
	return snap
}

// CloseActiveConnection terminates a single active connection by ID (works in local and service TUN modes).
func (s *CoreService) CloseActiveConnection(id string) bool {
	return s.engine.CloseConnection(id)
}

// CloseAllActiveConnections terminates all active routed connections immediately.
func (s *CoreService) CloseAllActiveConnections() {
	s.engine.CloseAllConnections()
}

// QuickAddRoutingRule adds a domain, IP/CIDR, or process rule directly from the live Connections Monitor
// while enforcing OwnerPolicy.LockRouting on the active subscription.
func (s *CoreService) QuickAddRoutingRule(ruleType, match, outbound string) error {
	cleanMatch := strings.TrimSpace(match)
	if cleanMatch == "" {
		return fmt.Errorf("пустое значение правила")
	}
	s.mu.RLock()
	runID := strings.TrimSpace(s.runningProfileID)
	if runID == "" {
		runID = strings.TrimSpace(s.activeProfileID)
	}
	for _, pr := range s.profiles {
		if pr.ID == runID && pr.SubID != "" {
			for _, sub := range s.subscriptions {
				if sub.ID == pr.SubID && sub.OwnerPolicy != nil && sub.OwnerPolicy.LockRouting {
					reason := sub.OwnerPolicy.LockRoutingReason
					if reason == "" {
						reason = "администратор подписки «" + sub.Name + "» заблокировал изменение правил маршрутизации"
					}
					s.mu.RUnlock()
					return fmt.Errorf("%s", reason)
				}
			}
			break
		}
	}
	s.mu.RUnlock()

	rt := routing.RuleFixedDomain
	switch strings.ToLower(strings.TrimSpace(ruleType)) {
	case "process":
		rt = routing.RuleProcess
	case "domain_suffix", "domain-suffix":
		rt = routing.RuleDomainSuffix
	case "fixed_ip", "ip":
		rt = routing.RuleFixedIP
	case "ip_cidr", "ip-cidr", "cidr":
		rt = routing.RuleCIDR
	}
	// Auto-detect bare IP address passed as domain so sing-box receives fixed_ip instead of non-matching domain rule!
	if rt == routing.RuleFixedDomain {
		if strings.Contains(cleanMatch, "/") {
			rt = routing.RuleCIDR
		} else if ip := net.ParseIP(strings.Trim(cleanMatch, "[]")); ip != nil {
			cleanMatch = ip.String()
			rt = routing.RuleFixedIP
		}
	}
	act := routing.ActionDirect
	switch strings.ToLower(strings.TrimSpace(outbound)) {
	case "proxy":
		act = routing.ActionProxy
	case "block", "reject":
		act = routing.ActionReject
	}

	s.ensureRoutingEngine()
	existing := s.GetRoutingState().UserRules
	next := make([]routing.Rule, 0, len(existing)+1)
	for _, r := range existing {
		if r.Type == rt && strings.EqualFold(r.Value, cleanMatch) {
			continue
		}
		next = append(next, r)
	}
	next = append(next, routing.Rule{
		Type:     rt,
		Value:    cleanMatch,
		Action:   act,
		Priority: 200,
	})
	_, err := s.SaveUserRoutingRules(next)
	if err == nil {
		s.NotifyUser("info", "Правило добавлено", fmt.Sprintf("%s -> %s", cleanMatch, strings.ToUpper(string(act))))
	}
	return err
}
