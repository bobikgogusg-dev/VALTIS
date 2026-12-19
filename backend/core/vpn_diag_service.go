package core

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

// DiagStepResult represents one verified check in the 9-step VPN connection diagnostic.
type DiagStepResult struct {
	Step   int    `json:"step"`
	Title  string `json:"title"`
	Status string `json:"status"` // "ok" | "warn" | "fail"
	Detail string `json:"detail"`
}

// ExternalVPNWarning reports whether a competing VPN client (e.g. Happ / xray.exe) is active on this host.
type ExternalVPNWarning struct {
	Detected  bool     `json:"detected"`
	Processes []string `json:"processes,omitempty"`
	Adapters  []string `json:"adapters,omitempty"`
	Message   string   `json:"message,omitempty"`
}

// VPN9StepReport is the full live 9-step connection diagnostic report exposed to React UI.
type VPN9StepReport struct {
	Timestamp      string           `json:"timestamp"`
	AllOK          bool             `json:"allOk"`
	Connected      bool             `json:"connected"`
	HappActive     bool             `json:"happActive"`
	HappWarning    string           `json:"happWarning,omitempty"`
	DirectIP       string           `json:"directIp,omitempty"`
	SocksIP        string           `json:"socksIp,omitempty"`
	HTTPProxyIP    string           `json:"httpProxyIp,omitempty"`
	Steps          []DiagStepResult `json:"steps"`
	SingBoxLogTail []string         `json:"singBoxLogTail"`
}

// GetExternalVPNWarning checks running external VPN engines (Happ's xray.exe) and active external TUN adapters
// while ignoring VALTIS's own bundled xray.exe sidecar and idle background happd.exe services.
func (s *CoreService) GetExternalVPNWarning() ExternalVPNWarning {
	s.mu.RLock()
	lister := s.procLister
	s.mu.RUnlock()

	var allProcs []RunningProcess
	if lister != nil {
		allProcs = lister()
	}
	ownXrayPID := 0
	if s.engine != nil {
		ownXrayPID = s.engine.XrayPID()
	}
	adapters := tunnel.DetectActiveExternalTUNAdapters()
	return evaluateExternalVPNWarning(allProcs, adapters, ownXrayPID)
}

func evaluateExternalVPNWarning(allProcs []RunningProcess, adapters []string, ownXrayPID int) ExternalVPNWarning {
	var activeProcs []string
	var idleSupportProcs []string
	seen := map[string]bool{}
	hasExternalXray := false

	for _, p := range allProcs {
		low := strings.ToLower(strings.TrimSpace(p.Name))
		if (low == "xray.exe" || low == "xray") && ownXrayPID > 0 && int(p.PID) == ownXrayPID {
			continue
		}
		label := fmt.Sprintf("%s (PID %d)", p.Name, p.PID)
		if seen[label] {
			continue
		}
		switch low {
		case "xray.exe", "xray":
			seen[label] = true
			hasExternalXray = true
			activeProcs = append(activeProcs, label)
		case "happ.exe", "happ", "happd.exe":
			seen[label] = true
			idleSupportProcs = append(idleSupportProcs, label)
		}
	}

	// Only warn when an external TUN adapter is UP or a competing xray.exe (not ours) is running.
	// Idle Happ GUI / happd.exe service without an active tunnel does NOT intercept traffic.
	if !hasExternalXray && len(adapters) == 0 {
		return ExternalVPNWarning{Detected: false}
	}

	procs := append(idleSupportProcs, activeProcs...)
	parts := make([]string, 0, 2)
	if len(procs) > 0 {
		parts = append(parts, strings.Join(procs, ", "))
	}
	if len(adapters) > 0 {
		parts = append(parts, "TUN: "+strings.Join(adapters, ", "))
	}
	msg := fmt.Sprintf("Обнаружен другой VPN (%s). Отключите его, иначе трафик перехватывается.", strings.Join(parts, " · "))
	if len(adapters) > 0 {
		msg = fmt.Sprintf("Активен туннель другого VPN (%s). Выключите тумблер в Happ и закройте его в системном трее (ПКМ -> Выход), иначе трафик перехватывается.", strings.Join(parts, " · "))
	}
	return ExternalVPNWarning{
		Detected:  true,
		Processes: procs,
		Adapters:  adapters,
		Message:   msg,
	}
}

