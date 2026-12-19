package apex

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

var _ adapter.Outbound = (*Outbound)(nil)

// Outbound implements sing-box adapter.Outbound for the VALTIS-APEX adaptive meta-controller.
type Outbound struct {
	tag      string
	cfg      Config
	logger   log.ContextLogger
	ctrl     *Controller
	mu       sync.RWMutex
	children map[string]adapter.Outbound
}

// RegisterOutbound registers "valtis-apex" in sing-box's outbound registry.
func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Config](registry, TypeName, NewOutbound)
}

// NewOutbound creates a validated VALTIS-APEX CustomOutbound.
func NewOutbound(_ context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options Config) (adapter.Outbound, error) {
	ctrl, err := NewController(options)
	if err != nil {
		return nil, err
	}
	return &Outbound{
		tag:      tag,
		cfg:      ctrl.cfg,
		logger:   logger,
		ctrl:     ctrl,
		children: make(map[string]adapter.Outbound),
	}, nil
}

func (o *Outbound) Type() string           { return TypeName }
func (o *Outbound) Tag() string            { return o.tag }
func (o *Outbound) Network() []string      { return []string{N.NetworkTCP, N.NetworkUDP} }
func (o *Outbound) Dependencies() []string { return append([]string(nil), o.cfg.Ladder...) }
func (o *Outbound) Controller() *Controller { return o.ctrl }

// AttachChild binds a concrete child outbound (GHOST, ANCHOR, VLESS, Hysteria2, cascade) to a ladder tier.
func (o *Outbound) AttachChild(tier string, child adapter.Outbound) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.children[tier] = child
}

// DialContext delegates dialing to the active ladder tier and reports telemetry back to the controller.
func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	tier := o.ctrl.CurrentTier()
	o.mu.RLock()
	child, ok := o.children[tier]
	o.mu.RUnlock()
	if !ok || child == nil {
		return nil, fmt.Errorf("apex: no child outbound attached for tier %q", tier)
	}

	conn, err := child.DialContext(ctx, network, destination)
	if err != nil {
		o.ctrl.ObserveTelemetry(DPIProfileSample{HandshakeFailed: true, TCPRstObserved: true})
		return nil, err
	}
	if o.ctrl.State() == StateIdle {
		o.ctrl.Start(true)
	} else {
		o.ctrl.ObserveTelemetry(DPIProfileSample{})
	}
	return conn, nil
}

// ListenPacket delegates packet dialing to the active ladder tier.
func (o *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	tier := o.ctrl.CurrentTier()
	o.mu.RLock()
	child, ok := o.children[tier]
	o.mu.RUnlock()
	if !ok || child == nil {
		return nil, errors.New("apex: no child outbound attached for active tier")
	}
	pc, err := child.ListenPacket(ctx, destination)
	if err != nil {
		o.ctrl.ObserveTelemetry(DPIProfileSample{UDPSilentDrop: true, HandshakeFailed: true})
		return nil, err
	}
	return pc, nil
}
