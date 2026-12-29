package winplatform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot != "" {
		sysPath := filepath.Join(sysRoot, "System32", "wintun.dll")
		if st, serr := os.Stat(sysPath); serr == nil && !st.IsDir() && st.Size() > 0 {
			return core.VerifyPEArchMatch(sysPath)
		}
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
	// 3. Reject any unauthenticated non-loopback listener AND any arbitrary LocalSystem file-path reads!
	opts.Experimental = nil
	opts.Log = &option.LogOptions{Disabled: true}
	var rawDoc map[string]any
	if err := json.Unmarshal(rawJSON, &rawDoc); err != nil {
		cancel()
		return "", fmt.Errorf("tun-host security: invalid json structure: %w", err)
	}
	if err := validateTUNHostSandbox(rawDoc); err != nil {
		cancel()
		return "", err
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
		closeErrCh := make(chan error, 1)
		h.closingDone = done
		go func() {
			closeErrCh <- inst.Close()
			close(done)
		}()
		select {
		case <-done:
			h.closingDone = nil
			h.inst = nil
			h.iface = ""
			if cerr := <-closeErrCh; cerr != nil {
				return fmt.Errorf("tun-host close adapter: %w", cerr)
			}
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

func validateTUNHostSandbox(doc map[string]any) error {
	// 1. Reject unauthenticated non-loopback (or unspecified empty) listeners on any non-TUN inbound.
	if inbs, ok := doc["inbounds"].([]any); ok {
		for _, item := range inbs {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := m["type"].(string)
			if strings.EqualFold(typ, "tun") {
				continue
			}
			listen := strings.TrimSpace(asMapStr(m["listen"]))
			isLoop := listen == "127.0.0.1" || listen == "::1"
			if !isLoop {
				users, _ := m["users"].([]any)
				if len(users) == 0 {
					return fmt.Errorf("tun-host security: rejected unauthenticated non-loopback inbound listen=%q", listen)
				}
			}
			if err := rejectSensitiveFileKeys(m, "inbound"); err != nil {
				return err
			}
		}
	}
	// 2. Reject arbitrary LocalSystem file path reads in outbounds/endpoints (certificate_path, key_path, ech.config_path).
	for _, section := range []string{"outbounds", "endpoints"} {
		if arr, ok := doc[section].([]any); ok {
			for _, item := range arr {
				if m, ok := item.(map[string]any); ok {
					if err := rejectSensitiveFileKeys(m, section); err != nil {
						return err
					}
				}
			}
		}
	}
	// 3. Restrict route.rule_set[].path strictly to .srs/.json files inside VALTIS_NEXT rulesets dir (or TempDir in tests).
	if rt, ok := doc["route"].(map[string]any); ok {
		if sets, ok := rt["rule_set"].([]any); ok {
			for _, item := range sets {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				p := strings.TrimSpace(asMapStr(m["path"]))
				if p == "" {
					continue
				}
				if err := validateRuleSetSandboxPath(p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func asMapStr(v any) string {
	s, _ := v.(string)
	return s
}

func rejectSensitiveFileKeys(node any, scope string) error {
	switch x := node.(type) {
	case map[string]any:
		for k, v := range x {
			kl := strings.ToLower(strings.TrimSpace(k))
			if kl == "certificate_path" || kl == "key_path" || kl == "config_path" || kl == "private_key_path" || kl == "password_path" {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return fmt.Errorf("tun-host security: forbidden file path field %q in %s", k, scope)
				}
			}
			if err := rejectSensitiveFileKeys(v, scope); err != nil {
				return err
			}
		}
	case []any:
		for _, elem := range x {
			if err := rejectSensitiveFileKeys(elem, scope); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRuleSetSandboxPath(raw string) error {
	clean := filepath.Clean(raw)
	if !filepath.IsAbs(clean) || strings.Contains(raw, "..") {
		return fmt.Errorf("tun-host security: rejected relative/traversal rule_set path %q", raw)
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if ext != ".srs" && ext != ".json" {
		return fmt.Errorf("tun-host security: rejected non-ruleset file extension %q", ext)
	}
	// Allow only VALTIS_NEXT/rulesets directories (under any user AppData/config or TempDir in tests).
	norm := strings.ToLower(filepath.ToSlash(clean))
	if strings.Contains(norm, "/valtis_next/rulesets/") || strings.Contains(norm, "/valtis_rulesets/") {
		return nil
	}
	// Also permit Go test temporary directories.
	tmpNorm := strings.ToLower(filepath.ToSlash(filepath.Clean(os.TempDir())))
	if tmpNorm != "" && strings.HasPrefix(norm, tmpNorm+"/") && strings.Contains(norm, "ruleset") {
		return nil
	}
	return fmt.Errorf("tun-host security: rule_set path %q outside trusted rulesets directory", raw)
}

var _ = net.ParseIP