// RunVPN9StepDiagnostics runs the complete 9-step live VPN diagnostic directly on the host machine.
func (s *CoreService) RunVPN9StepDiagnostics() VPN9StepReport {
	st := s.GetTunnelStatus()
	coreStatus := s.engine.Status()
	connected := coreStatus.State == state.StateConnected
	warn := s.GetExternalVPNWarning()

	socksPort := st.Config.SOCKS5Port
	if socksPort <= 0 {
		socksPort = 20808
	}
	httpPort := st.Config.HTTPPort
	if httpPort <= 0 {
		httpPort = 20809
	}
	if p, ok := st.ActivePorts["socks5"]; ok && p > 0 {
		socksPort = p
	}
	if p, ok := st.ActivePorts["http"]; ok && p > 0 {
		httpPort = p
	}

	steps := make([]DiagStepResult, 0, 9)

	// Step 1: Happ / xray.exe process & ports 10808/10809
	happPortsBusy := []string{}
	for _, hp := range []int{10808, 10809} {
		if tunnel.CheckPortFree("127.0.0.1", hp) != nil {
			happPortsBusy = append(happPortsBusy, strconv.Itoa(hp))
		}
	}
	if len(warn.Processes) > 0 || len(happPortsBusy) > 0 {
		det := []string{}
		if len(warn.Processes) > 0 {
			det = append(det, "Процессы: "+strings.Join(warn.Processes, ", "))
		}
		if len(happPortsBusy) > 0 {
			det = append(det, "Заняты порты Happ: "+strings.Join(happPortsBusy, ", "))
		}
		steps = append(steps, DiagStepResult{
			Step:   1,
			Title:  "Сторонний VPN (Happ / xray.exe)",
			Status: "warn",
			Detail: strings.Join(det, " | ") + ". Отключите другой VPN перед тестом VALTIS.",
		})
	} else {
		steps = append(steps, DiagStepResult{
			Step:   1,
			Title:  "Сторонний VPN (Happ / xray.exe)",
			Status: "ok",
			Detail: "Конфликтующие процессы Happ/xray не обнаружены, порты 10808/10809 свободны.",
		})
	}

	// Step 2: Conflicting TUN adapters
	if len(warn.Adapters) > 0 {
		steps = append(steps, DiagStepResult{
			Step:   2,
			Title:  "Активные TUN-адаптеры ОС",
			Status: "warn",
			Detail: fmt.Sprintf("Активен адаптер %s (может перехватывать весь системный трафик).", strings.Join(warn.Adapters, ", ")),
		})
	} else {
		steps = append(steps, DiagStepResult{
			Step:   2,
			Title:  "Активные TUN-адаптеры ОС",
			Status: "ok",
			Detail: "Конфликтующих TUN-адаптеров не обнаружено.",
		})
	}

	// Step 3: VALTIS local SOCKS5 & HTTP ports
	socksListening := tunnel.CheckPortFree("127.0.0.1", socksPort) != nil
	httpListening := tunnel.CheckPortFree("127.0.0.1", httpPort) != nil
	if connected {
		needSocks := st.ActiveMode == tunnel.ModeSOCKS5 || (st.ActiveMode == tunnel.ModeMixed && st.Config.Mixed.EnableSOCKS5)
		needHTTP := st.ActiveMode == tunnel.ModeHTTP || st.ActiveMode == tunnel.ModeSystemProxy || (st.ActiveMode == tunnel.ModeMixed && (st.Config.Mixed.EnableHTTP || st.Config.Mixed.EnableSystemProxy))
		portOK := (!needSocks || socksListening) && (!needHTTP || httpListening)
		status := "ok"
		if !portOK {
			status = "fail"
		}
		steps = append(steps, DiagStepResult{
			Step:   3,
			Title:  fmt.Sprintf("Порты VALTIS (SOCKS5 :%d, HTTP :%d)", socksPort, httpPort),
			Status: status,
			Detail: fmt.Sprintf("SOCKS5 :%d listen=%v | HTTP :%d listen=%v", socksPort, socksListening, httpPort, httpListening),
		})
	} else {
		status := "ok"
		if socksListening || httpListening {
			status = "warn"
		}
		steps = append(steps, DiagStepResult{
			Step:   3,
			Title:  fmt.Sprintf("Порты VALTIS (SOCKS5 :%d, HTTP :%d)", socksPort, httpPort),
			Status: status,
			Detail: fmt.Sprintf("VPN отключен. SOCKS5 :%d занят=%v | HTTP :%d занят=%v", socksPort, socksListening, httpPort, httpListening),
		})
	}

	// Step 4: Embedded sing-box core status
	if connected {
		steps = append(steps, DiagStepResult{
			Step:   4,
			Title:  "Встроенное ядро sing-box",
			Status: "ok",
			Detail: fmt.Sprintf("CONNECTED (профиль: %s, протокол: %s, режим: %s)", s.engine.Metrics().ActiveProfile, s.engine.Metrics().Protocol, st.ActiveMode),
		})
	} else {
		errTxt := s.engine.Metrics().LastError
		det := fmt.Sprintf("Состояние: %s (нажмите «Подключить» на главном экране)", coreStatus.State)
		if errTxt != "" {
			det += " | Последняя ошибка: " + errTxt
		}
		steps = append(steps, DiagStepResult{
			Step:   4,
			Title:  "Встроенное ядро sing-box",
			Status: "fail",
			Detail: det,
		})
	}

	// Step 5: Live SOCKS5 probe (127.0.0.1:<socksPort> -> ifconfig.me/ip)
	var socksIP string
	if socksListening {
		ip, elapsed, err := fetchIPViaSOCKS5(fmt.Sprintf("127.0.0.1:%d", socksPort), 5*time.Second)
		if err == nil && ip != "" {
			socksIP = ip
			steps = append(steps, DiagStepResult{
				Step:   5,
				Title:  fmt.Sprintf("SOCKS5 туннель (127.0.0.1:%d)", socksPort),
				Status: "ok",
				Detail: fmt.Sprintf("Отвечает: внешний IP %s (%dms)", ip, elapsed.Milliseconds()),
			})
		} else {
			steps = append(steps, DiagStepResult{
				Step:   5,
				Title:  fmt.Sprintf("SOCKS5 туннель (127.0.0.1:%d)", socksPort),
				Status: "fail",
				Detail: fmt.Sprintf("Ошибка запроса через SOCKS5: %v", err),
			})
		}
	} else {
		steps = append(steps, DiagStepResult{
			Step:   5,
			Title:  fmt.Sprintf("SOCKS5 туннель (127.0.0.1:%d)", socksPort),
			Status: "fail",
			Detail: "Порт SOCKS5 не слушается (VPN не подключен или SOCKS5 выключен).",
		})
	}

	// Step 6: Live HTTP proxy probe (127.0.0.1:<httpPort> -> https://ifconfig.me/ip)
	var httpIP string
	if httpListening {
		ip, elapsed, err := fetchIPViaHTTPProxy(fmt.Sprintf("127.0.0.1:%d", httpPort), 5*time.Second)
		if err == nil && ip != "" {
			httpIP = ip
			steps = append(steps, DiagStepResult{
				Step:   6,
				Title:  fmt.Sprintf("HTTP прокси (127.0.0.1:%d)", httpPort),
				Status: "ok",
				Detail: fmt.Sprintf("Отвечает: внешний IP %s (%dms)", ip, elapsed.Milliseconds()),
			})
		} else {
			steps = append(steps, DiagStepResult{
				Step:   6,
				Title:  fmt.Sprintf("HTTP прокси (127.0.0.1:%d)", httpPort),
				Status: "fail",
				Detail: fmt.Sprintf("Ошибка запроса через HTTP прокси: %v", err),
			})
		}
	} else {
		steps = append(steps, DiagStepResult{
			Step:   6,
			Title:  fmt.Sprintf("HTTP прокси (127.0.0.1:%d)", httpPort),
			Status: "fail",
			Detail: "Порт HTTP прокси не слушается.",
		})
	}

	// Step 7: Live Windows WinINET System Proxy check
	winEnabled, winServer, winErr := tunnel.ReadSystemProxyState()
	wantServer := fmt.Sprintf("127.0.0.1:%d", httpPort)
	if winErr != nil {
		steps = append(steps, DiagStepResult{
			Step:   7,
			Title:  "Системный прокси Windows (WinINET)",
			Status: "warn",
			Detail: fmt.Sprintf("Не удалось прочитать WinINET: %v", winErr),
		})
	} else if connected && st.Config.UsesSystemProxy() {
		if winEnabled && strings.Contains(winServer, wantServer) {
			steps = append(steps, DiagStepResult{
				Step:   7,
				Title:  "Системный прокси Windows (WinINET)",
				Status: "ok",
				Detail: fmt.Sprintf("ProxyEnable=1, ProxyServer=%s (совпадает с VALTIS)", winServer),
			})
		} else {
			steps = append(steps, DiagStepResult{
				Step:   7,
				Title:  "Системный прокси Windows (WinINET)",
				Status: "fail",
				Detail: fmt.Sprintf("Ожидалось %s, но в Windows сейчас ProxyEnable=%v ProxyServer=%q (возможно перезаписал другой VPN)", wantServer, winEnabled, winServer),
			})
		}
	} else {
		steps = append(steps, DiagStepResult{
			Step:   7,
			Title:  "Системный прокси Windows (WinINET)",
			Status: "ok",
			Detail: fmt.Sprintf("ProxyEnable=%v, ProxyServer=%q (System Proxy не активен в текущем состоянии)", winEnabled, winServer),
		})
	}

	// Step 8: External IP comparison (direct vs tunnel)
	directIP, _, _ := fetchDirectIP(4 * time.Second)
	proxyIP := httpIP
	if proxyIP == "" {
		proxyIP = socksIP
	}
	if proxyIP != "" {
		if directIP != "" && proxyIP != directIP {
			steps = append(steps, DiagStepResult{
				Step:   8,
				Title:  "Внешний IP через туннель",
				Status: "ok",
				Detail: fmt.Sprintf("Туннель IP: %s (отличается от прямого %s)", proxyIP, directIP),
			})
		} else {
			steps = append(steps, DiagStepResult{
				Step:   8,
				Title:  "Внешний IP через туннель",
				Status: "ok",
				Detail: fmt.Sprintf("Туннель IP: %s (прямой канал: %s)", proxyIP, firstNonEmpty(directIP, "н/д")),
			})
		}
	} else {
		steps = append(steps, DiagStepResult{
			Step:   8,
			Title:  "Внешний IP через туннель",
			Status: "fail",
			Detail: fmt.Sprintf("Нет выхода через прокси (прямой IP: %s)", firstNonEmpty(directIP, "н/д")),
		})
	}

	// Step 9: sing-box error log inspection
	allLogs := s.engine.GetLogs()
	tail := allLogs
	if len(tail) > 15 {
		tail = tail[len(tail)-15:]
	}
	var errHits []string
	for _, line := range tail {
		low := strings.ToLower(line)
		if strings.Contains(low, "outbound") && strings.Contains(low, "error") ||
			strings.Contains(low, "dns") && strings.Contains(low, "error") ||
			strings.Contains(low, "tls handshake") ||
			strings.Contains(low, "[err]") ||
			strings.Contains(low, "/err]") {
			errHits = append(errHits, line)
		}
	}
	if len(errHits) > 0 {
		steps = append(steps, DiagStepResult{
			Step:   9,
			Title:  "Лог ядра sing-box",
			Status: "warn",
			Detail: fmt.Sprintf("Найдено ошибок в последних логах: %d (последняя: %s)", len(errHits), errHits[len(errHits)-1]),
		})
	} else {
		steps = append(steps, DiagStepResult{
			Step:   9,
			Title:  "Лог ядра sing-box",
			Status: "ok",
			Detail: fmt.Sprintf("Критических ошибок outbound/DNS/TLS нет (строк в буфере: %d)", len(allLogs)),
		})
	}

	allOK := true
	for _, stp := range steps {
		if stp.Status == "fail" {
			allOK = false
			break
		}
	}

	return VPN9StepReport{
		Timestamp:      time.Now().Format("15:04:05"),
		AllOK:          allOK,
		Connected:      connected,
		HappActive:     warn.Detected,
		HappWarning:    warn.Message,
		DirectIP:       directIP,
		SocksIP:        socksIP,
		HTTPProxyIP:    httpIP,
		Steps:          steps,
		SingBoxLogTail: tail,
	}
}

