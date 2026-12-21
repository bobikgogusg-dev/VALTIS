package aegis

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	utls "github.com/metacubex/utls"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

var _ adapter.Outbound = (*Outbound)(nil)

// Outbound implements sing-box adapter.Outbound for VALTIS-Aegis.
type Outbound struct {
	tag     string
	cfg     Config
	logger  log.ContextLogger
	gearbox *Gearbox
	mu      sync.Mutex
	attempt int
}

// RegisterOutbound registers "valtis-aegis" and "aegis" into sing-box's outbound registry.
func RegisterOutbound(reg *outbound.Registry) {
	outbound.Register[Config](reg, TypeName, NewOutbound)
	outbound.Register[Config](reg, TypeAlias, NewOutbound)
}

// NewOutbound constructs a validated VALTIS-Aegis sing-box CustomOutbound.
func NewOutbound(_ context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options Config) (adapter.Outbound, error) {
	if err := options.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	gb, err := NewGearbox(options)
	if err != nil {
		return nil, err
	}
	return &Outbound{
		tag:     tag,
		cfg:     options,
		logger:  logger,
		gearbox: gb,
	}, nil
}

func (o *Outbound) Type() string      { return TypeName }
func (o *Outbound) Tag() string       { return o.tag }
func (o *Outbound) Network() []string { return []string{N.NetworkTCP, N.NetworkUDP} }
func (o *Outbound) Dependencies() []string {
	return nil
}
func (o *Outbound) Config() Config    { return o.cfg }
func (o *Outbound) Gearbox() *Gearbox { return o.gearbox }

// DialContext opens a strict uTLS 1.3 connection (Chrome fingerprint, strict certificate verification,
// ZERO plaintext TCP fallback and ZERO raw 112-byte GFW-triggering blobs on port 443).
func (o *Outbound) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	o.mu.Lock()
	o.attempt++
	o.mu.Unlock()

	eff, _ := o.cfg.EffectiveConfig()
	targetHost, targetPort := eff.EffectiveDialHost(o.gearbox.ActiveGear())
	target := net.JoinHostPort(targetHost, strconv.Itoa(targetPort))
	timeout := time.Duration(eff.HandshakeTimeoutMs) * time.Millisecond
	dialer := &net.Dialer{Timeout: timeout}
	donor := o.gearbox.CurrentSNIDonor()
	if o.gearbox.ActiveGear() == GearRUBridge {
		donor = eff.EffectiveBridgeSNI()
	} else if o.gearbox.ActiveGear() == GearAnyTLSPad {
		donor = eff.EffectiveAnyTLSSNI()
	}

	rawConn, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		o.gearbox.Observe(TelemetrySample{SYNTimeout: true})
		return nil, fmt.Errorf("aegis dial %s: %w", target, err)
	}

	// Use uTLS HelloChrome_Auto (never Go stdlib crypto/tls!) and NEVER fall back to unencrypted raw TCP.
	uConn := utls.UClient(rawConn, &utls.Config{
		ServerName: donor,
		MinVersion: utls.VersionTLS13,
	}, utls.HelloChrome_Auto)
	_ = uConn.SetDeadline(time.Now().Add(timeout))
	if herr := uConn.HandshakeContext(ctx); herr != nil {
		_ = rawConn.Close()
		o.gearbox.Observe(TelemetrySample{TLSHandshakeReset: true})
		return nil, fmt.Errorf("aegis utls handshake %s (sni=%s): %w", target, donor, herr)
	}
	_ = uConn.SetDeadline(time.Time{})
	o.gearbox.Start(true)
	return uConn, nil
}

func (o *Outbound) ListenPacket(_ context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	return nil, fmt.Errorf("aegis: UDP packet listener routed over TCP/HTTP2 multiplexed stream")
}

