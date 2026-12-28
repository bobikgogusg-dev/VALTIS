package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/proxy"
	"golang.org/x/sync/semaphore"

	"valtis-next/backend/probe"
)

const (
	DefaultCloudflareTraceURL = "https://www.cloudflare.com/cdn-cgi/trace"
	AvailabilityFastTimeout   = 3500 * time.Millisecond
	xrayBatchChunkSize        = 48
)

type httpDialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// httpProbeError preserves structured HTTP status codes and exact diagnostic codes
// (e.g. custom_url_missing, fakeip_dns_detected, http_403, http_302, html_captive_portal)
// all the way to QuickResult & UI without collapsing into generic "proxy_unreachable".
type httpProbeError struct {
	Code       string
	HTTPStatus int
	Cause      error
}

func (e *httpProbeError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Cause)
	}
	if e.HTTPStatus > 0 {
		return fmt.Sprintf("%s (HTTP %d)", e.Code, e.HTTPStatus)
	}
	return e.Code
}

func (e *httpProbeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func extractHTTPStatus(err error) int {
	var pe *httpProbeError
	if errors.As(err, &pe) && pe != nil {
		return pe.HTTPStatus
	}
	return 0
}

type httpProbeOutcome struct {
	LatencyMs        int
	ConnectMs        int
	HTTPStatus       int
	ConnectionReused bool
	ResponseKind     string
	EndpointLabel    string
	EndpointURL      string
	Expectation      probeStatusExpectation
	CloudflareColo   string
	ExitIP           string
}

type probeStatusExpectation int

const (
	expectStrict204 probeStatusExpectation = iota
	expectTrace200
	expect200Or204
)

// quickCacheEndpointKey returns an opaque hashed cache key suffix binding a QuickResult
// strictly to the active mode + effective custom/provider URLs without leaking raw custom URL query params.
func quickCacheEndpointKey(mode probe.QuickPingMode, customURL, providerEP string) string {
	m := probe.NormalizeQuickPingMode(string(mode))
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	c, _ := probe.ValidateProbeURL(customURL, true, allowLB)
	p, _ := probe.ValidateProbeURL(providerEP, false, allowLB)
	sum := sha256.Sum256([]byte(string(m) + "|" + c + "|" + p))
	return string(m) + ":" + hex.EncodeToString(sum[:8])
}

// buildModeEndpoints returns the exact honest endpoint chain for the selected QuickPingMode.
// Strict modes (cloudflare_204, cloudflare_trace, gstatic_204, custom_cloudflare) NEVER silently substitute
// another provider when their target fails or is empty; smart_universal, clash_unified, happ_proxy,
// and availability_only perform explicit, clearly-labeled fallback.
func buildModeEndpoints(mode probe.QuickPingMode, customURL, providerEP string) []probeEndpoint {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	cleanCustom, _ := probe.ValidateProbeURL(customURL, true, allowLB)
	cleanProv, _ := probe.ValidateProbeURL(providerEP, false, allowLB)
	switch mode {
	case probe.QuickModeSmartUniversal:
		out := make([]probeEndpoint, 0, 5)
		if cleanCustom != "" {
			out = append(out, probeEndpoint{label: "custom", url: cleanCustom})
		}
		if cleanProv != "" && cleanProv != cleanCustom {
			out = append(out, probeEndpoint{label: "owner", url: cleanProv})
		}
		out = append(out,
			probeEndpoint{label: "cloudflare", url: DefaultURLTestPrimary},
			probeEndpoint{label: "gstatic", url: DefaultURLTestFallback},
			probeEndpoint{label: "gstatic-https", url: DefaultURLTestHTTPSFallback},
		)
		return out
	case probe.QuickModeCloudflareTrace:
		// Strict HTTPS-only Cloudflare Trace (never silently downgrade to plaintext HTTP).
		return []probeEndpoint{
			{label: "cf-trace", url: DefaultCloudflareTraceURL},
		}
	case probe.QuickModeGstatic204:
		// Strict Google 204 check (never mask Google outage with Cloudflare).
		return []probeEndpoint{
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	case probe.QuickModeHappProxy:
		return []probeEndpoint{
			{label: "happ-cf", url: DefaultURLTestPrimary},
			{label: "happ-google", url: DefaultURLTestFallback},
			{label: "happ-google-https", url: DefaultURLTestHTTPSFallback},
		}
	case probe.QuickModeClashUnified:
		// Top #2 (default): Clash/Mihomo Unified Delay (warm keep-alive 2nd request).
		// Honors owner/provider endpoint first when explicitly configured (e.g. LockPing), then CF -> Google HTTP -> Google HTTPS.
		out := make([]probeEndpoint, 0, 4)
		if cleanProv != "" {
			out = append(out, probeEndpoint{label: "owner", url: cleanProv})
		}
		out = append(out,
			probeEndpoint{label: "mihomo-cf", url: DefaultURLTestPrimary},
			probeEndpoint{label: "mihomo-google", url: DefaultURLTestFallback},
			probeEndpoint{label: "mihomo-google-https", url: DefaultURLTestHTTPSFallback},
		)
		return out
	case probe.QuickModeDualReal:
		return []probeEndpoint{
			{label: "cloudflare", url: DefaultURLTestPrimary},
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	case probe.QuickModeCustomCF:
		// Strict custom/owner URL check: NEVER silently substitute Cloudflare 204 when URL is empty!
		if cleanCustom != "" {
			return []probeEndpoint{{label: "custom-cf", url: cleanCustom}}
		}
		if cleanProv != "" {
			return []probeEndpoint{{label: "owner", url: cleanProv}}
		}
		return nil
	case probe.QuickModeAvailability:
		out := make([]probeEndpoint, 0, 5)
		if cleanCustom != "" {
			out = append(out, probeEndpoint{label: "custom", url: cleanCustom})
		}
		if cleanProv != "" && cleanProv != cleanCustom {
			out = append(out, probeEndpoint{label: "owner", url: cleanProv})
		}
		out = append(out,
			probeEndpoint{label: "cloudflare", url: DefaultURLTestPrimary},
			probeEndpoint{label: "gstatic", url: DefaultURLTestFallback},
			probeEndpoint{label: "gstatic-https", url: DefaultURLTestHTTPSFallback},
		)
		return out
	default: // QuickModeCloudflare204 (strict Cloudflare 204, never silently substituted)
		return []probeEndpoint{{label: "cloudflare", url: DefaultURLTestPrimary}}
	}
}

func endpointStatusExpectation(mode probe.QuickPingMode, ep probeEndpoint) probeStatusExpectation {
	switch mode {
	case probe.QuickModeCloudflareTrace:
		return expectTrace200
	case probe.QuickModeClashUnified:
		if ep.label == "owner" {
			return expect200Or204
		}
		return expectStrict204
	case probe.QuickModeHappProxy, probe.QuickModeCloudflare204, probe.QuickModeGstatic204, probe.QuickModeDualReal:
		return expectStrict204
	case probe.QuickModeSmartUniversal, probe.QuickModeAvailability:
		if ep.label == "cloudflare" || ep.label == "gstatic" || ep.label == "gstatic-https" {
			return expectStrict204
		}
		return expect200Or204
	case probe.QuickModeCustomCF:
		return expect200Or204
	default:
		if ep.label == "cloudflare" || ep.label == "gstatic" || ep.label == "gstatic-https" {
			return expectStrict204
		}
		return expect200Or204
	}
}

// parseCloudflareTrace extracts validated 3-letter IATA `colo=XXX` and real `ip=...` from Cloudflare `/cdn-cgi/trace`.
func parseCloudflareTrace(body string) (colo, exitIP string) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "colo=") {
			cand := strings.TrimSpace(strings.TrimPrefix(line, "colo="))
			if isValidIATAColo(cand) {
				colo = cand
			}
		} else if strings.HasPrefix(line, "ip=") {
			ipStr := strings.TrimSpace(strings.TrimPrefix(line, "ip="))
			if net.ParseIP(ipStr) != nil {
				exitIP = ipStr
			}
		}
	}
	return colo, exitIP
}

