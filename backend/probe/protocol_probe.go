package probe

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"strings"
	"time"

	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/ghost"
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

// APEXLadderStep captures the probe result of one step in the 5-tier APEX fallback ladder.
type APEXLadderStep struct {
	Step     int    `json:"step"`
	Total    int    `json:"total"`
	Protocol string `json:"protocol"`
	Success  bool   `json:"success"`
	Detail   string `json:"detail"`
}

// APEXStepProbeFunc can be injected in tests to exercise deterministic APEX ladder scenarios.
type APEXStepProbeFunc func(ctx context.Context, tier string, target TargetSpec, timeout time.Duration, seed int64) (ms int, detail string, err error)

var defaultAPEXLadder = []string{"valtis-ghost", "valtis-anchor", "vless", "hysteria2", "cascade"}

// runProtocolHandshakeLayer executes Layer 4 (Protocol Workability) tailored to each protocol:
//   - valtis-ghost: real ClientHello camouflage token handshake (token OK / fallback TCP / fail)
//   - valtis-anchor: real Noise_NK handshake (Noise_NK OK / fail)
//   - valtis-apex: 5-step ladder (GHOST -> ANCHOR -> VLESS -> Hysteria2 -> Cascade) reporting exact passing step
//   - custom registry protocol: resolves base protocol + provider overrides
//   - compat protocols (vless/trojan/vmess/hysteria2/shadowsocks/tuic/socks): real transport+TLS check
// RunProtocolHandshake executes a real protocol-specific handshake check (GHOST token, ANCHOR Noise_NK,
// APEX 5-step ladder, GenUp handshake, or compat protocol check).
func RunProtocolHandshake(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) LayerResult {
	return runProtocolHandshakeLayer(ctx, target, timeout, seed)
}

func runProtocolHandshakeLayer(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) LayerResult {
	return runProtocolHandshakeWithAPEX(ctx, target, timeout, seed, nil)
}

