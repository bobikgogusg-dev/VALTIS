package core

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"valtis-next/backend/packet"
	"valtis-next/backend/protocols/aegis"
)

// RequiresXrayCore reports whether a profile uses Xray-specific transports or encryption
// (e.g. XHTTP / SplitHTTP, VLESS ML-KEM-768, or VALTIS-Aegis XHTTP/CDN gears) not natively supported by sing-box.
func RequiresXrayCore(p Profile) bool {
	if strings.EqualFold(p.Protocol, aegis.TypeName) || strings.EqualFold(p.Protocol, aegis.TypeAlias) {
		if cfg, err := aegis.ParseURI(p.RawURI); err == nil {
			// Only engage Xray sidecar for real remote endpoints with XHTTP/CDN gears when xray.exe exists.
			if aegis.UsesXraySidecar(cfg, cfg.ActiveGear) && FindXrayBinary() != "" {
				return true
			}
		}
		return false
	}
	if raw := strings.TrimSpace(p.RawURI); raw != "" {
		if u, err := url.Parse(raw); err == nil {
			q := u.Query()
			typ := strings.ToLower(strings.TrimSpace(q.Get("type")))
			if typ == "xhttp" || typ == "splithttp" {
				return true
			}
			enc := strings.ToLower(strings.TrimSpace(q.Get("encryption")))
			if strings.EqualFold(u.Scheme, "vless") && enc != "" && enc != "none" {
				return true
			}
		}
	}
	if p.Outbound != nil {
		if tr, ok := p.Outbound["transport"].(map[string]any); ok {
			t, _ := tr["type"].(string)
			tl := strings.ToLower(strings.TrimSpace(t))
			if tl == "xhttp" || tl == "splithttp" {
				return true
			}
		}
		if enc, _ := p.Outbound["encryption"].(string); strings.EqualFold(p.Protocol, "vless") && enc != "" && !strings.EqualFold(enc, "none") {
			return true
		}
	}
	return false
}

// FindXrayBinary locates the bundled official xray.exe next to the executable (strictly verified for PE arch).
// In production builds, untrusted CWD and PATH directories are NEVER searched to block executable hijacking.
func FindXrayBinary() string {
	binName := "xray"
	if runtime.GOOS == "windows" {
		binName = "xray.exe"
	}
	candidates := make([]string, 0, 8)
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "core", binName),
			filepath.Join(dir, binName),
		)
		if runtime.GOOS == "darwin" {
			// Standard macOS .app bundle layout: Contents/MacOS/ValtisNext -> Contents/Resources/core/xray
			candidates = append(candidates,
				filepath.Join(dir, "..", "Resources", "core", binName),
				filepath.Join(dir, "..", "Resources", binName),
			)
		} else if runtime.GOOS == "linux" {
			// Standard Linux .deb/.rpm/.AppImage package layouts
			candidates = append(candidates,
				filepath.Join(dir, "..", "lib", "valtis", "core", binName),
				"/usr/lib/valtis/core/"+binName,
			)
		}
	}
	if allowDevXrayLookup {
		if wd, err := os.Getwd(); err == nil {
			cur := wd
			for i := 0; i < 4; i++ {
				candidates = append(candidates,
					filepath.Join(cur, "build", "windows", "xray", runtime.GOARCH, binName),
					filepath.Join(cur, "core", binName),
					filepath.Join(cur, "bin", "core", binName),
				)
				parent := filepath.Dir(cur)
				if parent == cur {
					break
				}
				cur = parent
			}
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Size() > 0 {
			if VerifyPEArchMatch(c) == nil {
				return c
			}
		}
	}
	if allowDevXrayLookup {
		if p, err := exec.LookPath(binName); err == nil && VerifyPEArchMatch(p) == nil {
			return p
		}
	}
	return ""
}

// BuildXrayConfigJSON builds a valid Xray-core JSON config (compatible wrapper without auth).
func BuildXrayConfigJSON(p Profile, socksPort int) ([]byte, error) {
	return BuildXrayConfigJSONWithAuth(p, socksPort, "", "")
}