func isValidIATAColo(s string) bool {
	return len(s) == 3 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z' && s[2] >= 'A' && s[2] <= 'Z'
}

// parseCloudflareTraceColo remains exported/usable for existing unit tests.
func parseCloudflareTraceColo(body string) string {
	colo, _ := parseCloudflareTrace(body)
	return colo
}

// isBuiltInPublicProbeHost returns true only for hardcoded, immutable public probe hosts.
// Built-in hosts dial by hostname through the VPN proxy so ISP DNS blocking never breaks probes;
// untrusted custom/provider hostnames are DNS-resolved and IP-pinned with strict anti-SSRF + anti-FakeIP checks.
func isBuiltInPublicProbeHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "cp.cloudflare.com", "www.cloudflare.com", "www.gstatic.com", "api.ipify.org":
		return true
	default:
		return false
	}
}

var dnsQuerySeq atomic.Uint32

// buildDNSMessageQuery builds a strict RFC 1035 query wire packet using golang.org/x/net/dns/dnsmessage.
func buildDNSMessageQuery(host string, qtype dnsmessage.Type, txID uint16) ([]byte, dnsmessage.Name, error) {
	clean := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if clean == "" || !strings.Contains(clean, ".") {
		return nil, dnsmessage.Name{}, errors.New("invalid dns host")
	}
	qname, err := dnsmessage.NewName(clean + ".")
	if err != nil {
		return nil, dnsmessage.Name{}, err
	}
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{
			ID:               txID,
			RecursionDesired: true,
		},
		Questions: []dnsmessage.Question{
			{
				Name:  qname,
				Type:  qtype,
				Class: dnsmessage.ClassINET,
			},
		},
	}
	raw, err := msg.Pack()
	if err != nil {
		return nil, dnsmessage.Name{}, err
	}
	return raw, qname, nil
}

// parseDNSResponseStrict validates QR, OpCode, RCode, TC, ID, Question match, and CNAME chain
// using golang.org/x/net/dns/dnsmessage so malformed, truncated, or mismatched responses are rejected cleanly.
func parseDNSResponseStrict(raw []byte, expectedID uint16, expectedName dnsmessage.Name, expectedType dnsmessage.Type) ([]net.IP, error) {
	var p dnsmessage.Parser
	hdr, err := p.Start(raw)
	if err != nil {
		return nil, err
	}
	if !hdr.Response || hdr.ID != expectedID || hdr.OpCode != 0 || hdr.Truncated || hdr.RCode != dnsmessage.RCodeSuccess {
		return nil, errors.New("invalid dns response header")
	}
	qs, err := p.AllQuestions()
	if err != nil || len(qs) == 0 {
		return nil, errors.New("missing dns question")
	}
	matchedQ := false
	wantName := strings.ToLower(expectedName.String())
	for _, q := range qs {
		if strings.EqualFold(q.Name.String(), wantName) && q.Type == expectedType && q.Class == dnsmessage.ClassINET {
			matchedQ = true
			break
		}
	}
	if !matchedQ {
		return nil, errors.New("dns question mismatch")
	}
	answers, err := p.AllAnswers()
	if err != nil {
		return nil, err
	}
	// Follow CNAME chain from expectedName to collect authorized owner names for A/AAAA answers.
	validOwners := map[string]bool{wantName: true}
	for pass := 0; pass < 8; pass++ {
		added := false
		for _, ans := range answers {
			if ans.Header.Class != dnsmessage.ClassINET || ans.Header.Type != dnsmessage.TypeCNAME {
				continue
			}
			owner := strings.ToLower(ans.Header.Name.String())
			if !validOwners[owner] {
				continue
			}
			if cn, ok := ans.Body.(*dnsmessage.CNAMEResource); ok {
				target := strings.ToLower(cn.CNAME.String())
				if !validOwners[target] {
					validOwners[target] = true
					added = true
				}
			}
		}
		if !added {
			break
		}
	}
	var out []net.IP
	for _, ans := range answers {
		if ans.Header.Class != dnsmessage.ClassINET {
			continue
		}
		owner := strings.ToLower(ans.Header.Name.String())
		if !validOwners[owner] {
			continue
		}
		switch body := ans.Body.(type) {
		case *dnsmessage.AResource:
			if expectedType == dnsmessage.TypeA {
				ip := make(net.IP, 4)
				copy(ip, body.A[:])
				out = append(out, ip)
			}
		case *dnsmessage.AAAAResource:
			if expectedType == dnsmessage.TypeAAAA {
				ip := make(net.IP, 16)
				copy(ip, body.AAAA[:])
				out = append(out, ip)
			}
		}
	}
	return out, nil
}

// resolveHostViaProxyDNS resolves A and AAAA records for a public custom hostname THROUGH dialFn
// (the VPN tunnel itself!), trying TCP DNS (1.1.1.1:53 / 8.8.8.8:53) first and automatically falling
// back to DNS-over-HTTPS (RFC 8484, https://1.1.1.1/dns-query and https://8.8.8.8/dns-query over dialFn)
// if the VPN exit blocks port 53. Defeats ISP DNS poisoning AND IPv4/IPv6 FakeDNS while keeping full SSRF validation.
func resolveHostViaProxyDNS(ctx context.Context, dialFn httpDialFunc, host string) ([]net.IP, error) {
	queryTCP := func(dnsSrv string, qtype dnsmessage.Type) ([]net.IP, error) {
		txID := uint16(dnsQuerySeq.Add(1) + 0x1337)
		qBytes, qname, err := buildDNSMessageQuery(host, qtype, txID)
		if err != nil {
			return nil, err
		}
		framed := make([]byte, 2+len(qBytes))
		binary.BigEndian.PutUint16(framed[:2], uint16(len(qBytes)))
		copy(framed[2:], qBytes)

		dctx, cancel := context.WithTimeout(ctx, 1600*time.Millisecond)
		defer cancel()
		conn, err := dialFn(dctx, "tcp", dnsSrv)
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		if dl, ok := dctx.Deadline(); ok {
			_ = conn.SetDeadline(dl)
		}
		if _, werr := conn.Write(framed); werr != nil {
			return nil, werr
		}
		var lenBuf [2]byte
		if _, rerr := io.ReadFull(conn, lenBuf[:]); rerr != nil {
			return nil, rerr
		}
		respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if respLen < 12 || respLen > 4096 {
			return nil, errors.New("invalid dns response length")
		}
		resp := make([]byte, respLen)
		if _, rerr := io.ReadFull(conn, resp); rerr != nil {
			return nil, rerr
		}
		return parseDNSResponseStrict(resp, txID, qname, qtype)
	}

	queryDoH := func(dohURL string, qtype dnsmessage.Type) ([]net.IP, error) {
		txID := uint16(0) // RFC 8484 recommends ID=0 for DoH
		qBytes, qname, err := buildDNSMessageQuery(host, qtype, txID)
		if err != nil {
			return nil, err
		}
		dctx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
		defer cancel()
		tr := &http.Transport{
			DialContext:       dialFn,
			DisableKeepAlives: true,
			ForceAttemptHTTP2: true,
			TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
		}
		defer tr.CloseIdleConnections()
		client := &http.Client{
			Transport: tr,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		req, err := http.NewRequestWithContext(dctx, http.MethodPost, dohURL, bytes.NewReader(qBytes))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/dns-message")
		req.Header.Set("Accept", "application/dns-message")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("doh http %d", resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if err != nil {
			return nil, err
		}
		return parseDNSResponseStrict(raw, txID, qname, qtype)
	}

	var ips []net.IP
	var lastErr error
	// 1. Fast TCP DNS (A first, then AAAA if A returned empty)
	for _, dnsSrv := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		aIPs, errA := queryTCP(dnsSrv, dnsmessage.TypeA)
		if errA == nil && len(aIPs) > 0 {
			ips = append(ips, aIPs...)
			return ips, nil
		}
		if errA != nil {
			lastErr = errA
		}
		aaaaIPs, errAAAA := queryTCP(dnsSrv, dnsmessage.TypeAAAA)
		if errAAAA == nil && len(aaaaIPs) > 0 {
			ips = append(ips, aaaaIPs...)
			return ips, nil
		}
		if errAAAA != nil && lastErr == nil {
			lastErr = errAAAA
		}
	}
	// 2. Fallback: RFC 8484 DoH over port 443 through dialFn (works even when VPN exit blocks TCP/UDP 53!)
	for _, dohURL := range []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"} {
		if ctx.Err() != nil {
			break
		}
		aIPs, errA := queryDoH(dohURL, dnsmessage.TypeA)
		if errA == nil && len(aIPs) > 0 {
			ips = append(ips, aIPs...)
			return ips, nil
		}
		if errA != nil {
			lastErr = errA
		}
		aaaaIPs, errAAAA := queryDoH(dohURL, dnsmessage.TypeAAAA)
		if errAAAA == nil && len(aaaaIPs) > 0 {
			ips = append(ips, aaaaIPs...)
			return ips, nil
		}
		if errAAAA != nil && lastErr == nil {
			lastErr = errAAAA
		}
	}
	if lastErr == nil {
		lastErr = errors.New("proxy dns lookup failed")
	}
	return nil, lastErr
}

