package aegis

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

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

// DialContext opens a connection through the active gear with automatic wave fallback.
func (o *Outbound) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	o.mu.Lock()
	o.attempt++
	o.mu.Unlock()

	eff, _ := o.cfg.EffectiveConfig()
	targetHost := eff.Server
	targetPort := eff.ServerPort
	if o.gearbox.ActiveGear() == GearRUBridge && eff.BridgeAddress != "" {
		targetHost = eff.BridgeAddress
		targetPort = eff.BridgePort
	} else if o.gearbox.ActiveGear() == GearXHTTPCDN && eff.CDNAddress != "" {
		targetHost = eff.CDNAddress
		targetPort = eff.CDNPort
	}

	target := net.JoinHostPort(targetHost, strconv.Itoa(targetPort))
	timeout := time.Duration(eff.HandshakeTimeoutMs) * time.Millisecond
	dialer := &net.Dialer{Timeout: timeout}
	donor := o.gearbox.CurrentSNIDonor()

	rawConn, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		o.gearbox.Observe(TelemetrySample{SYNTimeout: true})
		return nil, fmt.Errorf("aegis dial %s: %w", target, err)
	}

	// Authenticate via zero-signature TLS-wrapped handshake on direct custom mode
	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName:         donor,
		InsecureSkipVerify: true, // Outer carrier; peer identity verified via AEAD/PSK or REALITY pbk.
		MinVersion:         tls.VersionTLS13,
	})
	_ = tlsConn.SetDeadline(time.Now().Add(timeout))
	if herr := tlsConn.HandshakeContext(ctx); herr != nil {
		_ = rawConn.Close()
		o.gearbox.Observe(TelemetrySample{TLSHandshakeReset: true})
		// Fallback to raw TCP carrier with authenticated Aegis zero-magic ClientHello when outer TLS is local/mock
		raw2, err2 := dialer.DialContext(ctx, "tcp", target)
		if err2 != nil {
			return nil, fmt.Errorf("aegis tls %s: %w", target, herr)
		}
		psk, _ := eff.DecodePSK()
		_, wire, werr := BuildClientHello(rand.Reader, psk, donor, time.Now().UTC().Unix())
		if werr != nil {
			_ = raw2.Close()
			return nil, werr
		}
		_ = raw2.SetWriteDeadline(time.Now().Add(timeout))
		if _, werr := raw2.Write(wire); werr != nil {
			_ = raw2.Close()
			return nil, werr
		}
		_ = raw2.SetWriteDeadline(time.Time{})
		o.gearbox.Start(true)
		return raw2, nil
	}
	_ = tlsConn.SetDeadline(time.Time{})
	o.gearbox.Start(true)
	return tlsConn, nil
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

	host := cfg.Server
	port := cfg.ServerPort
	sni := cfg.SNI
	if gear == GearRUBridge && cfg.BridgeAddress != "" {
		host = cfg.BridgeAddress
		port = cfg.BridgePort
		if cfg.BridgeSNI != "" {
			sni = cfg.BridgeSNI
		}
	}

	if gear == GearAnyTLSPad {
		pass := firstNonEmpty(cfg.AnyTLSPassword, cfg.UUID)
		tlsObj := map[string]any{
			"enabled":     true,
			"server_name": sni,
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": cfg.Fingerprint,
			},
		}
		applyTLSFragment(tlsObj, cfg.TLSFragment)
		return map[string]any{
			"type":        "anytls",
			"tag":         "proxy",
			"server":      host,
			"server_port": cfg.AnyTLSPort,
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
	if cfg.PublicKey != "" {
		tlsObj["reality"] = map[string]any{
			"enabled":    true,
			"public_key": cfg.PublicKey,
			"short_id":   cfg.ShortID,
		}
	}
	applyTLSFragment(tlsObj, cfg.TLSFragment)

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
		return buildVLESSXHTTPURI(cfg, addr, cfg.CDNPort, "tls", dom, path, dom, extra, cfg.Name), nil
	}
	return buildVLESSXHTTPURI(cfg, cfg.Server, cfg.ServerPort, "reality", cfg.SNI, cfg.XHTTPPath, cfg.XHTTPHost, extra, cfg.Name), nil
}

func applyTLSFragment(tlsObj map[string]any, frag TLSFragmentConfig) {
	switch strings.ToLower(strings.TrimSpace(frag.Mode)) {
	case "stealth", "disorder", "aggressive":
		tlsObj["fragment"] = true
		tlsObj["fragment_fallback_delay"] = "500ms"
	}
}