func fetchIPViaHTTPProxy(proxyAddr string, timeout time.Duration) (string, time.Duration, error) {
	pURL, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		return "", 0, err
	}
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(pURL),
			DisableKeepAlives: true,
		},
	}
	start := time.Now()
	resp, err := client.Get("https://api.ipify.org")
	if err != nil {
		resp, err = client.Get("http://ifconfig.me/ip")
		if err != nil {
			return "", time.Since(start), err
		}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	return strings.TrimSpace(string(body)), time.Since(start), nil
}

func fetchIPViaSOCKS5(socksAddr string, timeout time.Duration) (string, time.Duration, error) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", socksAddr, timeout)
	if err != nil {
		return "", time.Since(start), err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// RFC 1928 Greeting: VER=5, NMETHODS=1, NO AUTH
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return "", time.Since(start), err
	}
	greet := make([]byte, 2)
	if _, err := io.ReadFull(conn, greet); err != nil || greet[0] != 0x05 || greet[1] != 0x00 {
		return "", time.Since(start), fmt.Errorf("socks5 greeting failed: %v", err)
	}

	// RFC 1928 CONNECT DOMAIN api.ipify.org:80 (remote DNS resolution through tunnel!)
	host := "api.ipify.org"
	req := make([]byte, 0, 7+len(host))
	req = append(req, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
	req = append(req, []byte(host)...)
	req = append(req, 0x00, 80)
	if _, err := conn.Write(req); err != nil {
		return "", time.Since(start), err
	}
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(conn, hdr); err != nil || hdr[1] != 0x00 {
		return "", time.Since(start), fmt.Errorf("socks5 connect failed (rep=%d err=%v)", hdr[1], err)
	}
	// Drain bound address according to ATYP
	switch hdr[3] {
	case 0x01:
		_, _ = io.ReadFull(conn, make([]byte, 6))
	case 0x03:
		lb := make([]byte, 1)
		_, _ = io.ReadFull(conn, lb)
		_, _ = io.ReadFull(conn, make([]byte, int(lb[0])+2))
	case 0x04:
		_, _ = io.ReadFull(conn, make([]byte, 18))
	}

	httpReq := "GET / HTTP/1.1\r\nHost: api.ipify.org\r\nConnection: close\r\n\r\n"
	if _, err := conn.Write([]byte(httpReq)); err != nil {
		return "", time.Since(start), err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return "", time.Since(start), err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	return strings.TrimSpace(string(body)), time.Since(start), nil
}

func fetchDirectIP(timeout time.Duration) (string, time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil, // Bypass WinINET system proxy
			DisableKeepAlives: true,
		},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org", nil)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return "", time.Since(start), err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	return strings.TrimSpace(string(body)), time.Since(start), nil
}