// buildSafeProbeDialer constructs an SSRF-safe, FakeIP-resilient dialer used by BOTH single and warm keep-alive probes.
func buildSafeProbeDialer(dialFn httpDialFunc, allowLB bool) httpDialFunc {
	return func(c context.Context, network, addr string) (net.Conn, error) {
		host, port, herr := net.SplitHostPort(addr)
		if herr != nil {
			return nil, &httpProbeError{Code: "invalid_probe_addr", Cause: herr}
		}
		if ip := net.ParseIP(host); ip != nil {
			if probe.IsFakeIP(ip) {
				return nil, &httpProbeError{Code: "fakeip_dns_detected"}
			}
			if probe.IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
				return nil, &httpProbeError{Code: "ssrf_target_blocked"}
			}
			return dialFn(c, network, addr)
		}
		// Built-in immutable public endpoints resolve through the exit tunnel (survives ISP DNS poisoning).
		if isBuiltInPublicProbeHost(host) {
			return dialFn(c, network, addr)
		}
		// Untrusted custom/provider hostnames: try local DNS first; if local DNS fails OR returns FakeIP (198.18.0.0/15,
		// e.g. from Happ/Clash FakeDNS), fall back to TCP DNS (1.1.1.1/8.8.8.8) THROUGH the VPN proxy tunnel itself!
		localCtx, localCancel := context.WithTimeout(c, 1200*time.Millisecond)
		ips, lerr := net.DefaultResolver.LookupIP(localCtx, "ip", host)
		localCancel()

		sawFakeIP := false
		needProxyDNS := lerr != nil || len(ips) == 0
		if !needProxyDNS {
			for _, ip := range ips {
				if probe.IsFakeIP(ip) {
					sawFakeIP = true
					needProxyDNS = true
					break
				}
			}
		}
		if needProxyDNS && !(allowLB && strings.EqualFold(host, "localhost")) {
			if proxyIPs, perr := resolveHostViaProxyDNS(c, dialFn, host); perr == nil && len(proxyIPs) > 0 {
				ips = proxyIPs
				lerr = nil
			} else if sawFakeIP {
				return nil, &httpProbeError{Code: "fakeip_dns_detected", Cause: perr}
			}
		}
		if lerr != nil || len(ips) == 0 {
			if sawFakeIP {
				return nil, &httpProbeError{Code: "fakeip_dns_detected", Cause: lerr}
			}
			return nil, &httpProbeError{Code: "dns_fail", Cause: lerr}
		}

		var v4List, v6List []net.IP
		for _, ip := range ips {
			if probe.IsFakeIP(ip) {
				sawFakeIP = true
				continue
			}
			if probe.IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
				return nil, &httpProbeError{Code: "ssrf_dns_rebinding_blocked"}
			}
			if ip.To4() != nil {
				v4List = append(v4List, ip)
			} else {
				v6List = append(v6List, ip)
			}
		}
		orderedIPs := append(v4List, v6List...)
		if len(orderedIPs) == 0 {
			if sawFakeIP {
				return nil, &httpProbeError{Code: "fakeip_dns_detected"}
			}
			return nil, &httpProbeError{Code: "ssrf_dns_no_public_ip"}
		}
		// Bound each individual IP dial attempt so 1 slow/unreachable IPv4 or IPv6 never starves healthy siblings.
		var lastDialErr error
		for i, ip := range orderedIPs {
			attemptCtx := c
			var attemptCancel context.CancelFunc
			if len(orderedIPs) > 1 && i < len(orderedIPs)-1 {
				rem := time.Until(deadlineOr(c, time.Now().Add(3*time.Second)))
				perIP := rem / 2
				if perIP > 2200*time.Millisecond {
					perIP = 2200 * time.Millisecond
				}
				if perIP >= 400*time.Millisecond {
					attemptCtx, attemptCancel = context.WithTimeout(c, perIP)
				}
			}
			conn, derr := dialFn(attemptCtx, network, net.JoinHostPort(ip.String(), port))
			if attemptCancel != nil {
				attemptCancel()
			}
			if derr == nil {
				return conn, nil
			}
			lastDialErr = derr
			if c.Err() != nil {
				break
			}
		}
		return nil, lastDialErr
	}
}

func validateHTTPProbeResponse(resp *http.Response, expect probeStatusExpectation, allowWorkerColo bool) (colo, exitIP, respKind string, err error) {
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4097))
	_ = resp.Body.Close()
	if readErr != nil {
		return "", "", "", &httpProbeError{Code: "eof_closed", HTTPStatus: resp.StatusCode, Cause: fmt.Errorf("truncated response body: %w", readErr)}
	}
	if len(bodyBytes) > 4096 {
		return "", "", "", &httpProbeError{Code: "body_too_large", HTTPStatus: resp.StatusCode}
	}
	bodyText := string(bodyBytes)
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return "", "", "", &httpProbeError{Code: fmt.Sprintf("http_%d", resp.StatusCode), HTTPStatus: resp.StatusCode}
	}

	switch expect {
	case expectStrict204:
		if resp.StatusCode != http.StatusNoContent {
			return "", "", "", &httpProbeError{Code: fmt.Sprintf("http_%d", resp.StatusCode), HTTPStatus: resp.StatusCode}
		}
		return "", "", "http_204", nil
	case expectTrace200:
		if resp.StatusCode != http.StatusOK {
			return "", "", "", &httpProbeError{Code: fmt.Sprintf("http_%d", resp.StatusCode), HTTPStatus: resp.StatusCode}
		}
		colo, exitIP = parseCloudflareTrace(bodyText)
		if colo == "" {
			return "", "", "", &httpProbeError{Code: "invalid_trace_payload", HTTPStatus: resp.StatusCode}
		}
		return colo, exitIP, "https_trace", nil
	default: // expect200Or204 (custom Worker / owner ping URL)
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			return "", "", "", &httpProbeError{Code: fmt.Sprintf("http_%d", resp.StatusCode), HTTPStatus: resp.StatusCode}
		}
		if resp.StatusCode == http.StatusOK {
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			if strings.Contains(ct, "text/html") || looksLikeHTML(bodyText) {
				return "", "", "", &httpProbeError{Code: "html_captive_portal", HTTPStatus: resp.StatusCode}
			}
		}
		if allowWorkerColo {
			if hdrColo := strings.TrimSpace(resp.Header.Get("X-Valtis-Colo")); isValidIATAColo(hdrColo) {
				colo = hdrColo
			}
		}
		if resp.StatusCode == http.StatusNoContent {
			return colo, "", "http_204", nil
		}
		return colo, "", "http_200", nil
	}
}

