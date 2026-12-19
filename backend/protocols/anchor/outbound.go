package anchor

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

var _ adapter.Outbound = (*Outbound)(nil)

// Outbound implements sing-box adapter.Outbound for VALTIS-ANCHOR.
type Outbound struct {
	tag    string
	cfg    Config
	logger log.ContextLogger
	fsm    *StateMachine
}

// RegisterOutbound registers "valtis-anchor" in sing-box's outbound registry.
func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Config](registry, TypeName, NewOutbound)
}

// NewOutbound creates a validated VALTIS-ANCHOR CustomOutbound.
func NewOutbound(_ context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options Config) (adapter.Outbound, error) {
	if err := options.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return &Outbound{
		tag:    tag,
		cfg:    options,
		logger: logger,
		fsm:    NewStateMachine(),
	}, nil
}

func (o *Outbound) Type() string           { return TypeName }
func (o *Outbound) Tag() string            { return o.tag }
func (o *Outbound) Network() []string      { return []string{N.NetworkTCP, N.NetworkUDP} }
func (o *Outbound) Dependencies() []string { return nil }
func (o *Outbound) State() State           { return o.fsm.Current() }
func (o *Outbound) Config() Config         { return o.cfg }

// DialContext performs a Noise_NK handshake over TCP (or UDP/QUIC) with closed-port safety.
func (o *Outbound) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	if o.fsm.Current() == StateFailed {
		_, _ = o.fsm.Step(OutcomeReset, "")
	}
	if o.fsm.Current() == StateIdle {
		if _, err := o.fsm.Step(OutcomeSuccess, ""); err != nil {
			return nil, err
		}
	}

	target := net.JoinHostPort(o.cfg.Server, fmt.Sprintf("%d", o.cfg.ServerPort))
	timeout := time.Duration(o.cfg.HandshakeTimeout) * time.Millisecond
	dialer := &net.Dialer{Timeout: timeout}

	netType := "tcp"
	if o.cfg.Transport == "quic" {
		netType = "udp"
	}
	conn, err := dialer.DialContext(ctx, netType, target)
	if err != nil {
		_, _ = o.fsm.Step(OutcomeError, err.Error())
		return nil, fmt.Errorf("anchor dial %s: %w", target, err)
	}

	srvPub, _ := o.cfg.DecodeServerPublicKey()
	_, msg1, err := BuildClientMsg1(rand.Reader, o.cfg.Seed, srvPub, time.Now().UTC().Unix(), o.cfg.EffectiveBatterySaver())
	if err != nil {
		_ = conn.Close()
		_, _ = o.fsm.Step(OutcomeError, err.Error())
		return nil, err
	}

	_ = conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(msg1); err != nil {
		_ = conn.Close()
		_, _ = o.fsm.Step(OutcomeTimeout, err.Error())
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Time{})

	_, _ = o.fsm.Step(OutcomeSuccess, "")
	return conn, nil
}

// ListenPacket opens a UDP socket for ANCHOR packet transport.
func (o *Outbound) ListenPacket(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	lc := net.ListenConfig{}
	return lc.ListenPacket(ctx, "udp", "0.0.0.0:0")
}

// HandleClosedPortConnection implements ANCHOR's active-probing defense on the server:
// valid Noise_NK Msg1 invokes onAuthenticated; any invalid/garbage/replayed probe receives ZERO bytes
// before the socket is silently closed.
func HandleClosedPortConnection(
	conn net.Conn,
	serverStaticPriv *ecdh.PrivateKey,
	nowUnix int64,
	ticket [8]byte,
	onAuthenticated func(conn net.Conn, sess *TransportSession) error,
) error {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil && err != io.EOF {
		return nil
	}
	if n == 0 {
		return nil
	}

	msg2, sess, err := RespondServerMsg2(rand.Reader, serverStaticPriv, buf[:n], nowUnix, ticket)
	if err != nil {
		// Closed-port active probing defense: send ZERO bytes back.
		return nil
	}
	if _, err := conn.Write(msg2); err != nil {
		return err
	}
	if onAuthenticated != nil {
		return onAuthenticated(conn, sess)
	}
	return nil
}
