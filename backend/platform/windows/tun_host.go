package winplatform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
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
	mu          sync.Mutex
	inst        *box.Box
	cancel      context.CancelFunc
	trafficMgr  *core.ProxyTrafficBundle
	iface       string
	closingDone chan struct{}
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
	// Strictly prefer bundled wintun.dll next to ValtisNext.exe and verify PE machine architecture matches GOARCH.
	bundled := filepath.Join(dir, "wintun.dll")
	if st, serr := os.Stat(bundled); serr == nil && !st.IsDir() && st.Size() > 0 {
		return core.VerifyPEArchMatch(bundled)
	}
	sysPath := filepath.Join(os.Getenv("SystemRoot"), "System32", "wintun.dll")
	if st, serr := os.Stat(sysPath); serr == nil && !st.IsDir() && st.Size() > 0 {
		return core.VerifyPEArchMatch(sysPath)
	}
	return fmt.Errorf("wintun.dll не найден рядом с %s (переустановите VALTIS через MSI-установщик)", exe)
}

// StartTUN replaces any active TUN instance with a fresh sing-box TUN adapter from rawJSON.
func (h *SingBoxTUNHost) StartTUN(rawJSON []byte) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if err := h.stopLocked(); err != nil {
		return "", err
	}

	if err := checkWintunDLLPresent(); err != nil {
		return "", err
	}

	runCtx, cancel := context.WithCancel(core.BuildCoreContext(context.Background()))
	opts, err := sjson.UnmarshalExtendedContext[option.Options](runCtx, rawJSON)
	if err != nil {
		cancel()
		return "", fmt.Errorf("tun-host parse config: %w", err)
	}
	// Hardened LocalSystem sandbox:
	// 1. Disable Experimental (no bbolt cache.db or Clash API)
	// 2. Disable file logging (prevents arbitrary file write as NT AUTHORITY\SYSTEM via log.output!)
	// 3. Reject unauthenticated 0.0.0.0 listeners injected over IPC
	opts.Experimental = nil
	opts.Log = &option.LogOptions{Disabled: true}
	var rawDoc map[string]any
	if json.Unmarshal(rawJSON, &rawDoc) == nil {
		if inbs, ok := rawDoc["inbounds"].([]any); ok {
			for _, item := range inbs {
				m, _ := item.(map[string]any)
				listen, _ := m["listen"].(string)
				if listen == "0.0.0.0" || listen == "::" {
					users, _ := m["users"].([]any)
					if len(users) == 0 {
						cancel()
						return "", errors.New("tun-host security: rejected unauthenticated 0.0.0.0 inbound")
					}
				}
			}
		}
	}

	inst, err := box.New(box.Options{
		Context: runCtx,
		Options: opts,
	})
	if err != nil {
		cancel()
		return "", fmt.Errorf("tun-host box.New: %w", err)
	}
	tm := core.NewProxyTrafficBundle()
	if r := inst.Router(); r != nil {
		tm.AttachToRouter(r)
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		cancel()
		return "", fmt.Errorf("tun-host box.Start: %w", err)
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
	return h.stopLocked()
}

func (h *SingBoxTUNHost) stopLocked() error {
	// If a previous close is still winding down Wintun, wait for it and clear completed ownership before proceeding.
	if prev := h.closingDone; prev != nil {
		select {
		case <-prev:
			h.closingDone = nil
			h.inst = nil
			h.iface = ""
		case <-time.After(8 * time.Second):
			return errors.New("tun-host busy: previous valtis-tun0 adapter is still shutting down")
		}
	}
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
		done := make(chan struct{})
		h.closingDone = done
		go func() {
			_ = inst.Close()
			close(done)
		}()
		select {
		case <-done:
			h.closingDone = nil
			h.inst = nil
			h.iface = ""
		case <-time.After(8 * time.Second):
			// Keep ownership marked busy until inst.Close() finishes so StartTUN cannot create a duplicate valtis-tun0!
			return errors.New("tun-host stop timed out waiting for Wintun adapter release")
		}
	} else {
		h.iface = ""
	}
	return nil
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

// TUNMetrics returns live VPN-only session byte totals, direct bypass totals, and active connections from the privileged TUN instance.
func (h *SingBoxTUNHost) TUNMetrics() core.TrafficSnapshot {
	h.mu.Lock()
	tm := h.trafficMgr
	h.mu.Unlock()
	if tm == nil {
		return core.TrafficSnapshot{Connections: []core.ActiveConnection{}}
	}
	up, dn, directUp, directDn, conns := tm.Snapshot()
	return core.TrafficSnapshot{
		TotalUpBytes:    up,
		TotalDownBytes:  dn,
		DirectUpBytes:   directUp,
		DirectDownBytes: directDn,
		ActiveCount:     len(conns),
		Connections:     conns,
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
		tm.CloseAllConnections()
		return true
	}
	return tm.CloseConnection(id)
}