// runSingleHTTPProbe executes one strict cold HTTP(S) GET over dialFn, rejecting redirects,
// SSRF/private/FakeIP/rebinding targets, truncated bodies, HTML captive portals on 200, and unexpected HTTP status codes.
func runSingleHTTPProbe(ctx context.Context, dialFn httpDialFunc, targetURL string, timeout time.Duration, expect probeStatusExpectation) (int, string, string, error) {
	out, err := runSingleHTTPProbeDetailed(ctx, dialFn, targetURL, timeout, expect, false)
	if err != nil {
		return -1, "", "", err
	}
	return out.LatencyMs, out.CloudflareColo, out.ExitIP, nil
}

func runSingleHTTPProbeDetailed(
	ctx context.Context,
	dialFn httpDialFunc,
	targetURL string,
	timeout time.Duration,
	expect probeStatusExpectation,
	allowWorkerColo bool,
) (httpProbeOutcome, error) {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	if _, verr := probe.ValidateProbeURL(targetURL, false, allowLB); verr != nil {
		return httpProbeOutcome{}, &httpProbeError{Code: "invalid_probe_url", Cause: verr}
	}
	parsedTarget, perr := url.Parse(targetURL)
	if perr != nil {
		return httpProbeOutcome{}, &httpProbeError{Code: "invalid_probe_url", Cause: perr}
	}
	targetHost := parsedTarget.Hostname()

	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext:       buildSafeProbeDialer(dialFn, allowLB),
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: targetHost,
		},
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return httpProbeOutcome{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return httpProbeOutcome{}, err
	}
	colo, exitIP, respKind, verr := validateHTTPProbeResponse(resp, expect, allowWorkerColo)
	if verr != nil {
		return httpProbeOutcome{}, verr
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return httpProbeOutcome{
		LatencyMs:        ms,
		ConnectMs:        ms,
		HTTPStatus:       resp.StatusCode,
		ConnectionReused: false,
		ResponseKind:     respKind,
		EndpointURL:      targetURL,
		Expectation:      expect,
		CloudflareColo:   colo,
		ExitIP:           exitIP,
	}, nil
}

func deadlineOr(ctx context.Context, fallback time.Time) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return fallback
}

// runWarmKeepAliveHTTPProbe executes the honest 2-phase keep-alive HTTP latency measurement:
//   - Request #1 warms up TCP + VPN tunnel + TLS/REALITY/XHTTP + upstream keep-alive socket (`ConnectMs`).
//   - Request #2 runs over the SAME connection verified via `httptrace.ClientTrace.GotConn.Reused` (`LatencyMs`).
// If the upstream sends `Connection: close` (Reused=false), it reports honestly (`ConnectionReused=false`)
// without falsely claiming warm reuse or failing valid endpoints.
func runWarmKeepAliveHTTPProbe(
	ctx context.Context,
	dialFn httpDialFunc,
	targetURL string,
	timeout time.Duration,
	expect probeStatusExpectation,
	userAgent string,
	allowWorkerColo bool,
) (httpProbeOutcome, error) {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	if _, verr := probe.ValidateProbeURL(targetURL, false, allowLB); verr != nil {
		return httpProbeOutcome{}, &httpProbeError{Code: "invalid_probe_url", Cause: verr}
	}
	u, err := url.Parse(targetURL)
	if err != nil || u.Host == "" {
		return httpProbeOutcome{}, &httpProbeError{Code: "invalid_probe_url", Cause: err}
	}
	targetHost := u.Hostname()
	if strings.TrimSpace(userAgent) == "" {
		userAgent = "VALTIS/1.5 KeepAliveProbe"
	}

	tr := &http.Transport{
		DisableKeepAlives:   false,
		MaxIdleConns:        1,
		MaxIdleConnsPerHost: 1,
		DialContext:         buildSafeProbeDialer(dialFn, allowLB),
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: targetHost,
		},
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	budgetCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Step 1: Warm-up request (establishes TCP + VPN tunnel + upstream HTTP keep-alive socket)
	req1, err := http.NewRequestWithContext(budgetCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return httpProbeOutcome{}, err
	}
	req1.Header.Set("Connection", "keep-alive")
	req1.Header.Set("User-Agent", userAgent)
	t0 := time.Now()
	resp1, err := client.Do(req1)
	if err != nil {
		return httpProbeOutcome{}, err
	}
	colo1, exitIP1, kind1, verr1 := validateHTTPProbeResponse(resp1, expect, allowWorkerColo)
	if verr1 != nil {
		return httpProbeOutcome{}, verr1
	}
	connectMs := int(time.Since(t0).Milliseconds())
	if connectMs < 1 {
		connectMs = 1
	}

	// If server explicitly closed the connection or budget is nearly exhausted, return honest cold result.
	if resp1.Close || time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout))) < 150*time.Millisecond {
		return httpProbeOutcome{
			LatencyMs:        connectMs,
			ConnectMs:        connectMs,
			HTTPStatus:       resp1.StatusCode,
			ConnectionReused: false,
			ResponseKind:     kind1 + "_cold",
			EndpointURL:      targetURL,
			Expectation:      expect,
			CloudflareColo:   colo1,
			ExitIP:           exitIP1,
		}, nil
	}

	// Step 2: Measured keep-alive request with httptrace GotConn.Reused verification!
	// Unconditionally store info.Reused on every GotConn so if net/http retries on a fresh socket
	// after an idle close, reused accurately reflects the final socket (never falsely true).
	var reused atomic.Bool
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			reused.Store(info.Reused)
		},
	}
	req2, err := http.NewRequestWithContext(httptrace.WithClientTrace(budgetCtx, trace), http.MethodGet, targetURL, nil)
	if err != nil {
		return httpProbeOutcome{
			LatencyMs:        connectMs,
			ConnectMs:        connectMs,
			HTTPStatus:       resp1.StatusCode,
			ConnectionReused: false,
			ResponseKind:     kind1 + "_cold",
			EndpointURL:      targetURL,
			Expectation:      expect,
			CloudflareColo:   colo1,
			ExitIP:           exitIP1,
		}, nil
	}
	req2.Header.Set("Connection", "keep-alive")
	req2.Header.Set("User-Agent", userAgent)

	start2 := time.Now()
	resp2, err2 := client.Do(req2)
	if err2 != nil {
		if ctx.Err() != nil {
			return httpProbeOutcome{}, ctx.Err()
		}
		// Only downgrade to Step-1 cold result when Step 2 failed due to expected idle-socket close or budget timeout,
		// NOT on TLS/SSRF/protocol errors.
		errCode2 := classifyURLTestError(err2)
		if errCode2 == "eof_closed" || errCode2 == "reset_by_dpi" || errCode2 == "timeout" ||
			errors.Is(err2, io.EOF) || errors.Is(err2, io.ErrUnexpectedEOF) || budgetCtx.Err() != nil {
			return httpProbeOutcome{
				LatencyMs:        connectMs,
				ConnectMs:        connectMs,
				HTTPStatus:       resp1.StatusCode,
				ConnectionReused: false,
				ResponseKind:     kind1 + "_cold",
				EndpointURL:      targetURL,
				Expectation:      expect,
				CloudflareColo:   colo1,
				ExitIP:           exitIP1,
			}, nil
		}
		return httpProbeOutcome{}, err2
	}
	colo2, exitIP2, kind2, verr2 := validateHTTPProbeResponse(resp2, expect, allowWorkerColo)
	if verr2 != nil {
		return httpProbeOutcome{}, verr2
	}
	warmMs := int(time.Since(start2).Milliseconds())
	if warmMs < 1 {
		warmMs = 1
	}
	didReuse := reused.Load()
	respKind := kind2 + "_cold"
	if didReuse {
		if resp2.StatusCode == http.StatusNoContent {
			respKind = "keepalive_204"
		} else {
			respKind = "keepalive_200"
		}
	}
	if colo2 == "" {
		colo2 = colo1
	}
	if exitIP2 == "" {
		exitIP2 = exitIP1
	}
	return httpProbeOutcome{
		LatencyMs:        warmMs,
		ConnectMs:        connectMs,
		HTTPStatus:       resp2.StatusCode,
		ConnectionReused: didReuse,
		ResponseKind:     respKind,
		EndpointURL:      targetURL,
		Expectation:      expect,
		CloudflareColo:   colo2,
		ExitIP:           exitIP2,
	}, nil
}