// BuildXrayConfigJSONWithAuth builds a hardened Xray-core JSON config with per-launch SOCKS5 authentication
// (blocking local spyware hijack of loopback Xray), strict TLS verification (ignoring untrusted allowInsecure=1),
// and real Xray TLS ClientHello fragmentation when configured on VALTIS-Aegis.
func BuildXrayConfigJSONWithAuth(p Profile, socksPort int, socksUser, socksPass string) ([]byte, error) {
	return BuildXrayConfigJSONWithOptions(p, socksPort, socksUser, socksPass, nil)
}

// BuildXrayConfigJSONWithOptions builds a hardened Xray-core JSON config applying per-subscription / global
// packet.TuningConfig (HandshakeShield, Anti16KBGuard, Fragmentation, XHTTP 16KB padding, REALITY-safe 1-3 packet split).
func BuildXrayConfigJSONWithOptions(p Profile, socksPort int, socksUser, socksPass string, tuning *packet.TuningConfig) ([]byte, error) {
	if socksPort <= 0 {
		return nil, errors.New("xray: invalid socks port")
	}
	raw := strings.TrimSpace(p.RawURI)
	if raw == "" {
		return nil, errors.New("xray: profile missing raw URI")
	}
	var aegisFrag aegis.TLSFragmentConfig
	if strings.HasPrefix(strings.ToLower(raw), aegis.URIScheme) || strings.HasPrefix(strings.ToLower(raw), aegis.AliasURIScheme) {
		cfg, err := aegis.ParseURI(raw)
		if err != nil {
			return nil, fmt.Errorf("xray: parse aegis uri: %w", err)
		}
		effCfg, _ := cfg.EffectiveConfig()
		aegisFrag = effCfg.TLSFragment
		vlessURI, err := aegis.BuildXrayClientURI(effCfg, effCfg.ActiveGear)
		if err != nil {
			return nil, fmt.Errorf("xray: build aegis xhttp uri: %w", err)
		}
		raw = vlessURI
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("xray: parse uri: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "vless") {
		return nil, fmt.Errorf("xray: unsupported scheme %q for xray sidecar", u.Scheme)
	}
	uid := strings.TrimSpace(u.User.Username())
	host := strings.TrimSpace(u.Hostname())
	port := parsePortOr(u.Port(), 443)
	if uid == "" || host == "" {
		return nil, errors.New("xray: missing uuid or server host")
	}

	q := u.Query()
	enc := strings.TrimSpace(q.Get("encryption"))
	if enc == "" {
		enc = "none"
	}
	flow := strings.TrimSpace(q.Get("flow"))
	network := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if network == "" {
		network = "tcp"
	}
	if network == "splithttp" {
		network = "xhttp"
	}
	security := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if security == "" {
		security = "none"
	}
	sni := strings.TrimSpace(q.Get("sni"))
	if sni == "" {
		sni = host
	}
	fp := strings.TrimSpace(q.Get("fp"))
	if fp == "" {
		if tuning != nil && strings.TrimSpace(tuning.UTLSFingerprint) != "" {
			fp = strings.TrimSpace(tuning.UTLSFingerprint)
		} else {
			fp = "chrome"
		}
	}

	streamSettings := map[string]any{
		"network":  network,
		"security": security,
	}

	switch security {
	case "tls":
		tlsCfg := map[string]any{
			"serverName":  sni,
			"fingerprint": fp,
		}
		if alpn := splitCSV(q.Get("alpn")); len(alpn) > 0 {
			tlsCfg["alpn"] = alpn
		}
		// Hardened: ignore untrusted allowInsecure=1 from imported URIs to prevent MITM downgrade.
		tlsCfg["allowInsecure"] = false
		streamSettings["tlsSettings"] = tlsCfg
	case "reality":
		streamSettings["realitySettings"] = map[string]any{
			"serverName":  sni,
			"fingerprint": fp,
			"publicKey":   strings.TrimSpace(q.Get("pbk")),
			"shortId":     strings.TrimSpace(q.Get("sid")),
			"spiderX":     strings.TrimSpace(q.Get("spx")),
		}
	}

	switch network {
	case "xhttp":
		xhttpCfg := map[string]any{
			"path": strings.TrimSpace(q.Get("path")),
		}
		if xhttpCfg["path"] == "" {
			xhttpCfg["path"] = "/"
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			xhttpCfg["host"] = h
		}
		if m := strings.TrimSpace(q.Get("mode")); m != "" {
			xhttpCfg["mode"] = m
		}
		if extraRaw := strings.TrimSpace(q.Get("extra")); extraRaw != "" {
			var extraObj any
			if json.Unmarshal([]byte(extraRaw), &extraObj) == nil {
				xhttpCfg["extra"] = extraObj
			}
		}
		// Apply TSPU 16KB XHTTP padding obfuscation when Anti16KBGuard + XHTTPPadding are enabled
		// without clobbering existing author extra fields (e.g. xmux / downloadSettings).
		if tuning != nil && tuning.Anti16KBGuard && tuning.XHTTPPadding {
			var extraMap map[string]any
			if existing, ok := xhttpCfg["extra"].(map[string]any); ok {
				extraMap = existing
			} else {
				extraMap = map[string]any{}
			}
			if _, hasPad := extraMap["xPaddingBytes"]; !hasPad {
				extraMap["xPaddingBytes"] = "100-1000"
			}
			if _, hasObfs := extraMap["xPaddingObfsMode"]; !hasObfs {
				extraMap["xPaddingObfsMode"] = true
			}
			xhttpCfg["extra"] = extraMap
		}
		streamSettings["xhttpSettings"] = xhttpCfg
	case "ws":
		wsCfg := map[string]any{"path": q.Get("path")}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			wsCfg["host"] = h
		}
		streamSettings["wsSettings"] = wsCfg
	case "grpc":
		streamSettings["grpcSettings"] = map[string]any{
			"serviceName": q.Get("serviceName"),
		}
	}

	userObj := map[string]any{
		"id":         uid,
		"encryption": enc,
	}
	if flow != "" && network == "tcp" {
		userObj["flow"] = flow
	}

	socksSettings := map[string]any{
		"auth": "noauth",
		"udp":  true,
	}
	if strings.TrimSpace(socksUser) != "" && strings.TrimSpace(socksPass) != "" {
		socksSettings["auth"] = "password"
		socksSettings["accounts"] = []map[string]any{
			{"user": socksUser, "pass": socksPass},
		}
	}

	outbounds := []map[string]any{
		{
			"tag":      "proxy",
			"protocol": "vless",
			"settings": map[string]any{
				"vnext": []map[string]any{
					{
						"address": host,
						"port":    port,
						"users":   []map[string]any{userObj},
					},
				},
			},
			"streamSettings": streamSettings,
		},
		{
			"tag":      "direct",
			"protocol": "freedom",
		},
	}
	// Resolve Xray freedom TLS/TCP fragmentation from either VALTIS-Aegis or active per-subscription/global PacketTuning.
	aegisMode := strings.ToLower(strings.TrimSpace(aegisFrag.Mode))
	wantFrag := aegisMode == "stealth" || aegisMode == "disorder" || aegisMode == "aggressive"
	fragLen := strings.TrimSpace(aegisFrag.LengthRange)
	fragInt := strings.TrimSpace(aegisFrag.IntervalRange)
	packetsMode := "auto"
	isAggressive := aegisMode == "aggressive"
	anti16KB := false

	if tuning != nil {
		tMode := strings.ToLower(strings.TrimSpace(tuning.Fragmentation))
		anti16KB = tuning.Anti16KBGuard
		if tMode == "off" && !tuning.HandshakeShield && !tuning.Anti16KBGuard {
			wantFrag = false
		} else if tMode != "off" || tuning.HandshakeShield || tuning.Anti16KBGuard {
			wantFrag = true
			isAggressive = tMode == "aggressive"
			if packet.ValidateFragLengthRange(tuning.FragmentLength) {
				fragLen = strings.TrimSpace(tuning.FragmentLength)
			}
			if packet.ValidateFragDelayRange(tuning.FragmentDelay) {
				fragInt = strings.TrimSpace(tuning.FragmentDelay)
			}
			if pm := strings.ToLower(strings.TrimSpace(tuning.PacketsMode)); pm != "" {
				packetsMode = pm
			}
		}
	}

	if wantFrag && (security == "tls" || security == "reality") {
		if fragLen == "" {
			if isAggressive {
				fragLen = "10-30"
			} else {
				fragLen = "40-90"
			}
		}
		if fragInt == "" {
			if isAggressive {
				fragInt = "5-20"
			} else {
				fragInt = "10-35"
			}
		}
		// Pick REALITY-safe TCP packet split ("1-3") by default on REALITY (avoids tlshello handshake stalls),
		// or when Anti16KB + Aggressive is active; use "tlshello" on standard TLS unless "1-3" requested.
		xrayPackets := "tlshello"
		switch packetsMode {
		case "1-3":
			xrayPackets = "1-3"
		case "tlshello":
			xrayPackets = "tlshello"
		default:
			if security == "reality" || (anti16KB && isAggressive) {
				xrayPackets = "1-3"
			}
		}
		streamSettings["sockopt"] = map[string]any{"dialerProxy": "frag"}
		// Also attach dialerProxy to split downloadSettings when configured on XHTTP.
		if xhttpMap, ok := streamSettings["xhttpSettings"].(map[string]any); ok {
			if extraMap, ok := xhttpMap["extra"].(map[string]any); ok {
				if dlMap, ok := extraMap["downloadSettings"].(map[string]any); ok {
					dlSock, _ := dlMap["sockopt"].(map[string]any)
					if dlSock == nil {
						dlSock = map[string]any{}
					}
					dlSock["dialerProxy"] = "frag"
					dlMap["sockopt"] = dlSock
				}
			}
		}
		outbounds = append(outbounds, map[string]any{
			"tag":      "frag",
			"protocol": "freedom",
			"settings": map[string]any{
				"fragment": map[string]any{
					"packets":  xrayPackets,
					"length":   fragLen,
					"interval": fragInt,
				},
			},
		})
	}

	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{
			{
				"tag":      "socks-in",
				"listen":   "127.0.0.1",
				"port":     socksPort,
				"protocol": "socks",
				"settings": socksSettings,
			},
		},
		"outbounds": outbounds,
	}

	return json.MarshalIndent(doc, "", "  ")
}

