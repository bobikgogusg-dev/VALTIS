package core

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"valtis-next/backend/adapt"
	"valtis-next/backend/custom"
	"valtis-next/backend/hwid"
	"valtis-next/backend/probe"
)

// KeySummary exposes subscription expiry, traffic quota, server count, and last update status.
type KeySummary struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Host           string  `json:"host"`
	URL            string  `json:"url"`
	ExpireUnix     int64   `json:"expireUnix"`
	ExpireDate     string  `json:"expireDate"`
	DaysRemaining  int     `json:"daysRemaining"` // -1 if unlimited
	IsExpired      bool    `json:"isExpired"`
	UploadBytes    int64   `json:"uploadBytes"`
	DownloadBytes  int64   `json:"downloadBytes"`
	UsedBytes      int64   `json:"usedBytes"`
	TotalBytes     int64   `json:"totalBytes"`
	UsedPercent    float64 `json:"usedPercent"`
	ServerCount    int     `json:"serverCount"`
	UpdatedAtUnix  int64   `json:"updatedAtUnix"`
	UpdatedAgoText string  `json:"updatedAgoText"`
}

// LocationHealthRow summarizes live status, latency, tags, and history for one location.
type LocationHealthRow struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Protocol       string   `json:"protocol"`
	Address        string   `json:"address"`
	Country        string   `json:"country"`
	Status         string   `json:"status"`                 // "alive" | "inconclusive" | "dead" | "unknown"
	StatusLabel    string   `json:"statusLabel"`            // "работает" | "таймаут (?)" | "недоступна" | "не проверена"
	StatusReason   string   `json:"statusReason,omitempty"` // concrete probe evidence (never claims dead without proof!)
	LatencyMs      int      `json:"latencyMs"`
	LastWorkedText string   `json:"lastWorkedText"`
	Tags           []string `json:"tags"`
	Group          string   `json:"group"`
	SubID          string   `json:"subId,omitempty"`
}

// KeyAndLocationSummary combines subscription key telemetry, location health counts, and 7-day deleted archive.
type KeyAndLocationSummary struct {
	Keys                  []KeySummary             `json:"keys"`
	TotalLocations        int                      `json:"totalLocations"`
	AliveLocations        int                      `json:"aliveLocations"`
	InconclusiveLocations int                      `json:"inconclusiveLocations"`
	DeadLocations         int                      `json:"deadLocations"`
	UnknownLocations      int                      `json:"unknownLocations"`
	DeletedLocations      int                      `json:"deletedLocations"`
	Locations             []LocationHealthRow      `json:"locations"`
	DeletedArchive        []custom.DeletedLocation `json:"deletedArchive"`
	HWID                  string                   `json:"hwid"`
	DeviceLabel           string                   `json:"deviceLabel"`
}

// GetKeyAndLocationSummary computes a unified view of subscription keys, location workability,
// and recoverable deleted locations (PHASE C7).
func (s *CoreService) GetKeyAndLocationSummary() KeyAndLocationSummary {
	return s.buildKeyAndLocationSummary(time.Now())
}

