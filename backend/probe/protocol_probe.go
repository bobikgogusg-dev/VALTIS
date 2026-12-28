package probe

import (
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	utls "github.com/metacubex/utls"

	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/protocols/registry"
)

// TargetSpec describes the server and protocol parameters for a 5-layer probe.
type TargetSpec struct {
	LocationID string                      `json:"locationId"`
	Name       string                      `json:"name"`
	Protocol   string                      `json:"protocol"`
	Address    string                      `json:"address"`
	Port       int                         `json:"port"`
	SNI        string                      `json:"sni,omitempty"`
	PublicKey  string                      `json:"publicKey,omitempty"`
	PSK        string                      `json:"psk,omitempty"`
	RawURI     string                      `json:"rawUri,omitempty"`
	DataURL    string                      `json:"dataUrl,omitempty"`
	CustomSpec *registry.CustomProtocolSpec `json:"customSpec,omitempty"`
}

// AegisGearStep captures the probe result of one gear in the 5-gear VALTIS-Aegis adaptive ladder.
type AegisGearStep struct {
	Step    int    `json:"step"`
	Total   int    `json:"total"`
	Gear    string `json:"gear"`
	Success bool   `json:"success"`
	Detail  string `json:"detail"`
}

// AegisStepProbeFunc can be injected in tests to exercise deterministic VALTIS-Aegis gear escalation scenarios.
type AegisStepProbeFunc func(ctx context.Context, gear string, target TargetSpec, timeout time.Duration, seed int64) (ms int, detail string, err error)

var defaultAegisLadder = []string{
	string(aegis.GearXHTTPReality),
	string(aegis.GearVisionReality),
	string(aegis.GearAnyTLSPad),
	string(aegis.GearXHTTPCDN),
	string(aegis.GearRUBridge),
}

// RunProtocolHandshake executes a real protocol-specific handshake check (VALTIS-Aegis adaptive gear check,
// AnyTLS, VLESS/Trojan/VMess TLS, Hysteria2/TUIC QUIC, or compat TCP).
func RunProtocolHandshake(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) LayerResult {
	return runProtocolHandshakeLayer(ctx, target, timeout, seed)
}

func runProtocolHandshakeLayer(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) LayerResult {
	return runProtocolHandshakeWithAegis(ctx, target, timeout, seed, nil)
}

func runProtocolHandshakeWithAegis(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64, aegisStepFn AegisStepProbeFunc) LayerResult {
	res := LayerResult{Layer: LayerProtocol}
	proto := strings.ToLower(strings.TrimSpace(target.Protocol))
	effTarget := target

	// Apply custom registry overrides if this is a plugin protocol
	if target.CustomSpec != nil {
		proto = strings.ToLower(strings.TrimSpace(target.CustomSpec.Base))
		if len(target.CustomSpec.Overrides.SNIPool) > 0 && effTarget.SNI == "" {
			effTarget.SNI = target.CustomSpec.Overrides.SNIPool[0]
		}
		if target.CustomSpec.Overrides.Seed != 0 {
			seed = target.CustomSpec.Overrides.Seed
		}
	}

	switch proto {
	case "valtis-aegis", "aegis":
		if aegisStepFn != nil {
			return probeAegisLadder(ctx, effTarget, timeout, seed, aegisStepFn)
		}
		ms, detail, err := probeAegisHandshake(ctx, effTarget, timeout, seed)
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = "VALTIS-Aegis fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		res.Detail = detail
		return res

	case "vless", "anytls", "trojan", "vmess":
		// Compat TLS-wrapped protocols require both TCP and TLS+SNI handshake success.
		addr := net.JoinHostPort(effTarget.Address, fmt.Sprintf("%d", portOr443(effTarget.Port)))
		sni := firstNonEmpty(effTarget.SNI, effTarget.Address)
		pctx, cancel := context.WithTimeout(ctx, timeout)
		ms, err := realTLSDial(pctx, addr, sni)
		cancel()
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = strings.ToUpper(proto) + " fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		res.Detail = strings.ToUpper(proto) + " TLS OK"
		return res

	case "hysteria2", "tuic":
		ms, err := probeQUICOrUDP(ctx, effTarget.Address, portOr443(effTarget.Port), timeout)
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = strings.ToUpper(proto) + " fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		res.Detail = strings.ToUpper(proto) + " OK"
		return res

	default:
		// Shadowsocks / SOCKS5 / generic TCP protocol
		addr := net.JoinHostPort(effTarget.Address, fmt.Sprintf("%d", portOr443(effTarget.Port)))
		pctx, cancel := context.WithTimeout(ctx, timeout)
		ms, err := realTCPDial(pctx, addr)
		cancel()
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = strings.ToUpper(firstNonEmpty(proto, "TCP")) + " fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		res.Detail = strings.ToUpper(firstNonEmpty(proto, "TCP")) + " OK"
		return res
	}
}