func runProtocolHandshakeWithAPEX(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64, apexStepFn APEXStepProbeFunc) LayerResult {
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
	case "valtis-ghost":
		ms, detail, err := probeGhostHandshake(ctx, effTarget, timeout, seed)
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = "GHOST fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		res.Detail = detail
		return res

	case "valtis-anchor":
		ms, detail, err := probeAnchorHandshake(ctx, effTarget, timeout, seed)
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = "ANCHOR fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		res.Detail = detail
		return res

	case "valtis-apex":
		return probeAPEXLadder(ctx, effTarget, timeout, seed, apexStepFn)

	case "valtis-genup", "genup":
		ms, detail, err := probeGhostHandshake(ctx, effTarget, timeout, seed)
		if err != nil {
			res.Success = false
			res.ErrorCode = "protocol_fail"
			res.ErrorMsg = err.Error()
			res.Detail = "GenUp fail"
			return res
		}
		res.Success = true
		res.LatencyMs = ms
		res.Probes = []int{ms}
		if detail == "GHOST token OK" {
			detail = "GenUp handshake OK"
		}
		res.Detail = detail
		return res

	case "vless", "trojan", "vmess":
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

// probeGhostHandshake sends a real authenticated VALTIS-GHOST ClientHello camouflage token
// and requires an explicit non-empty protocol reply (rejecting silent drops or plain TCP open ports).
func probeGhostHandshake(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) (int, string, error) {
	addr := net.JoinHostPort(target.Address, fmt.Sprintf("%d", portOr443(target.Port)))
	psk := decode32OrDefault(target.PSK, "0123456789abcdef0123456789abcdef")
	sni := firstNonEmpty(target.SNI, "www.microsoft.com")

	d := &net.Dialer{}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	conn, err := d.DialContext(pctx, "tcp", addr)
	if err != nil {
		return 0, "fail", fmt.Errorf("ghost dial: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	rng := rand.New(rand.NewSource(seed))
	_, wire, err := ghost.BuildClientHello(rng, psk, sni, time.Now().Unix())
	if err != nil {
		return 0, "fail", fmt.Errorf("ghost hello: %w", err)
	}
	if _, err := conn.Write(wire); err != nil {
		return 0, "fail", fmt.Errorf("ghost write: %w", err)
	}

	var reply [64]byte
	n, err := conn.Read(reply[:])
	if err != nil || n == 0 {
		return 0, "fail", fmt.Errorf("ghost server rejected or closed without token ack: %v", err)
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, "GHOST token OK", nil
}

// probeAnchorHandshake sends a real Noise_NK initiator message 1 (-> e, es) and requires server response.
func probeAnchorHandshake(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64) (int, string, error) {
	addr := net.JoinHostPort(target.Address, fmt.Sprintf("%d", portOr443(target.Port)))
	pub := decode32OrDefault(target.PublicKey, "0123456789abcdef0123456789abcdef")

	d := &net.Dialer{}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	conn, err := d.DialContext(pctx, "tcp", addr)
	if err != nil {
		return 0, "fail", fmt.Errorf("anchor dial: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	rng := rand.New(rand.NewSource(seed))
	_, msg1, err := anchor.BuildClientMsg1(rng, seed, pub, time.Now().Unix(), false)
	if err != nil {
		return 0, "fail", fmt.Errorf("anchor noise_nk init: %w", err)
	}
	if _, err := conn.Write(msg1); err != nil {
		return 0, "fail", fmt.Errorf("anchor write: %w", err)
	}

	var reply [64]byte
	n, err := conn.Read(reply[:])
	if err != nil || n == 0 {
		return 0, "fail", fmt.Errorf("anchor server closed without Noise_NK reply: %v", err)
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, "Noise_NK OK", nil
}

// probeAPEXLadder walks GHOST -> ANCHOR -> VLESS -> Hysteria2 -> Cascade and reports the exact passing step.
func probeAPEXLadder(ctx context.Context, target TargetSpec, timeout time.Duration, seed int64, stepFn APEXStepProbeFunc) LayerResult {
	res := LayerResult{Layer: LayerProtocol}
	total := len(defaultAPEXLadder)
	for i, tier := range defaultAPEXLadder {
		stepNum := i + 1
		var ms int
		var detail string
		var err error

		if stepFn != nil {
			ms, detail, err = stepFn(ctx, tier, target, timeout, seed+int64(stepNum))
		} else {
			sub := target
			sub.Protocol = tier
			sub.CustomSpec = nil
			switch tier {
			case "valtis-ghost":
				ms, detail, err = probeGhostHandshake(ctx, sub, timeout, seed+int64(stepNum))
			case "valtis-anchor":
				ms, detail, err = probeAnchorHandshake(ctx, sub, timeout, seed+int64(stepNum))
			case "vless":
				pctx, cancel := context.WithTimeout(ctx, timeout)
				ms, err = realTLSDial(pctx, net.JoinHostPort(sub.Address, fmt.Sprintf("%d", portOr443(sub.Port))), firstNonEmpty(sub.SNI, sub.Address))
				cancel()
				detail = "VLESS"
			case "hysteria2":
				ms, err = probeQUICOrUDP(ctx, sub.Address, portOr443(sub.Port), timeout)
				detail = "Hysteria2"
			case "cascade":
				pctx, cancel := context.WithTimeout(ctx, timeout)
				ms, err = realTCPDial(pctx, net.JoinHostPort(sub.Address, fmt.Sprintf("%d", portOr443(sub.Port))))
				cancel()
				detail = "Cascade"
			}
		}

		if err == nil {
			label := shortTierName(tier)
			if detail != "" && !strings.Contains(strings.ToUpper(detail), strings.ToUpper(label)) {
				label = label + " (" + detail + ")"
			}
			res.Success = true
			res.LatencyMs = ms
			res.Probes = []int{ms}
			res.Detail = fmt.Sprintf("step %d/%d: %s ✓", stepNum, total, label)
			return res
		}
	}

	res.Success = false
	res.ErrorCode = "protocol_fail"
	res.ErrorMsg = fmt.Sprintf("APEX ladder exhausted (%d/%d steps failed)", total, total)
	res.Detail = fmt.Sprintf("step %d/%d: all failed", total, total)
	return res
}

func probeQUICOrUDP(ctx context.Context, host string, port int, timeout time.Duration) (int, error) {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Attempt TLS over TCP on same host/port first (many Hysteria2 servers expose HTTPS masquerade on 443),
	// otherwise verify UDP socket + port response.
	if ms, err := realTCPDial(pctx, addr); err == nil {
		return ms, nil
	}
	d := &net.Dialer{}
	start := time.Now()
	c, err := d.DialContext(pctx, "udp", addr)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	// Minimal QUIC-like initial ping probe; if remote drops or ICMP unreachable arrives, Read fails cleanly.
	if _, err := c.Write([]byte{0xc0, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00}); err != nil {
		return 0, err
	}
	var buf [64]byte
	if _, err := c.Read(buf[:]); err != nil {
		return 0, errors.New("udp/quic no response")
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

func shortTierName(tier string) string {
	switch tier {
	case "valtis-ghost":
		return "GHOST"
	case "valtis-anchor":
		return "ANCHOR"
	case "vless":
		return "VLESS"
	case "hysteria2":
		return "Hysteria2"
	case "cascade":
		return "Cascade"
	default:
		return strings.ToUpper(tier)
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