// ShieldSummary reports live ON/OFF transition safety, TLS handshake camouflage, and TSPU 16KB anti-throttling state.
type ShieldSummary struct {
	TransitionGuard  bool   `json:"transitionGuard"`  // Always true: fail-closed WinINET rollback + shutdown signal trap + WFP order
	HandshakeShield  bool   `json:"handshakeShield"`  // uTLS + TLS ClientHello Fragment + TFO off
	Anti16KBGuard    bool   `json:"anti16kbGuard"`    // TLS Record Fragmentation + first-16KB burst protection
	FragmentMode     string `json:"fragmentMode"`     // "off" | "stealth" | "aggressive"
	UTLSFingerprint  string `json:"utlsFingerprint"`  // "chrome" | "firefox" | "safari" | "randomized"
	PaddingBudgetPct int    `json:"paddingBudgetPct"` // 0..30%
	KillSwitchOn     bool   `json:"killSwitchOn"`
	DNSFailClosed    bool   `json:"dnsFailClosed"`
	IPv6Blocked      bool   `json:"ipv6Blocked"`
	SummaryText      string `json:"summaryText"`
}

// GetShieldSummary returns the live active protection status for UI dashboards.
func (s *CoreService) GetShieldSummary() ShieldSummary {
	s.mu.RLock()
	pt := s.packetTuning
	ks := s.settings.KillSwitch
	s.mu.RUnlock()

	lp := s.GetLeakPolicy()
	parts := []string{"ON/OFF Guard"}
	if pt.HandshakeShield {
		parts = append(parts, "uTLS+Fragment")
	}
	if pt.Anti16KBGuard {
		parts = append(parts, "16KB Split")
	}
	if lp.EnforceDNSFailClosed {
		parts = append(parts, "DNS Fail-Closed")
	}
	return ShieldSummary{
		TransitionGuard:  true,
		HandshakeShield:  pt.HandshakeShield,
		Anti16KBGuard:    pt.Anti16KBGuard,
		FragmentMode:     pt.Fragmentation,
		UTLSFingerprint:  pt.UTLSFingerprint,
		PaddingBudgetPct: int(pt.PaddingBudget*100 + 0.5),
		KillSwitchOn:     ks,
		DNSFailClosed:    lp.EnforceDNSFailClosed,
		IPv6Blocked:      lp.BlockUntunneledIPv6,
		SummaryText:      strings.Join(parts, " · "),
	}
}

// SetAntiTSPUShield toggles TLS Handshake Shield (uTLS + ClientHello Fragment) and TSPU 16KB Record Split
// with instant hot-reload when connected.
func (s *CoreService) SetAntiTSPUShield(handshakeShield, anti16KB bool, fragmentMode string) ShieldSummary {
	s.mu.Lock()
	next := s.packetTuning
	next.HandshakeShield = handshakeShield
	next.Anti16KBGuard = anti16KB
	if strings.TrimSpace(fragmentMode) != "" {
		next.Fragmentation = fragmentMode
	}
	s.mu.Unlock()
	_, _ = s.UpdatePacketTuning(next)
	return s.GetShieldSummary()
}