// probeAegisHandshake verifies a live VALTIS-Aegis endpoint WITHOUT transmitting raw 112-byte non-TLS
// high-entropy blobs on public WAN networks (preventing GFW Ex1-Ex5 fully-encrypted blocking & Go JA3 leaks).
// On public WAN hosts it performs a Chrome uTLS 1.3 handshake matching the gear SNI; on loopback test fixtures
// it executes the CSPRNG-backed ClientHello check.
func probeAegisHandshake(ctx context.Context, target TargetSpec, timeout time.Duration, _ int64) (int, string, error) {
	addr := net.JoinHostPort(target.Address, fmt.Sprintf("%d", portOr443(target.Port)))
	sni := firstNonEmpty(target.SNI, "www.microsoft.com")

	d := &net.Dialer{Timeout: timeout}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Public WAN endpoints: strictly Chrome uTLS 1.3 (never raw 112-byte random blob or Go stdlib crypto/tls)
	if ClassifyHost(target.Address) != HostKindLoopback {
		start := time.Now()
		conn, err := d.DialContext(pctx, "tcp", addr)
		if err != nil {
			return 0, "fail", fmt.Errorf("aegis dial: %w", err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(timeout))
		uConn := utls.UClient(conn, &utls.Config{
			ServerName: sni,
			MinVersion: utls.VersionTLS13,
		}, utls.HelloChrome_Auto)
		if err := uConn.HandshakeContext(pctx); err != nil {
			return 0, "fail", fmt.Errorf("aegis utls handshake: %w", err)
		}
		ms := int(time.Since(start).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		return ms, "VALTIS-Aegis uTLS OK", nil
	}

	// Local loopback unit-test path using cryptographic RNG (never deterministic math/rand(42))
	psk := decode32OrDefault(target.PSK, "")
	if len(psk) < 32 {
		psk = make([]byte, 32)
		_, _ = crand.Read(psk)
	}
	start := time.Now()
	conn, err := d.DialContext(pctx, "tcp", addr)
	if err != nil {
		return 0, "fail", fmt.Errorf("aegis dial: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	_, wire, err := aegis.BuildClientHello(crand.Reader, psk, sni, time.Now().Unix())
	if err != nil {
		return 0, "fail", fmt.Errorf("aegis hello: %w", err)
	}
	if _, err := conn.Write(wire); err != nil {
		return 0, "fail", fmt.Errorf("aegis write: %w", err)
	}

	var reply [64]byte
	n, err := conn.Read(reply[:])
	if err != nil || n == 0 {
		return 0, "fail", fmt.Errorf("aegis server rejected or closed without reply: %v", err)
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, "VALTIS-Aegis OK", nil
}

// probeAegisLadder walks the 5 interoperable VALTIS-Aegis gears and reports the exact passing gear.
func probeAegisLadder(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64, stepFn AegisStepProbeFunc) LayerResult {
	res := LayerResult{Layer: LayerProtocol}
	total := len(defaultAegisLadder)
	for i, gear := range defaultAegisLadder {
		stepNum := i + 1
		var ms int
		var detail string
		var err error

		if stepFn != nil {
			ms, detail, err = stepFn(ctx, gear, target, timeout, seed+int64(stepNum))
		} else {
			pctx, cancel := context.WithTimeout(ctx, timeout)
			ms, err = realTLSDial(pctx, net.JoinHostPort(target.Address, fmt.Sprintf("%d", portOr443(target.Port))), firstNonEmpty(target.SNI, target.Address))
			cancel()
			detail = shortGearName(gear)
		}

		if err == nil {
			label := shortGearName(gear)
			if detail != "" && !strings.Contains(strings.ToUpper(detail), strings.ToUpper(label)) {
				label = label + " (" + detail + ")"
			}
			res.Success = true
			res.LatencyMs = ms
			res.Probes = []int{ms}
			res.Detail = fmt.Sprintf("gear %d/%d: %s OK", stepNum, total, label)
			return res
		}
	}

	res.Success = false
	res.ErrorCode = "protocol_fail"
	res.ErrorMsg = fmt.Sprintf("VALTIS-Aegis ladder exhausted (%d/%d gears failed)", total, total)
	res.Detail = fmt.Sprintf("gear %d/%d: all failed", total, total)
	return res
}

func probeQUICOrUDP(ctx context.Context, host string, port int, timeout time.Duration) (int, error) {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d := &net.Dialer{}
	start := time.Now()
	c, err := d.DialContext(pctx, "udp", addr)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	// RFC 9000 Section 14.1: QUIC Initial datagrams MUST be at least 1200 bytes (servers silently drop short packets).
	// Use an unsupported version negotiation trigger (0x0a0a0a0a) so compliant QUIC/Hysteria2/TUIC servers respond promptly.
	pkt := make([]byte, 1200)
	pkt[0] = 0xc0 // Long Header, Initial
	pkt[1], pkt[2], pkt[3], pkt[4] = 0x0a, 0x0a, 0x0a, 0x0a
	pkt[5] = 8 // DCID len = 8
	_, _ = crand.Read(pkt[6:14])
	pkt[14] = 8 // SCID len = 8
	_, _ = crand.Read(pkt[15:23])
	if _, err := c.Write(pkt); err != nil {
		return 0, err
	}
	var buf [128]byte
	n, err := c.Read(buf[:])
	if err != nil || n == 0 {
		return 0, errors.New("udp/quic no response")
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

func shortGearName(gear string) string {
	switch gear {
	case string(aegis.GearXHTTPReality):
		return "XHTTP-REALITY"
	case string(aegis.GearVisionReality):
		return "Vision-REALITY"
	case string(aegis.GearAnyTLSPad):
		return "AnyTLS"
	case string(aegis.GearXHTTPCDN):
		return "XHTTP-CDN"
	case string(aegis.GearRUBridge):
		return "RU-Bridge"
	default:
		return strings.ToUpper(gear)
	}
}

func portOr443(p int) int {
	if p <= 0 || p > 65535 {
		return 443
	}
	return p
}

func decode32OrDefault(raw, fallback string) []byte {
	if raw != "" {
		if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(b) == 32 {
			return b
		}
		if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
			return b
		}
	}
	return []byte(fallback)
}
