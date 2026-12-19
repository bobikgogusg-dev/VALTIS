package winplatform

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/common/trafficcontrol"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"

	"valtis-next/backend/core"
)

// TUNHost manages a privileged sing-box TUN instance inside the LocalSystem Windows Service
// so the unprivileged desktop GUI can create/destroy the valtis-tun0 Wintun adapter cleanly.
type TUNHost interface {
	StartTUN(rawJSON []byte) (string, error)
	StopTUN() error
	TUNStatus() (active bool, iface string)
	TUNMetrics() core.TrafficSnapshot
	CloseTUNConnection(id string) bool
}

// SingBoxTUNHost executes an embedded sing-box core with Wintun TUN privileges under LocalSystem.
type SingBoxTUNHost struct {
	mu         sync.Mutex
	inst       *box.Box
	cancel     context.CancelFunc
	trafficMgr *trafficcontrol.Manager
	iface      string
}

// NewSingBoxTUNHost constructs a real sing-box TUN host for the ValtisNext Windows Service.
func NewSingBoxTUNHost() *SingBoxTUNHost {
	return &SingBoxTUNHost{}
}

func detectTUNInterfaceFromJSON(rawJSON []byte) string {
	var doc struct {
		Inbounds []struct {
			Type          string `json:"type"`
			InterfaceName string `json:"interface_name"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(rawJSON, &doc); err == nil {
		for _, in := range doc.Inbounds {
			if in.Type == "tun" && in.InterfaceName != "" {
				return in.InterfaceName
			}
		}
	}
	return "valtis-tun0"
}

func checkWintunDLLPresent() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "wintun.dll"),
		filepath.Join(os.Getenv("SystemRoot"), "System32", "wintun.dll"),
	}
	for _, p := range candidates {
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() && st.Size() > 0 {
			return nil
		}
	}
	return fmt.Errorf("wintun.dll not found next to %s (reinstall VALTIS via VALTIS-Setup)", exe)
}

// StartTUN replaces any active TUN instance with a fresh sing-box TUN adapter from rawJSON.
func (h *SingBoxTUNHost) StartTUN(rawJSON []byte) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.stopLocked()

	if err := checkWintunDLLPresent(); err != nil {
		return "", err
	}

	runCtx, cancel := context.WithCancel(core.BuildCoreContext(context.Background()))
	opts, err := sjson.UnmarshalExtendedContext[option.Options](runCtx, rawJSON)
	if err != nil {
		cancel()
		return "", fmt.Errorf("tun-host parse config: %w", err)
	}
	// Run purely in-memory inside LocalSystem service (zero bbolt cache.db locks or %TEMP% AV blocks).
	opts.Experimental = nil

	inst, err := box.New(box.Options{
		Context: runCtx,
		Options: opts,
	})
	if err != nil {
		cancel()
		return "", fmt.Errorf("tun-host box.New: %w", err)
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		cancel()
		return "", fmt.Errorf("tun-host box.Start: %w", err)
	}

	tm := trafficcontrol.NewManager()
	if r := inst.Router(); r != nil {
		r.AppendTracker(tm)
	}
	h.inst = inst
	h.cancel = cancel
	h.trafficMgr = tm
	h.iface = detectTUNInterfaceFromJSON(rawJSON)
	return h.iface, nil
}

// StopTUN cleanly tears down the active Wintun TUN adapter and restores OS routing immediately.
func (h *SingBoxTUNHost) StopTUN() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopLocked()
	return nil
}

func (h *SingBoxTUNHost) stopLocked() {
	if h.trafficMgr != nil {
		h.trafficMgr.CloseAllConnections()
		h.trafficMgr = nil
	}
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	if h.inst != nil {
		inst := h.inst
		h.inst = nil
		done := make(chan struct{})
		go func() {
			_ = inst.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	h.iface = ""
}

// TUNStatus reports whether the privileged Wintun adapter is currently running.
func (h *SingBoxTUNHost) TUNStatus() (bool, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.inst == nil {
		return false, ""
	}
	return true, h.iface
}

// TUNMetrics returns live session byte totals and active connections from the privileged TUN instance.
func (h *SingBoxTUNHost) TUNMetrics() core.TrafficSnapshot {
	h.mu.Lock()
	tm := h.trafficMgr
	h.mu.Unlock()
	if tm == nil {
		return core.TrafficSnapshot{Connections: []core.ActiveConnection{}}
	}
	up, dn, conns := core.SnapshotTrafficManager(tm)
	return core.TrafficSnapshot{
		TotalUpBytes:   up,
		TotalDownBytes: dn,
		ActiveCount:    len(conns),
		Connections:    conns,
	}
}

// CloseTUNConnection terminates one connection (or "*" for all) inside the privileged TUN instance.
func (h *SingBoxTUNHost) CloseTUNConnection(id string) bool {
	h.mu.Lock()
	tm := h.trafficMgr
	h.mu.Unlock()
	if tm == nil {
		return false
	}
	if id == "*" {
		core.CloseAllTrafficConnections(tm)
		return true
	}
	return core.CloseTrafficConnection(tm, id)
}