// BuildSingBoxOutboundMap builds the concrete sing-box 1.14 outbound JSON map for gears executed natively
// inside sing-box (GearVisionReality, GearAnyTLSPad, GearRUBridge), including TLS record/disorder fragmentation.
func BuildSingBoxOutboundMap(rawCfg Config, gear GearID) map[string]any {
	cfg, _ := rawCfg.EffectiveConfig()
	if !IsValidGear(gear) {
		gear = cfg.ActiveGear
	}

	host, port := cfg.EffectiveDialHost(gear)
	sni := cfg.SNI
	if gear == GearRUBridge {
		sni = cfg.EffectiveBridgeSNI()
	}

	if gear == GearAnyTLSPad {
		pass := firstNonEmpty(cfg.AnyTLSPassword, cfg.UUID)
		tlsObj := map[string]any{
			"enabled":     true,
			"server_name": cfg.EffectiveAnyTLSSNI(),
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": cfg.Fingerprint,
			},
		}
		applyTLSFragment(tlsObj, cfg.TLSFragment, false)
		return map[string]any{
			"type":        "anytls",
			"tag":         "proxy",
			"server":      host,
			"server_port": port,
			"password":    pass,
			"tls":         tlsObj,
		}
	}

	// Default native sing-box execution: VLESS + REALITY + XTLS-Vision (GearVisionReality / GearRUBridge)
	tlsObj := map[string]any{
		"enabled":     true,
		"server_name": sni,
		"utls": map[string]any{
			"enabled":     true,
			"fingerprint": cfg.Fingerprint,
		},
	}
	hasReality := cfg.PublicKey != ""
	if hasReality {
		tlsObj["reality"] = map[string]any{
			"enabled":    true,
			"public_key": cfg.PublicKey,
			"short_id":   cfg.ShortID,
		}
	}
	applyTLSFragment(tlsObj, cfg.TLSFragment, hasReality)

	return map[string]any{
		"type":        "vless",
		"tag":         "proxy",
		"server":      host,
		"server_port": port,
		"uuid":        cfg.UUID,
		"flow":        "xtls-rprx-vision",
		"tls":         tlsObj,
	}
}

// UsesXraySidecar reports whether the selected VALTIS-Aegis gear should execute through bundled Xray-core 26.11
// (to unlock full XHTTP + xmux + xPaddingObfsMode + ML-KEM-768 + downloadSettings).
func UsesXraySidecar(cfg Config, gear GearID) bool {
	if !IsValidGear(gear) {
		gear = cfg.ActiveGear
	}
	if gear == GearXHTTPReality || gear == GearXHTTPCDN {
		return true
	}
	return strings.TrimSpace(cfg.PostQuantumKey) != "" && !strings.EqualFold(cfg.PostQuantumKey, "none")
}

// BuildXrayClientURI produces the concrete standard `vless://` URI fed into Xray-core sidecar for XHTTP/CDN gears.
func BuildXrayClientURI(rawCfg Config, gear GearID) (string, error) {
	if err := rawCfg.NormalizeAndValidate(); err != nil {
		return "", err
	}
	cfg, headers := rawCfg.EffectiveConfig()
	if !IsValidGear(gear) {
		gear = cfg.ActiveGear
	}
	extra := buildXHTTPExtra(cfg, headers)
	if gear == GearXHTTPCDN && (cfg.CDNDomain != "" || cfg.CDNAddress != "") {
		addr := firstNonEmpty(cfg.CDNAddress, cfg.CDNDomain)
		dom := firstNonEmpty(cfg.CDNDomain, cfg.CDNAddress)
		path := firstNonEmpty(cfg.CDNPath, cfg.XHTTPPath)
		return buildVLESSXHTTPURI(cfg, addr, cfg.CDNPort, "tls", dom, path, dom, extra, GearXHTTPCDN, cfg.Name), nil
	}
	return buildVLESSXHTTPURI(cfg, cfg.Server, cfg.ServerPort, "reality", cfg.SNI, cfg.XHTTPPath, cfg.XHTTPHost, extra, GearXHTTPReality, cfg.Name), nil
}

func applyTLSFragment(tlsObj map[string]any, frag TLSFragmentConfig, isReality bool) {
	switch strings.ToLower(strings.TrimSpace(frag.Mode)) {
	case "stealth":
		// Record-level TLS splitting avoids TCP segmentation handshake anomalies on REALITY and eliminates 500ms stalls.
		if !isReality {
			tlsObj["record_fragment"] = true
		}
	case "disorder", "aggressive":
		tlsObj["record_fragment"] = true
		tlsObj["fragment"] = true
		tlsObj["fragment_fallback_delay"] = "250ms"
	}
}