// runClashUnifiedKeepAliveProbe remains a clean helper wrapper for unit tests and Clash Meta / Mihomo Unified Delay.
func runClashUnifiedKeepAliveProbe(
	ctx context.Context,
	dialFn httpDialFunc,
	targetURL string,
	timeout time.Duration,
) (int, error) {
	out, err := runWarmKeepAliveHTTPProbe(ctx, dialFn, targetURL, timeout, expectStrict204, "ClashMeta/Mihomo UnifiedDelay", false)
	if err != nil {
		return -1, err
	}
	return out.LatencyMs, nil
}

// runHTTPProbeOverDialer runs mode-specific HTTP verification over any proxy dialer (sing-box outbound OR Xray SOCKS5)
// under ONE unified per-profile timeout budget (never stacking 3x timeouts into 18-27s stalls).
func runHTTPProbeOverDialer(
	ctx context.Context,
	dialFn httpDialFunc,
	mode probe.QuickPingMode,
	customURL, providerEP string,
	timeout time.Duration,
) (httpProbeOutcome, error) {
	if timeout <= 0 {
		if mode == probe.QuickModeAvailability {
			timeout = AvailabilityFastTimeout
		} else {
			timeout = DefaultURLTestTimeout
		}
	}

	if mode == probe.QuickModeClashUnified {
		budgetCtx, budgetCancel := context.WithTimeout(ctx, timeout)
		defer budgetCancel()
		eps := buildModeEndpoints(mode, customURL, providerEP)
		var lastErr error
		for i, ep := range eps {
			if budgetCtx.Err() != nil {
				break
			}
			rem := time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout)))
			if rem < 250*time.Millisecond {
				break
			}
			stepTimeout := rem
			if len(eps) > 1 && i < len(eps)-1 {
				// Reserve at least 40% of the budget for Google fallback so CF failure/stall never starves fallback!
				if share := (rem * 58) / 100; share >= 750*time.Millisecond {
					stepTimeout = share
				}
			}
			exp := endpointStatusExpectation(mode, ep)
			out, err := runWarmKeepAliveHTTPProbe(budgetCtx, dialFn, ep.url, stepTimeout, exp, "ClashMeta/Mihomo UnifiedDelay", ep.label == "owner")
			if err == nil && out.LatencyMs > 0 {
				lbl := ep.label
				if i > 0 {
					lbl = lbl + " (резерв)"
				}
				out.EndpointLabel = lbl
				return out, nil
			}
			lastErr = err
			// NEVER abort fallback endpoints on a single endpoint's TLS/refused/HTTP error; only stop if context cancelled.
			if ctx.Err() != nil {
				break
			}
		}
		if lastErr == nil {
			lastErr = context.DeadlineExceeded
		}
		return httpProbeOutcome{}, lastErr
	}

	if mode == probe.QuickModeDualReal {
		// Execute Cloudflare 204 and Google gstatic 204 IN PARALLEL under one shared timeout budget!
		dualCtx, dualCancel := context.WithTimeout(ctx, timeout)
		defer dualCancel()
		type dualRes struct {
			out httpProbeOutcome
			err error
		}
		chCF := make(chan dualRes, 1)
		chGG := make(chan dualRes, 1)
		go func() {
			out, err := runSingleHTTPProbeDetailed(dualCtx, dialFn, DefaultURLTestPrimary, timeout, expectStrict204, false)
			chCF <- dualRes{out: out, err: err}
		}()
		go func() {
			out, err := runSingleHTTPProbeDetailed(dualCtx, dialFn, DefaultURLTestFallback, timeout, expectStrict204, false)
			chGG <- dualRes{out: out, err: err}
		}()
		r1 := <-chCF
		r2 := <-chGG
		if r1.err != nil && r2.err == nil {
			return httpProbeOutcome{}, &httpProbeError{Code: "dual_google_only", HTTPStatus: extractHTTPStatus(r1.err), Cause: r1.err}
		}
		if r2.err != nil && r1.err == nil {
			return httpProbeOutcome{}, &httpProbeError{Code: "dual_cf_only", HTTPStatus: extractHTTPStatus(r2.err), Cause: r2.err}
		}
		if r1.err != nil {
			return httpProbeOutcome{}, fmt.Errorf("cloudflare: %w", r1.err)
		}
		avg := (r1.out.LatencyMs + r2.out.LatencyMs) / 2
		if avg < 1 {
			avg = 1
		}
		return httpProbeOutcome{
			LatencyMs:     avg,
			ConnectMs:     avg,
			HTTPStatus:    http.StatusNoContent,
			ResponseKind:  "dual_204",
			EndpointLabel: "cf+google",
		}, nil
	}

	// Shared bounded deadline across all endpoints in the chain (prevents multi-endpoint stalls).
	budgetCtx, budgetCancel := context.WithTimeout(ctx, timeout)
	defer budgetCancel()
	eps := buildModeEndpoints(mode, customURL, providerEP)
	if len(eps) == 0 {
		if mode == probe.QuickModeCustomCF {
			return httpProbeOutcome{}, &httpProbeError{Code: "custom_url_missing"}
		}
		return httpProbeOutcome{}, &httpProbeError{Code: "no_probe_endpoints"}
	}

	// Strict Custom URL mode: warm keep-alive probe with X-Valtis-Colo support and exact HTTP status reporting!
	if mode == probe.QuickModeCustomCF {
		ep := eps[0]
		exp := endpointStatusExpectation(mode, ep)
		out, err := runWarmKeepAliveHTTPProbe(budgetCtx, dialFn, ep.url, timeout, exp, "VALTIS/1.5 CustomProbe", true)
		if err != nil {
			return httpProbeOutcome{}, err
		}
		out.EndpointLabel = ep.label
		return out, nil
	}

	// Staggered Happy-Eyeballs hedge for SmartUniversal (Warm Keep-Alive 2.0!), HappProxy (Cold), and Availability (Fast):
	// Start primary endpoint immediately; if primary errors OR has not answered within hedgeDelay,
	// launch fallback endpoint(s) IN PARALLEL so slow/filtered Cloudflare NEVER starves gstatic 204!
	if (mode == probe.QuickModeSmartUniversal || mode == probe.QuickModeHappProxy || mode == probe.QuickModeAvailability) && len(eps) > 1 {
		hedgeDelay := timeout / 5
		if hedgeDelay < 380*time.Millisecond {
			hedgeDelay = 380 * time.Millisecond
		}
		if hedgeDelay > 750*time.Millisecond {
			hedgeDelay = 750 * time.Millisecond
		}
		type epRes struct {
			idx int
			out httpProbeOutcome
			err error
		}
		resCh := make(chan epRes, len(eps))
		launched := 0
		completed := 0
		var lastErr error

		launch := func(idx int) {
			ep := eps[idx]
			exp := endpointStatusExpectation(mode, ep)
			allowColo := ep.label == "custom" || ep.label == "owner"
			launched++
			go func() {
				rem := time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout)))
				if rem < 200*time.Millisecond {
					resCh <- epRes{idx: idx, err: context.DeadlineExceeded}
					return
				}
				var out httpProbeOutcome
				var err error
				if mode == probe.QuickModeSmartUniversal {
					// VALTIS Smart 2.0: honest 2-phase Warm Keep-Alive RTT (eliminates 3x-5x cold inflation!)
					out, err = runWarmKeepAliveHTTPProbe(budgetCtx, dialFn, ep.url, rem, exp, "VALTIS/1.5 SmartProbe", allowColo)
				} else {
					out, err = runSingleHTTPProbeDetailed(budgetCtx, dialFn, ep.url, rem, exp, allowColo)
				}
				if err != nil {
					resCh <- epRes{idx: idx, err: err}
					return
				}
				epLabel := ep.label
				if idx > 0 {
					epLabel = ep.label + " (резерв)"
				}
				out.EndpointLabel = epLabel
				resCh <- epRes{idx: idx, out: out}
			}()
		}

		launch(0)
		var hedgeTimer *time.Timer
		armHedge := func() {
			if launched < len(eps) {
				if hedgeTimer != nil {
					hedgeTimer.Stop()
				}
				hedgeTimer = time.NewTimer(hedgeDelay)
			}
		}
		armHedge()
		defer func() {
			if hedgeTimer != nil {
				hedgeTimer.Stop()
			}
		}()

		for completed < len(eps) {
			var timerCh <-chan time.Time
			if hedgeTimer != nil && launched < len(eps) {
				timerCh = hedgeTimer.C
			}
			select {
			case r := <-resCh:
				completed++
				if r.err == nil && r.out.LatencyMs > 0 {
					return r.out, nil
				}
				lastErr = r.err
				// NEVER let one endpoint's TLS/refused/HTTP error abort remaining healthy fallback endpoints!
				if launched < len(eps) {
					launch(launched)
					armHedge()
				}
			case <-timerCh:
				if launched < len(eps) {
					launch(launched)
					armHedge()
				}
			case <-budgetCtx.Done():
				if lastErr == nil {
					lastErr = budgetCtx.Err()
				}
				return httpProbeOutcome{}, lastErr
			}
		}
		if lastErr == nil {
			lastErr = context.DeadlineExceeded
		}
		return httpProbeOutcome{}, lastErr
	}

	var lastErr error
	for i, ep := range eps {
		if budgetCtx.Err() != nil {
			break
		}
		rem := time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout)))
		if rem < 250*time.Millisecond {
			break
		}
		stepTimeout := rem
		if len(eps) > 1 && i < len(eps)-1 {
			share := (rem * 55) / 100
			if share >= 750*time.Millisecond {
				stepTimeout = share
			}
		}
		exp := endpointStatusExpectation(mode, ep)
		out, err := runSingleHTTPProbeDetailed(budgetCtx, dialFn, ep.url, stepTimeout, exp, ep.label == "custom" || ep.label == "owner")
		if err == nil {
			epLabel := ep.label
			if i > 0 {
				epLabel = ep.label + " (резерв)"
			}
			out.EndpointLabel = epLabel
			return out, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		if budgetCtx.Err() != nil {
			lastErr = budgetCtx.Err()
		} else {
			lastErr = context.DeadlineExceeded
		}
	}
	return httpProbeOutcome{}, lastErr
}