// XraySidecar manages a child xray.exe process feeding an authenticated local SOCKS5 port into sing-box.
type XraySidecar struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	port     int
	binPath  string
	user     string
	pass     string
	done     chan struct{}
	waitErr  error
	stopping bool
	stderr   bytes.Buffer
}

func randomSidecarCred() string {
	var b [16]byte
	_, _ = crand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func allocateLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// StartXraySidecar launches bundled xray.exe with per-launch random SOCKS5 auth and waits until ready.
func StartXraySidecar(p Profile) (*XraySidecar, error) {
	return StartXraySidecarWithTuning(p, nil)
}

// StartXraySidecarWithTuning launches bundled xray.exe applying active per-subscription / global TSPU 16KB tuning.
func StartXraySidecarWithTuning(p Profile, tuning *packet.TuningConfig) (*XraySidecar, error) {
	bin := FindXrayBinary()
	if bin == "" {
		return nil, errors.New("xray.exe не найден (переустановите VALTIS для поддержки XHTTP и ML-KEM-768)")
	}
	port, err := allocateLocalPort()
	if err != nil {
		return nil, fmt.Errorf("xray: allocate local port: %w", err)
	}
	user := "v-" + randomSidecarCred()[:12]
	pass := randomSidecarCred()
	cfgBytes, err := BuildXrayConfigJSONWithOptions(p, port, user, pass, tuning)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(bin, "run", "-c", "stdin:")
	cmd.Dir = filepath.Dir(bin)
	hideChildWindow(cmd)
	cmd.Stdin = bytes.NewReader(cfgBytes)

	doneCh := make(chan struct{})
	sc := &XraySidecar{cmd: cmd, port: port, binPath: bin, user: user, pass: pass, done: doneCh}
	cmd.Stdout = io.Discard
	cmd.Stderr = &sc.stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("xray start failed: %w", err)
	}
	go func() {
		werr := cmd.Wait()
		sc.mu.Lock()
		sc.waitErr = werr
		sc.mu.Unlock()
		close(doneCh)
	}()

	deadline := time.Now().Add(4 * time.Second)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for time.Now().Before(deadline) {
		select {
		case <-doneCh:
			errText := strings.TrimSpace(sc.stderr.String())
			if len(errText) > 260 {
				errText = errText[len(errText)-260:]
			}
			if errText != "" {
				return nil, fmt.Errorf("xray exited immediately: %s", errText)
			}
			return nil, errors.New("xray exited before opening local socks port")
		default:
		}
		conn, derr := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			return sc, nil
		}
		time.Sleep(50 * time.Millisecond)
	}

	sc.Stop()
	errText := strings.TrimSpace(sc.stderr.String())
	if len(errText) > 220 {
		errText = errText[len(errText)-220:]
	}
	if errText != "" {
		return nil, fmt.Errorf("xray failed to start: %s", errText)
	}
	return nil, errors.New("xray failed to open local socks port in time")
}

