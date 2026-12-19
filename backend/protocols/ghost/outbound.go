package ghost

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

var _ adapter.Outbound = (*Outbound)(nil)

// Outbound implements sing-box adapter.Outbound for VALTIS-GHOST.
type Outbound struct {
	tag     string
	cfg     Config
	logger  log.ContextLogger
	fsm     *StateMachine
	mu      sync.Mutex
	attempt int
}

// RegisterOutbound registers "valtis-ghost" as a CustomOutbound in sing-box's outbound registry.
func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Config](registry, TypeName, NewOutbound)
}

// NewOutbound constructs a validated VALTIS-GHOST sing-box CustomOutbound.
func NewOutbound(_ context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options Config) (adapter.Outbound, error) {
	if err := options.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return &Outbound{
		tag:    tag,
		cfg:    options,
		logger: logger,
		fsm:    NewStateMachine(options.UDPFirst),
	}, nil
}

func (o *Outbound) Type() string           { return TypeName }
func (o *Outbound) Tag() string            { return o.tag }
func (o *Outbound) Network() []string      { return []string{N.NetworkTCP, N.NetworkUDP} }
func (o *Outbound) Dependencies() []string { return nil }
func (o *Outbound) State() State           { return o.fsm.Current() }
func (o *Outbound) Config() Config         { return o.cfg }

// DialContext establishes a GHOST transport connection (UDP-first when enabled, automatic TCP fallback).
func (o *Outbound) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	o.mu.Lock()
	o.attempt++
	att := o.attempt
	o.mu.Unlock()

	if o.fsm.Current() == StateClosed {
		_, _ = o.fsm.Step(OutcomeReset, "")
	}
	if o.fsm.Current() == StateInit {
		if _, err := o.fsm.Step(OutcomeSuccess, ""); err != nil {
			return nil, err
		}
	}

	target := net.JoinHostPort(o.cfg.Server, fmt.Sprintf("%d", o.cfg.ServerPort))
	if len(o.cfg.Chain) > 0 {
		target = net.JoinHostPort(o.cfg.Chain[0].Address, fmt.Sprintf("%d", o.cfg.Chain[0].Port))
	}

	dialer := &net.Dialer{Timeout: time.Duration(o.cfg.HandshakeTimout) * time.Millisecond}
	var conn net.Conn
	var err error

	if o.fsm.Current() == StateHandshakeUDP {
		conn, err = dialer.DialContext(ctx, "udp", target)
		if err != nil {
			_, _ = o.fsm.Step(OutcomeError, err.Error())
		}
	}

	if conn == nil {
		conn, err = dialer.DialContext(ctx, "tcp", target)
		if err != nil {
			_, _ = o.fsm.Step(OutcomeError, err.Error())
			return nil, fmt.Errorf("ghost dial %s: %w", target, err)
		}
	}

	psk, _ := o.cfg.DecodePSK()
	donor := SelectSNIDonor(o.cfg.SNIDonors, o.cfg.Seed, att)
	_, helloWire, err := BuildClientHello(rand.Reader, psk, donor, time.Now().UTC().Unix())
	if err != nil {
		_ = conn.Close()
		_, _ = o.fsm.Step(OutcomeError, err.Error())
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(time.Duration(o.cfg.HandshakeTimout) * time.Millisecond))
	if _, err := conn.Write(helloWire); err != nil {
		_ = conn.Close()
		_, _ = o.fsm.Step(OutcomeTimeout, err.Error())
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Time{})

	_, _ = o.fsm.Step(OutcomeSuccess, "")
	return conn, nil
}

// ListenPacket opens a UDP packet carrier toward the GHOST endpoint or first cascade hop.
func (o *Outbound) ListenPacket(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	lc := net.ListenConfig{}
	pc, err := lc.ListenPacket(ctx, "udp", "0.0.0.0:0")
	if err != nil {
		return nil, fmt.Errorf("ghost listen packet: %w", err)
	}
	return pc, nil
}

// HandleCamouflageConnection inspects the first 48 bytes of an inbound TCP connection on a GHOST server.
// If the short-lived HMAC auth token is valid, onAuthenticated is invoked.
// Otherwise, the raw stream (including the initial bytes) is transparently spliced to donorAddr (SNI donor).
func HandleCamouflageConnection(
	clientConn net.Conn,
	psk []byte,
	sniDonor string,
	donorAddr string,
	nowUnix int64,
	onAuthenticated func(conn net.Conn, clientEphemeralPub []byte) error,
) error {
	defer clientConn.Close()
	_ = clientConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 48)
	n, err := io.ReadAtLeast(clientConn, buf, 1)
	_ = clientConn.SetReadDeadline(time.Time{})
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	peek := buf[:n]

	if len(peek) == 48 {
		if pub, ok := ParseClientHello(peek, psk, sniDonor, nowUnix); ok {
			if onAuthenticated != nil {
				return onAuthenticated(clientConn, pub)
			}
			return nil
		}
	}

	// Unauthenticated probe: transparently proxy raw bytes to the live SNI donor.
	upstream, err := net.DialTimeout("tcp", donorAddr, 3*time.Second)
	if err != nil {
		return err
	}
	defer upstream.Close()
	if len(peek) > 0 {
		if _, err := upstream.Write(peek); err != nil {
			return err
		}
	}

	errCh := make(chan error, 2)
	go func() {
		_, e := io.Copy(upstream, clientConn)
		errCh <- e
	}()
	go func() {
		_, e := io.Copy(clientConn, upstream)
		errCh <- e
	}()
	<-errCh
	return nil
}