// sharedXrayBatch launches ONE headless xray.exe process for up to xrayBatchChunkSize unique XHTTP profiles,
// eliminating per-profile OS process spawn storms (5-10x faster, ~10x less RAM, fewer AV heuristics).
type sharedXrayBatch struct {
	cmd      *exec.Cmd
	user     string
	pass     string
	ports    map[int]int    // item index -> local loopback SOCKS5 port
	badItems map[int]string // item index -> config build error (isolated so 1 bad profile never fails the chunk!)
	doneCh   chan struct{}
}

func startSharedXrayBatch(ctx context.Context, profiles []Profile, avoidLocalFakeDNS bool) (*sharedXrayBatch, error) {
	bin := FindXrayBinary()
	if bin == "" {
		return nil, errors.New("xray.exe не найден")
	}
	user := "vb-" + randomSidecarCred()[:10]
	pass := randomSidecarCred()

	inbounds := make([]map[string]any, 0, len(profiles))
	outbounds := make([]map[string]any, 0, len(profiles)*2+1)
	rules := make([]map[string]any, 0, len(profiles))
	ports := make(map[int]int, len(profiles))
	badItems := make(map[int]string)
	var validPortList []int

	for i, p := range profiles {
		port, err := allocateLocalPort()
		if err != nil {
			badItems[i] = "port_alloc_failed"
			continue
		}
		singleRaw, err := BuildXrayConfigJSONWithAuth(p, port, user, pass)
		if err != nil {
			badItems[i] = "config_invalid"
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(singleRaw, &doc); err != nil {
			badItems[i] = "config_invalid"
			continue
		}
		rawObs, _ := doc["outbounds"].([]any)
		var proxyOb map[string]any
		var fragOb map[string]any
		realProxyCount := 0
		for _, item := range rawObs {
			m, _ := item.(map[string]any)
			if m == nil {
				continue
			}
			tag, _ := m["tag"].(string)
			proto := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
			if tag == "frag" && proto == "freedom" {
				fragOb = m
				continue
			}
			// P0 safety invariant: NEVER select freedom/blackhole/dns/loopback as the proxy outbound,
			// even if a malformed full Xray JSON tagged a freedom outbound as "proxy"!
			if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
				continue
			}
			realProxyCount++
			if tag == "proxy" {
				proxyOb = m
			} else if proxyOb == nil {
				// Accept single-outbound Happ JSON profiles regardless of custom outbound tag (e.g. "vless-out", "hy2-fi")
				proxyOb = m
			}
		}
		if proxyOb == nil || realProxyCount != 1 {
			badItems[i] = "config_invalid"
			continue
		}
		inTag := fmt.Sprintf("socks-%d", i)
		outTag := fmt.Sprintf("out-%d", i)
		proxyOb["tag"] = outTag
		if avoidLocalFakeDNS {
			// Ensure Xray resolves the VPN server domain through its built-in DoH/DNS ("UseIP") instead of OS "AsIs" FakeDNS!
			ss, _ := proxyOb["streamSettings"].(map[string]any)
			if ss == nil {
				ss = map[string]any{}
				proxyOb["streamSettings"] = ss
			}
			so, _ := ss["sockopt"].(map[string]any)
			if so == nil {
				so = map[string]any{}
				ss["sockopt"] = so
			}
			curDS := strings.ToLower(strings.TrimSpace(asJSONString(so["domainStrategy"])))
			if curDS == "" || curDS == "asis" {
				so["domainStrategy"] = "UseIP"
			}
		}
		if fragOb != nil {
			fragTag := fmt.Sprintf("frag-%d", i)
			fragOb["tag"] = fragTag
			if ss, ok := proxyOb["streamSettings"].(map[string]any); ok {
				if so, ok := ss["sockopt"].(map[string]any); ok {
					so["dialerProxy"] = fragTag
				}
			}
			outbounds = append(outbounds, fragOb)
		}
		outbounds = append(outbounds, proxyOb)
		inbounds = append(inbounds, map[string]any{
			"tag":      inTag,
			"listen":   "127.0.0.1",
			"port":     port,
			"protocol": "socks",
			"settings": map[string]any{
				"auth": "password",
				"udp":  true,
				"accounts": []map[string]any{
					{"user": user, "pass": pass},
				},
			},
		})
		rules = append(rules, map[string]any{
			"type":        "field",
			"inboundTag":  []string{inTag},
			"outboundTag": outTag,
		})
		ports[i] = port
		validPortList = append(validPortList, port)
	}
	if len(validPortList) == 0 {
		return nil, errors.New("no valid xray profiles in batch")
	}
	outbounds = append(outbounds, map[string]any{"tag": "direct", "protocol": "freedom"})

	dnsServers := []any{"localhost", "https+local://8.8.8.8/dns-query", "8.8.8.8", "1.1.1.1"}
	if avoidLocalFakeDNS {
		// When an external VPN (e.g. Happ FakeDNS 172.19.0.2) or VALTIS TUN is active, avoid calling OS "localhost"
		// DNS first so FakeIP 198.18.x.x never poisons XHTTP server resolution.
		dnsServers = []any{"https+local://8.8.8.8/dns-query", "8.8.8.8", "1.1.1.1", "localhost"}
	}
	batchDoc := map[string]any{
		"log": map[string]any{"loglevel": "error"},
		"dns": map[string]any{
			"servers": dnsServers,
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
	}
	cfgBytes, err := json.Marshal(batchDoc)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(bin, "run", "-c", "stdin:")
	cmd.Dir = filepath.Dir(bin)
	hideChildWindow(cmd)
	cmd.Stdin = bytes.NewReader(cfgBytes)
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr

	doneCh := make(chan struct{})
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		_ = cmd.Wait()
		close(doneCh)
	}()

	// Wait until BOTH first and last inbound listeners are accepting TCP connections (eliminates startup race refused errors).
	checkPorts := []int{validPortList[0]}
	if lastP := validPortList[len(validPortList)-1]; lastP != validPortList[0] {
		checkPorts = append(checkPorts, lastP)
	}
	deadline := time.Now().Add(4000 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, ctx.Err()
		case <-doneCh:
			return nil, fmt.Errorf("shared xray exited: %s", strings.TrimSpace(stderr.String()))
		default:
		}
		allReady := true
		for _, cp := range checkPorts {
			c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", cp), 120*time.Millisecond)
			if derr != nil {
				allReady = false
				break
			}
			_ = c.Close()
		}
		if allReady {
			return &sharedXrayBatch{cmd: cmd, user: user, pass: pass, ports: ports, badItems: badItems, doneCh: doneCh}, nil
		}
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
	_ = cmd.Process.Kill()
	return nil, errors.New("shared xray startup timeout")
}