// Port returns the local 127.0.0.1 SOCKS5 port exposed by the running Xray sidecar.
func (s *XraySidecar) Port() int {
	if s == nil {
		return 0
	}
	return s.port
}

func (s *XraySidecar) BinaryPath() string {
	if s == nil {
		return ""
	}
	return s.binPath
}

func (s *XraySidecar) Username() string {
	if s == nil {
		return ""
	}
	return s.user
}

func (s *XraySidecar) Password() string {
	if s == nil {
		return ""
	}
	return s.pass
}

// PID returns the OS process ID of the running Xray sidecar (0 when stopped).
func (s *XraySidecar) PID() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil && s.cmd.Process != nil {
		return s.cmd.Process.Pid
	}
	return 0
}

// WatchExit monitors the child xray.exe process after startup and invokes onUnexpected
// if xray crashes or is killed externally (never fires on intentional Stop()).
func (s *XraySidecar) WatchExit(onUnexpected func(stderrText string)) {
	if s == nil || onUnexpected == nil {
		return
	}
	s.mu.Lock()
	ch := s.done
	s.mu.Unlock()
	if ch == nil {
		return
	}
	go func() {
		<-ch
		s.mu.Lock()
		intentional := s.stopping
		s.cmd = nil
		err := s.waitErr
		errText := strings.TrimSpace(s.stderr.String())
		s.mu.Unlock()
		if intentional {
			return
		}
		if len(errText) > 220 {
			errText = errText[len(errText)-220:]
		}
		if errText == "" && err != nil {
			errText = err.Error()
		}
		onUnexpected(errText)
	}()
}