func (s *CoreService) buildKeyAndLocationSummary(now time.Time) KeyAndLocationSummary {
	s.ensureProbeEngine()
	s.ensureAdapt()

	s.mu.Lock()
	s.ensureCustomStoreLocked()
	subs := append([]Subscription(nil), s.subscriptions...)
	profs := append([]Profile(nil), s.profiles...)
	dev := hwid.Get()
	hwidStr := dev.HWID
	devLabel := strings.TrimSpace(dev.DeviceOS + " " + dev.VerOS)
	overrides := s.customStore.AllOverrides()
	deleted := s.customStore.ListDeleted()
	wc := s.workingCache
	orch := s.probeOrch
	s.mu.Unlock()

	fp := adapt.CollectFingerprint("")
	netKey := string(fp.NetworkType)

	// Count profiles per subscription & track owner-enforced + user-selected IP hiding
	subCounts := make(map[string]int, len(subs))
	lockedSubIP := make(map[string]bool, len(subs))
	userHideSubIP := make(map[string]bool, len(subs))
	for _, sub := range subs {
		if sub.HideServerIP {
			lockedSubIP[sub.ID] = true
		} else if sub.Policy != nil && sub.Policy.UserHideServerIP != nil && *sub.Policy.UserHideServerIP {
			userHideSubIP[sub.ID] = true
		}
	}
	for _, p := range profs {
		if p.SubID != "" {
			subCounts[p.SubID]++
		}
	}

	keys := make([]KeySummary, 0, len(subs))
	for _, sub := range subs {
		host := sub.URL
		if u, err := url.Parse(sub.URL); err == nil && u.Host != "" {
			host = u.Host
		}
		used := sub.Upload + sub.Download
		var usedPct float64
		if sub.Total > 0 {
			usedPct = (float64(used) / float64(sub.Total)) * 100
			if usedPct > 100 {
				usedPct = 100
			}
		}
		expireDate := "Без срока"
		daysRem := -1
		expired := false
		if sub.Expire > 0 {
			expTime := time.Unix(sub.Expire, 0)
			expireDate = expTime.Format("02.01.2006")
			diff := expTime.Sub(now)
			if diff <= 0 {
				expired = true
				daysRem = 0
			} else {
				daysRem = int(diff.Hours()/24) + 1
			}
		}
		srvCount := subCounts[sub.ID]
		if srvCount == 0 && sub.ProfileCount > 0 {
			srvCount = sub.ProfileCount
		}
		keys = append(keys, KeySummary{
			ID:             sub.ID,
			Name:           firstNonEmpty(sub.Name, host),
			Host:           host,
			URL:            sub.URL,
			ExpireUnix:     sub.Expire,
			ExpireDate:     expireDate,
			DaysRemaining:  daysRem,
			IsExpired:      expired,
			UploadBytes:    sub.Upload,
			DownloadBytes:  sub.Download,
			UsedBytes:      used,
			TotalBytes:     sub.Total,
			UsedPercent:    usedPct,
			ServerCount:    srvCount,
			UpdatedAtUnix:  sub.UpdatedAt,
			UpdatedAgoText: formatAgoRU(sub.UpdatedAt, now),
		})
	}

	rows := make([]LocationHealthRow, 0, len(profs))
	var alive, inconclusive, dead, unknown int
	for _, p := range profs {
		status := "unknown"
		label := "не проверена"
		statusReason := ""
		lat := p.LatencyMs
		var pr *probe.ProbeResult
		if orch != nil {
			pr = orch.GetResult(p.ID)
		}
		if pr != nil {
			if pr.LatencyMs > 0 {
				lat = pr.LatencyMs
			}
			isPositive := !pr.AutoDisabled &&
				pr.LatencyMs >= 0 &&
				((pr.ProtocolTested && pr.ProtocolWorking) ||
					(!pr.ProtocolTested && (pr.QuickStatus == probe.QuickStatusOK || pr.QuickStatus == probe.QuickStatusDegraded)))
			reasonLow := strings.ToLower(strings.TrimSpace(pr.HealthReason))
			switch {
			case pr.QuickStatus == probe.QuickStatusUnknown:
				status = "unknown"
				label = "не проверена"
			case isPositive:
				status = "alive"
				label = "работает"
				if pr.LatencyMs > 0 {
					statusReason = fmt.Sprintf("подтвержден ответ %d мс", pr.LatencyMs)
				} else {
					statusReason = "узел ответил"
				}
			case probe.IsNonTransportProbeError(pr.HealthReason):
				status = "inconclusive"
				label = "ошибка замера (?)"
				statusReason = fmt.Sprintf("ошибка тестового запроса (%s): не значит, что локация не работает", strings.TrimSpace(pr.HealthReason))
			case !pr.TCPFallbackOK && (pr.AutoDisabled ||
				strings.Contains(reasonLow, "refused") ||
				strings.Contains(reasonLow, "tls_handshake_fail") ||
				strings.Contains(reasonLow, "config_invalid") ||
				strings.Contains(reasonLow, "unsupported_transport") ||
				strings.Contains(reasonLow, "xray_missing")):
				status = "dead"
				label = "недоступна"
				switch {
				case strings.Contains(reasonLow, "refused"):
					statusReason = "отказ соединения (connection refused)"
				case strings.Contains(reasonLow, "tls_handshake_fail"):
					statusReason = "ошибка TLS / REALITY рукопожатия"
				case strings.Contains(reasonLow, "config_invalid"):
					statusReason = "некорректная конфигурация узла"
				case strings.Contains(reasonLow, "unsupported_transport"):
					statusReason = "неподдерживаемый транспорт"
				case strings.Contains(reasonLow, "xray_missing"):
					statusReason = "отсутствует бинарник Xray-core"
				case pr.AutoDisabled || pr.ConsecutiveFails >= 3:
					statusReason = fmt.Sprintf("подтвержденный сбой (%d отказов подряд)", max(3, pr.ConsecutiveFails))
				default:
					statusReason = firstNonEmpty(strings.TrimSpace(pr.HealthReason), "подтвержденный отказ узла")
				}
			default:
				// Timeout / transient / inconclusive probe NEVER marks a working location as "dead"!
				status = "inconclusive"
				label = "таймаут замера (?)"
				if pr.TCPFallbackOK {
					statusReason = "порт сервера доступен, но замер через прокси не успел завершиться"
				} else {
					statusReason = "замер не успел завершиться (не значит, что локация не работает)"
				}
			}
		} else {
			// Without live ProbeResult, never claim a location is dead without proof.
			if lat > 0 {
				status = "alive"
				label = "работает"
				statusReason = fmt.Sprintf("последний ответ %d мс", lat)
			} else if lat < 0 {
				status = "inconclusive"
				label = "не проверена (?)"
				statusReason = "нет свежего результата замера"
			}
		}
		switch status {
		case "alive":
			alive++
		case "inconclusive":
			inconclusive++
		case "dead":
			dead++
		default:
			unknown++
		}

		displayName := p.Name
		var tags []string
		var grp string
		if ov, ok := overrides[p.ID]; ok {
			if strings.TrimSpace(ov.CustomName) != "" {
				displayName = ov.CustomName
			}
			tags = append([]string(nil), ov.Tags...)
			grp = ov.Group
		}
		lastWorked := ""
		if wc != nil {
			lastWorked = wc.LastWorkedLabel(netKey, p.ID)
		}

		addrDisplay := p.Address
		if p.SubID != "" && lockedSubIP[p.SubID] {
			displayName = scrubLockedProfileName(displayName, p.Address)
			addrDisplay = "IP скрыт владельцем"
		} else if p.SubID != "" && userHideSubIP[p.SubID] {
			displayName = scrubLockedProfileName(displayName, p.Address)
			addrDisplay = "IP скрыт"
		}
		rows = append(rows, LocationHealthRow{
			ID:             p.ID,
			Name:           displayName,
			Protocol:       p.Protocol,
			Address:        addrDisplay,
			Country:        p.Country,
			Status:         status,
			StatusLabel:    label,
			StatusReason:   statusReason,
			LatencyMs:      lat,
			LastWorkedText: lastWorked,
			Tags:           tags,
			Group:          grp,
			SubID:          p.SubID,
		})
	}

	// Redact deleted archive entries strictly per-record / per-subscription (HideServerIP or LockExport)
	// without over-masking unrelated manual or unlocked subscription entries.
	lockedSubExport := make(map[string]bool, len(subs))
	for _, sub := range subs {
		if sub.HideServerIP || (sub.OwnerPolicy != nil && sub.OwnerPolicy.LockExport) {
			lockedSubExport[sub.ID] = true
		}
	}
	safeDeleted := make([]custom.DeletedLocation, len(deleted))
	for i, d := range deleted {
		hideIP := d.HideServerIP || (d.SubID != "" && lockedSubIP[d.SubID])
		lockExp := d.LockExport || hideIP || (d.SubID != "" && lockedSubExport[d.SubID])
		if hideIP {
			d.Name = scrubLockedProfileName(d.Name, d.Address)
			d.Address = "IP скрыт владельцем"
			d.Port = 0
		}
		if lockExp {
			d.RawURI = ""
			d.RawXrayJSON = ""
		}
		safeDeleted[i] = d
	}

	return KeyAndLocationSummary{
		Keys:                  keys,
		TotalLocations:        len(profs),
		AliveLocations:        alive,
		InconclusiveLocations: inconclusive,
		DeadLocations:         dead,
		UnknownLocations:      unknown,
		DeletedLocations:      len(safeDeleted),
		Locations:             rows,
		DeletedArchive:        safeDeleted,
		HWID:                  hwidStr,
		DeviceLabel:           devLabel,
	}
}

func formatAgoRU(unixSec int64, now time.Time) string {
	if unixSec <= 0 {
		return "не обновлялась"
	}
	diff := now.Sub(time.Unix(unixSec, 0))
	if diff < time.Minute {
		return "только что"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%d мин назад", int(diff.Minutes()))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%d ч назад", int(diff.Hours()))
	}
	return fmt.Sprintf("%d дн назад", int(diff.Hours()/24))
}
