package core

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/sagernet/sing-box/common/trafficcontrol"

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

// TrafficSnapshot carries live throughput, cumulative session bytes, and active connections for UI.
type TrafficSnapshot struct {
	UpBps          int64              `json:"upBps"`
	DownBps        int64              `json:"downBps"`
	TotalUpBytes   int64              `json:"totalUpBytes"`
	TotalDownBytes int64              `json:"totalDownBytes"`
	ActiveCount    int                `json:"activeCount"`
	Connections    []ActiveConnection `json:"connections"`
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
func (s *CoreService) GetTrafficSnapshot() TrafficSnapshot {
	return s.engine.TrafficSnapshot()
}

// CloseActiveConnection terminates a single active connection by ID (works in local and service TUN modes).
func (s *CoreService) CloseActiveConnection(id string) bool {
	return s.engine.CloseConnection(id)
}

// CloseAllActiveConnections terminates all active routed connections immediately.
func (s *CoreService) CloseAllActiveConnections() {
	s.engine.CloseAllConnections()
}

// QuickAddRoutingRule adds a domain or process rule directly from the live Connections Monitor
// and hot-reloads the routing engine cleanly.
func (s *CoreService) QuickAddRoutingRule(ruleType, match, outbound string) error {
	cleanMatch := strings.TrimSpace(match)
	if cleanMatch == "" {
		return fmt.Errorf("пустое значение правила")
	}
	rt := routing.RuleFixedDomain
	switch strings.ToLower(strings.TrimSpace(ruleType)) {
	case "process":
		rt = routing.RuleProcess
	case "domain_suffix", "domain-suffix":
		rt = routing.RuleDomainSuffix
	case "ip_cidr", "ip-cidr", "cidr":
		rt = routing.RuleCIDR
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
