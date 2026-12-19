package genup

import (
	"context"
	"crypto/rand"
	"crypto/tls"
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

// Outbound implements sing-box adapter.Outbound for VALTIS GenUp.
type Outbound struct {
	tag      string
	cfg      Config
	logger   log.ContextLogger
	fsm      *StateMachine
	adaptive *AdaptiveController
	mu       sync.Mutex
	attempt  int
}

// RegisterOutbound registers both "valtis-genup" and "genup" as sing-box CustomOutbounds.
func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Config](registry, TypeName, NewOutbound)
	outbound.Register[Config](registry, TypeAlias, NewOutbound)
}

// NewOutbound constructs a validated VALTIS GenUp sing-box CustomOutbound.
func NewOutbound(_ context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options Config) (adapter.Outbound, error) {
	if err := options.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return &Outbound{
		tag:      tag,
		cfg:      options,
		logger:   logger,
		fsm:      NewStateMachine(),
		adaptive: NewAdaptiveController(options.Transport, options.AdaptiveTriggerDrops, options.FallbackChain),
	}, nil
}

func (o *Outbound) Type() string                  { return TypeName }
func (o *Outbound) Tag() string                   { return o.tag }
func (o *Outbound) Network() []string             { return []string{N.NetworkTCP, N.NetworkUDP} }
func (o *Outbound) Dependencies() []string        { return nil }
func (o *Outbound) State() State                  { return o.fsm.Current() }
func (o *Outbound) Config() Config                { return o.cfg }
func (o *Outbound) Adaptive() *AdaptiveController { return o.adaptive }

// DialContext opens a GenUp link with adaptive carrier selection (UDP -> TCP -> TLS)
// and zero-magic ClientHello authentication.
func (o *Outbound) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	o.mu.Lock()
	o.attempt++
	att := o.attempt
	o.mu.Unlock()

	if o.fsm.Current() == StateClosed {
		_, _ = o.fsm.Step(OutcomeReset, "redial")
	}
	if o.fsm.Current() == StateIdle {
		_, _ = o.fsm.Step(OutcomeStart, "dial")
	}

	target := net.JoinHostPort(o.cfg.Server, fmt.Sprintf("%d", o.cfg.ServerPort))
	timeout := time.Duration(o.cfg.HandshakeTimeoutMs) * time.Millisecond
	dialer := &net.Dialer{Timeout: timeout}
	donor := SelectSNIDonor(o.cfg.SNIDonors, o.cfg.Seed, o.adaptive.MutationGen(), att)

	var conn net.Conn
	var err error

	// Try transports according to adaptive policy: UDP -> TCP -> TLS (or pinned transport).
	order := o.transportOrder()
	for _, tr := range order {
		switch tr {
		case TransportUDP:
			conn, err = dialer.DialContext(ctx, "udp", target)
		case TransportTCP:
			conn, err = dialer.DialContext(ctx, "tcp", target)
		case TransportTLS:
			rawConn, derr := dialer.DialContext(ctx, "tcp", target)
			if derr != nil {
				err = derr
				continue
			}
			tlsConn := tls.Client(rawConn, &tls.Config{
				ServerName:         donor,
				InsecureSkipVerify: true, // Outer camouflage carrier; inner X25519+PSK authenticates peer.
				MinVersion:         tls.VersionTLS13,
			})
			_ = tlsConn.SetDeadline(time.Now().Add(timeout))
			if herr := tlsConn.HandshakeContext(ctx); herr != nil {
				_ = rawConn.Close()
				err = herr
				continue
			}
			_ = tlsConn.SetDeadline(time.Time{})
			conn = tlsConn
			err = nil
		}
		if err == nil && conn != nil {
			break
		}
		o.adaptive.RecordDrop()
	}

	if conn == nil {
		_, _ = o.fsm.Step(OutcomeError, fmt.Sprintf("dial failed: %v", err))
		return nil, fmt.Errorf("genup dial %s: %w", target, err)
	}

	psk, _ := o.cfg.DecodePSK()
	_, helloWire, err := BuildClientHello(rand.Reader, psk, donor, time.Now().UTC().Unix())
	if err != nil {
		_ = conn.Close()
		_, _ = o.fsm.Step(OutcomeError, err.Error())
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(helloWire); err != nil {
		_ = conn.Close()
		o.adaptive.RecordDrop()
		_, _ = o.fsm.Step(OutcomeTimeout, err.Error())
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Time{})

	o.adaptive.RecordSuccess()
	_, _ = o.fsm.Step(OutcomeSuccess, "connected")
	return conn, nil
}

func (o *Outbound) transportOrder() []TransportMode {
	if o.cfg.Transport != TransportAuto {
		return []TransportMode{o.cfg.Transport}
	}
	switch o.adaptive.ActiveTransport() {
	case TransportTCP:
		return []TransportMode{TransportTCP, TransportTLS}
	case TransportTLS:
		return []TransportMode{TransportTLS}
	default:
		return []TransportMode{TransportUDP, TransportTCP, TransportTLS}
	}
}

// ListenPacket opens a UDP datagram carrier for UDPN / QUIC-like traffic.
func (o *Outbound) ListenPacket(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	lc := net.ListenConfig{}
	pc, err := lc.ListenPacket(ctx, "udp", "0.0.0.0:0")
	if err != nil {
		return nil, fmt.Errorf("genup listen packet: %w", err)
	}
	return pc, nil
}

// HandleProbingConnection authenticates incoming TCP streams on a GenUp node.
// Unauthenticated active probes are transparently spliced to donorAddr so the node
// behaves identically to the legitimate SNI donor.
func HandleProbingConnection(
	clientConn net.Conn,
	psk []byte,
	sniDonor string,
	donorAddr string,
	nowUnix int64,
	onAuthenticated func(conn net.Conn, clientEphPub []byte) error,
) error {
	defer clientConn.Close()
	_ = clientConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, helloWireLen)
	n, err := io.ReadAtLeast(clientConn, buf, 1)
	_ = clientConn.SetReadDeadline(time.Time{})
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	peek := buf[:n]

	if len(peek) == helloWireLen {
		if pub, ok := ParseClientHello(peek, psk, sniDonor, nowUnix); ok {
			if onAuthenticated != nil {
				return onAuthenticated(clientConn, pub)
			}
			return nil
		}
	}

	upstream, err := net.DialTimeout("tcp", donorAddr, 3*time.Second)
	if err != nil {
		return err
	}
	defer upstream.Close()
	if _, err := upstream.Write(peek); err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, clientConn)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(clientConn, upstream)
		done <- struct{}{}
	}()
	<-done
	return nil
}