func (b *sharedXrayBatch) Stop() {
	if b == nil || b.cmd == nil || b.cmd.Process == nil {
		return
	}
	_ = b.cmd.Process.Kill()
	if b.doneCh != nil {
		select {
		case <-b.doneCh:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func (b *sharedXrayBatch) probeItem(ctx context.Context, idx int, mode probe.QuickPingMode, customURL, providerEP string, timeout time.Duration) (httpProbeOutcome, error) {
	port := b.ports[idx]
	auth := &proxy.Auth{User: b.user, Password: b.pass}
	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", port), auth, proxy.Direct)
	if err != nil {
		return httpProbeOutcome{}, err
	}
	cd, hasCtx := dialer.(proxy.ContextDialer)
	dialFn := func(c context.Context, network, addr string) (net.Conn, error) {
		if hasCtx {
			return cd.DialContext(c, network, addr)
		}
		return dialer.Dial(network, addr)
	}
	return runHTTPProbeOverDialer(ctx, dialFn, mode, customURL, providerEP, timeout)
}

// runXrayGroupsShared probes unique Xray profiles using shared multi-inbound xray.exe chunks
// for single-outbound profiles, and dedicated hardened sidecar probes for full multi-outbound Xray JSON balancers
// (such as AUTO / LTE-AUTO configs), sharing the global semaphore and per-host pacing so active VPN TUNs are never flooded.
func runXrayGroupsShared(
	ctx context.Context,
	groups []*xrayRouteGroup,
	opts URLTestOptions,
	tunActive bool,
	sem *semaphore.Weighted,
	emit func(*xrayRouteGroup, probe.QuickResult),
) {
	mode := probe.NormalizeQuickPingMode(string(opts.QuickMode))
	vpnRunning := tunActive || opts.OwnVPNActive
	var batchGroups []*xrayRouteGroup
	var fullJSONGroups []*xrayRouteGroup
	for _, g := range groups {
		// Single-outbound Happ JSON configs (XHTTP / Hysteria2 without balancers/chains) share ONE fast xray.exe batch!
		// Only multi-outbound balancers / dialerProxy chains (AUTO / LTE-AUTO) require dedicated full-JSON sidecars.
		if strings.TrimSpace(g.rep.RawXrayJSON) != "" && !isSingleProxyXrayJSON(g.rep.RawXrayJSON) {
			fullJSONGroups = append(fullJSONGroups, g)
		} else {
			batchGroups = append(batchGroups, g)
		}
	}

	// Launch heavy multi-outbound JSON balancers (AUTO / LTE-AUTO) concurrently in the background
	// so lightweight single-outbound XHTTP nodes NEVER wait behind fwg.Wait()!
	var fwg sync.WaitGroup
	if len(fullJSONGroups) > 0 {
		maxConc := 3
		if vpnRunning {
			// Full-JSON balancers run internal burstObservatory pings to multiple sub-outbounds;
			// cap to 2 under active VPN TUN so we never flood the tunnel.
			maxConc = 2
		}
		if opts.Concurrency > 0 && opts.Concurrency < maxConc {
			maxConc = opts.Concurrency
		}
		jobs := make(chan *xrayRouteGroup, len(fullJSONGroups))
		for _, g := range fullJSONGroups {
			jobs <- g
		}
		close(jobs)
		for w := 0; w < maxConc && w < len(fullJSONGroups); w++ {
			fwg.Add(1)
			go func() {
				defer fwg.Done()
				for g := range jobs {
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)))
						continue
					}
					if sem != nil {
						if err := sem.Acquire(ctx, 1); err != nil {
							emit(g, makeURLTestCancelledResult(g.rep, modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)))
							continue
						}
					}
					res := runXrayQuickPing(ctx, g.rep, opts, tunActive)
					if sem != nil {
						sem.Release(1)
					}
					emit(g, res)
				}
			}()
		}
	}
	defer fwg.Wait()

	groups = batchGroups
	if len(groups) == 0 {
		return
	}
	hostCounts := make(map[string]int, len(groups))
	heavyHosts := make(map[string]bool)
	for _, g := range groups {
		hk := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(g.rep.Address), g.rep.Port))
		hostCounts[hk]++
		if hostCounts[hk] >= 4 {
			heavyHosts[hk] = true
		}
	}
	paceDelay := 80 * time.Millisecond
	heavyDelay := 180 * time.Millisecond
	if opts.DisableHostPace {
		paceDelay = 0
		heavyDelay = 0
	}
	pacer := newHostPacer(paceDelay, heavyDelay, heavyHosts)

	for start := 0; start < len(groups); start += xrayBatchChunkSize {
		if ctx.Err() != nil {
			for i := start; i < len(groups); i++ {
				emit(groups[i], makeURLTestCancelledResult(groups[i].rep, modeMethodLabel(mode, groups[i].rep.Protocol, opts.ProviderEndpoint)))
			}
			return
		}
		end := start + xrayBatchChunkSize
		if end > len(groups) {
			end = len(groups)
		}
		chunk := groups[start:end]
		reps := make([]Profile, len(chunk))
		for i, g := range chunk {
			reps[i] = g.rep
		}

		batch, berr := startSharedXrayBatch(ctx, reps, vpnRunning)
		if berr != nil {
			probe.LogDebug("[quick-xray-batch] shared batch start failed (%v); falling back to per-profile sidecar", berr)
			// Safe fallback: if a malformed URI prevented batch startup, probe items individually so valid ones still succeed.
			for _, g := range chunk {
				if ctx.Err() != nil {
					emit(g, makeURLTestCancelledResult(g.rep, modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)))
					continue
				}
				emit(g, runXrayQuickPing(ctx, g.rep, opts, tunActive))
			}
			continue
		}

		conc := opts.Concurrency
		maxConc := 8
		switch probe.NormalizePingLoadMode(string(opts.LoadMode)) {
		case probe.PingLoadBlocks:
			maxConc = 4
			if vpnRunning {
				maxConc = 3
			}
		case probe.PingLoadMedium:
			maxConc = 6
			if vpnRunning {
				maxConc = 4
			}
		case probe.PingLoadAllAtOnce:
			maxConc = 14
			if vpnRunning {
				maxConc = 8
			}
		default:
			if vpnRunning {
				maxConc = 4
			}
		}
		if conc <= 0 || conc > maxConc {
			conc = maxConc
		}
		jobs := make(chan int, len(chunk))
		for i := range chunk {
			jobs <- i
		}
		close(jobs)

		var cwg sync.WaitGroup
		for w := 0; w < conc && w < len(chunk); w++ {
			cwg.Add(1)
			go func() {
				defer cwg.Done()
				for idx := range jobs {
					g := chunk[idx]
					effMode, effCustom, effProv := opts.effectivePingForProfile(g.rep)
					label := modeMethodLabel(effMode, g.rep.Protocol, effProv)
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, label))
						continue
					}
					if badCode, isBad := batch.badItems[idx]; isBad {
						res := makeURLTestErrorResult(g.rep, label, badCode)
						res.TUNActive = vpnRunning
						res.QuickMode = string(effMode)
						res.EndpointKey = quickCacheEndpointKey(effMode, effCustom, effProv)
						emit(g, res)
						continue
					}
					if sem != nil {
						if err := sem.Acquire(ctx, 1); err != nil {
							emit(g, makeURLTestCancelledResult(g.rep, label))
							continue
						}
					}
					hk := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(g.rep.Address), g.rep.Port))
					var releaseHost func()
					if hostCounts[hk] > 1 && !opts.DisableHostPace {
						if rel, perr := pacer.acquire(ctx, hk); perr == nil {
							releaseHost = rel
						} else {
							if sem != nil {
								sem.Release(1)
							}
							emit(g, makeURLTestCancelledResult(g.rep, label))
							continue
						}
					}

					probeTimeout := opts.Timeout
					if effMode == probe.QuickModeAvailability {
						probeTimeout = AvailabilityFastTimeout
						if vpnRunning {
							probeTimeout = 4500 * time.Millisecond
						}
					} else if vpnRunning && probeTimeout < ActiveVPNURLTestTimeout {
						probeTimeout = ActiveVPNURLTestTimeout
					} else if probeTimeout < DefaultURLTestTimeout {
						probeTimeout = DefaultURLTestTimeout
					}
					itemCtx := ctx
					var itemCancel context.CancelFunc
					if effMode == probe.QuickModeAvailability {
						itemCtx, itemCancel = context.WithTimeout(ctx, probeTimeout)
					}
					out, err := batch.probeItem(itemCtx, idx, effMode, effCustom, effProv, probeTimeout)
					if itemCancel != nil {
						itemCancel()
					}
					// Single clean retry on transient timeout/reset/EOF with bounded timeout budget
					errCode1 := classifyURLTestError(err)
					if err != nil && ctx.Err() == nil && opts.Retries > 0 && effMode != probe.QuickModeAvailability &&
						(errCode1 == "timeout" || errCode1 == "eof_closed" || errCode1 == "reset_by_dpi") {
						retryTimer := time.NewTimer(180 * time.Millisecond)
						select {
						case <-ctx.Done():
							retryTimer.Stop()
							if releaseHost != nil {
								releaseHost()
							}
							if sem != nil {
								sem.Release(1)
							}
							emit(g, makeURLTestCancelledResult(g.rep, label))
							continue
						case <-retryTimer.C:
						}
						if out2, err2 := batch.probeItem(ctx, idx, effMode, effCustom, effProv, probeTimeout); err2 == nil && out2.LatencyMs > 0 {
							out, err = out2, nil
						} else if err2 != nil {
							err = err2
						}
					}
					if releaseHost != nil {
						releaseHost()
					}
					if sem != nil {
						sem.Release(1)
					}

					epKey := quickCacheEndpointKey(effMode, effCustom, effProv)
					if err == nil && out.LatencyMs > 0 {
						st := probe.QuickStatusOK
						if effMode != probe.QuickModeAvailability && out.LatencyMs > probe.DegradedLatencyMs {
							st = probe.QuickStatusDegraded
						}
						now := time.Now()
						res := probe.QuickResult{
							LocationID:        g.rep.ID,
							Name:              g.rep.Name,
							Protocol:          g.rep.Protocol,
							Target:            g.rep.Address,
							Method:            probe.LayerProtocol,
							MethodLabel:       label,
							EndpointLabel:     out.EndpointLabel,
							EndpointKey:       epKey,
							QuickMode:         string(effMode),
							AvailabilityOnly:  effMode == probe.QuickModeAvailability,
							CloudflareColo:    out.CloudflareColo,
							ExitIP:            out.ExitIP,
							OutboundUsed:      "xray-batch",
							TUNActive:         tunActive,
							OwnVPNActive:      opts.OwnVPNActive,
							ExternalTUNActive: tunActive,
							Slow:              effMode != probe.QuickModeAvailability && out.LatencyMs >= probe.SlowLatencyThresholdMs,
							LatencyMs:         out.LatencyMs,
							ConnectMs:         out.ConnectMs,
							HTTPStatus:        out.HTTPStatus,
							ConnectionReused:  out.ConnectionReused,
							ResponseKind:      out.ResponseKind,
							RawProbes:         []int{out.LatencyMs},
							Status:            st,
							HostKind:          probe.ClassifyHost(g.rep.Address),
							CacheSource:       probe.CacheSourceLive,
							Timestamp:         now,
							TimestampUnixMs:   now.UnixMilli(),
						}
						res = applySpikePolicy(ctx, res, opts.PrevLatencies[g.rep.ID], opts, func(rctx context.Context) (int, bool) {
							rout, rerr := batch.probeItem(rctx, idx, effMode, effCustom, effProv, probeTimeout)
							if rerr == nil && rout.LatencyMs > 0 {
								return rout.LatencyMs, true
							}
							return -1, false
						})
						emit(g, res)
						continue
					}
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, label))
						continue
					}
					errCode := classifyURLTestError(err)
					httpStatus := extractHTTPStatus(err)
					probe.LogDebug("[quick-xray-batch] loc=%s mode=%s status=%s http=%d", g.rep.Name, effMode, errCode, httpStatus)
					// If shared-batch XHTTP timed out or hit transient EOF/reset, verify once via an isolated clean xray.exe sidecar
					// before concluding failure to eliminate shared-process xmux/HTTP2 stalls.
					if (errCode == "timeout" || errCode == "eof_closed" || errCode == "reset_by_dpi") && ctx.Err() == nil && effMode != probe.QuickModeAvailability {
						acquiredIso := true
						if sem != nil {
							if aerr := sem.Acquire(ctx, 1); aerr != nil {
								acquiredIso = false
							}
						}
						if acquiredIso {
							isoOpts := opts
							isoOpts.Retries = 0
							isoOpts.Timeout = probeTimeout
							isoRes := runXrayQuickPing(ctx, g.rep, isoOpts, tunActive)
							if sem != nil {
								sem.Release(1)
							}
							if isoRes.LatencyMs > 0 && (isoRes.Status == probe.QuickStatusOK || isoRes.Status == probe.QuickStatusDegraded) {
								emit(g, isoRes)
								continue
							}
						}
					}
					res := makeURLTestErrorResult(g.rep, label, errCode)
					if errCode == "timeout" {
						res.Status = probe.QuickStatusTimeout
					}
					res.HTTPStatus = httpStatus
					res.TUNActive = tunActive
					res.OwnVPNActive = opts.OwnVPNActive
					res.ExternalTUNActive = tunActive
					res.QuickMode = string(effMode)
					res.EndpointKey = epKey
					res.AvailabilityOnly = effMode == probe.QuickModeAvailability
					// On ambiguous timeouts only (skip in availability_only to keep budget tight, never mask hard errors, respect LockedIPs),
					// record physical-NIC TCP reachability strictly as diagnostic metadata (NEVER upgrade status to Degraded/working!).
					if effMode != probe.QuickModeAvailability && !opts.LockedIPs[g.rep.ID] && errCode == "timeout" && ctx.Err() == nil && probe.ClassifyHost(g.rep.Address) == probe.HostKindWAN {
						if tcpOK, _ := probe.CheckDirectTCPReachable(ctx, g.rep.Address, g.rep.Port, extractProfileSNI(g.rep), 1200*time.Millisecond); tcpOK {
							res.TCPFallbackOK = true
						}
					}
					emit(g, res)
				}
			}()
		}
		cwg.Wait()
		batch.Stop()
	}
}