// Stop terminates the child xray.exe process cleanly.
func (s *XraySidecar) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stopping = true
	cmd := s.cmd
	doneCh := s.done
	s.cmd = nil
	s.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-time.After(2 * time.Second):
			}
		} else {
			_ = cmd.Wait()
		}
	}
}

// ProbeXrayProfile measures true end-to-end latency through bundled Xray-core for XHTTP/ML-KEM-768 profiles.
func ProbeXrayProfile(ctx context.Context, p Profile, timeout time.Duration) (int, string, error) {
	return ProbeXrayProfileWithEndpoint(ctx, p, timeout, "")
}

// ProbeXrayProfileWithEndpoint measures end-to-end latency via bundled xray.exe across the full fallback chain
// (provider endpoint -> cloudflare -> gstatic -> 1.1.1.1/cdn-cgi/trace -> ipify) and rejects HTTP 4xx/5xx errors.
func ProbeXrayProfileWithEndpoint(ctx context.Context, p Profile, timeout time.Duration, providerEndpoint string) (int, string, error) {
	if timeout <= 0 {
		timeout = 3500 * time.Millisecond
	}
	sc, err := StartXraySidecar(p)
	if err != nil {
		return -1, "", err
	}
	defer sc.Stop()

	var auth *proxy.Auth
	if sc.Username() != "" && sc.Password() != "" {
		auth = &proxy.Auth{User: sc.Username(), Password: sc.Password()}
	}
	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", sc.Port()), auth, proxy.Direct)
	if err != nil {
		return -1, "", err
	}
	cd, ok := dialer.(proxy.ContextDialer)
	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
			if ok {
				return cd.DialContext(c, network, addr)
			}
			return dialer.Dial(network, addr)
		},
	}
	defer tr.CloseIdleConnections()

	endpoints := buildEndpointChain(providerEndpoint)

	probeClient := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var lastErr error
	for _, ep := range endpoints {
		if ctx.Err() != nil {
			return -1, "", ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, ep.url, nil)
		start := time.Now()
		resp, rerr := probeClient.Do(req)
		cancel()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("xray probe HTTP %d from %s", resp.StatusCode, ep.label)
			continue
		}
		ms := int(time.Since(start).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		return ms, ep.label, nil
	}
	if lastErr == nil {
		lastErr = errors.New("xray probe timeout")
	}
	return -1, "", lastErr
}
