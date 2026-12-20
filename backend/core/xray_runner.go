package core

import (
	"bytes"
	"context"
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

// FindXrayBinary locates the bundled official xray.exe next to the executable or in repo build assets.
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
	}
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
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Size() > 0 {
			return c
		}
	}
	if p, err := exec.LookPath(binName); err == nil {
		return p
	}
	return ""
}

// BuildXrayConfigJSON builds a valid Xray-core JSON config for VLESS/XHTTP/ML-KEM-768/Reality/TLS profiles
// exposing a local SOCKS5 inbound on 127.0.0.1:<socksPort> that sing-box TUN/routing chains into seamlessly.
func BuildXrayConfigJSON(p Profile, socksPort int) ([]byte, error) {
	if socksPort <= 0 {
		return nil, errors.New("xray: invalid socks port")
	}
	raw := strings.TrimSpace(p.RawURI)
	if raw == "" {
		return nil, errors.New("xray: profile missing raw URI")
	}
	if strings.HasPrefix(strings.ToLower(raw), aegis.URIScheme) || strings.HasPrefix(strings.ToLower(raw), aegis.AliasURIScheme) {
		cfg, err := aegis.ParseURI(raw)
		if err != nil {
			return nil, fmt.Errorf("xray: parse aegis uri: %w", err)
		}
		vlessURI, err := aegis.BuildXrayClientURI(cfg, cfg.ActiveGear)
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
		fp = "chrome"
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
		if q.Get("allowInsecure") == "1" || strings.EqualFold(q.Get("allowInsecure"), "true") {
			tlsCfg["allowInsecure"] = true
		}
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

	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{
			{
				"tag":      "socks-in",
				"listen":   "127.0.0.1",
				"port":     socksPort,
				"protocol": "socks",
				"settings": map[string]any{
					"auth": "noauth",
					"udp":  true,
				},
			},
		},
		"outbounds": []map[string]any{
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
		},
	}

	return json.MarshalIndent(doc, "", "  ")
}

// XraySidecar manages a child xray.exe process feeding a local SOCKS5 port into sing-box.
type XraySidecar struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	port   int
	stderr bytes.Buffer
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

// StartXraySidecar launches bundled xray.exe for p and waits until its local SOCKS5 port is ready.
func StartXraySidecar(p Profile) (*XraySidecar, error) {
	bin := FindXrayBinary()
	if bin == "" {
		return nil, errors.New("xray.exe не найден (переустановите VALTIS-Setup для поддержки XHTTP и ML-KEM-768)")
	}
	port, err := allocateLocalPort()
	if err != nil {
		return nil, fmt.Errorf("xray: allocate local port: %w", err)
	}
	cfgBytes, err := BuildXrayConfigJSON(p, port)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(bin, "run", "-c", "stdin:")
	cmd.Dir = filepath.Dir(bin)
	hideChildWindow(cmd)
	cmd.Stdin = bytes.NewReader(cfgBytes)

	sc := &XraySidecar{cmd: cmd, port: port}
	cmd.Stdout = io.Discard
	cmd.Stderr = &sc.stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("xray start failed: %w", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for time.Now().Before(deadline) {
		conn, derr := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			return sc, nil
		}
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			break
		}
		time.Sleep(60 * time.Millisecond)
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

// Stop terminates the child xray.exe process cleanly.
func (s *XraySidecar) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cmd := s.cmd
	s.cmd = nil
	s.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

// ProbeXrayProfile measures true end-to-end latency through bundled Xray-core for XHTTP/ML-KEM-768 profiles.
func ProbeXrayProfile(ctx context.Context, p Profile, timeout time.Duration) (int, string, error) {
	if timeout <= 0 {
		timeout = 3500 * time.Millisecond
	}
	sc, err := StartXraySidecar(p)
	if err != nil {
		return -1, "", err
	}
	defer sc.Stop()

	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", sc.Port()), nil, proxy.Direct)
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

	endpoints := []struct {
		label string
		url   string
	}{
		{"cloudflare", "http://cp.cloudflare.com/generate_204"},
		{"gstatic", "http://www.gstatic.com/generate_204"},
	}

	var lastErr error
	for _, ep := range endpoints {
		if ctx.Err() != nil {
			return -1, "", ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, ep.url, nil)
		start := time.Now()
		resp, rerr := (&http.Client{Transport: tr}).Do(req)
		cancel()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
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
