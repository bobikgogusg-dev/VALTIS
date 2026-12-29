package winplatform

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/core"
)

const (
	// DefaultPipePath is the Windows Named Pipe exposed by the LocalSystem ValtisNext SCM service.
	DefaultPipePath = `\\.\pipe\valtis-next-wfp`
	// DefaultPipeSDDL grants Full Access to LocalSystem (SY) and Built-in Administrators (BA),
	// and Read/Write strictly to Interactive Users (IU) with Medium+ Mandatory Integrity (blocks Low-IL/AppContainer spyware).
	DefaultPipeSDDL = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;IU)S:(ML;;NW;;;ME)"
)

// ErrServiceUnavailable is returned by the unprivileged GUI when the ValtisNext SCM service is not running.
var ErrServiceUnavailable = errors.New("служба ValtisNext не запущена: установите её один раз от имени администратора (scripts\\install_service.ps1)")

// IPCRequest is a JSON command sent from the unprivileged GUI to the LocalSystem ValtisNext service.
type IPCRequest struct {
	Cmd          string `json:"cmd"`
	ServerIP     string `json:"server_ip,omitempty"`
	TunInterface string `json:"tun_interface,omitempty"`
	ConfigJSON   string `json:"config_json,omitempty"`
	ConnectionID string `json:"connection_id,omitempty"`
}

// IPCResponse is the JSON reply returned by the LocalSystem ValtisNext service.
type IPCResponse struct {
	OK           bool                  `json:"ok"`
	Active       bool                  `json:"active"`
	TUNActive    bool                  `json:"tun_active,omitempty"`
	TUNInterface string                `json:"tun_interface,omitempty"`
	Traffic      *core.TrafficSnapshot `json:"traffic,omitempty"`
	FilterCount  int                   `json:"filter_count,omitempty"`
	ServiceName  string                `json:"service_name,omitempty"`
	Error        string                `json:"error,omitempty"`
}

// ServiceStatus describes live reachability and kill-switch state of the ValtisNext Windows Service.
type ServiceStatus struct {
	Running     bool   `json:"running"`
	Active      bool   `json:"active"`
	FilterCount int    `json:"filterCount"`
	ServiceName string `json:"serviceName"`
	Message     string `json:"message"`
}

// WFPServiceServer listens on a Windows Named Pipe under LocalSystem and executes real WFP
// filter install/remove commands on behalf of the unprivileged desktop GUI.
type WFPServiceServer struct {
	pipePath string
	sddl     string
	backend  FirewallBackend
	tunHost  TUNHost

	mu       sync.Mutex
	listener net.Listener
	active   bool
	closed   bool
	wg       sync.WaitGroup
}

// SetTUNHost attaches the LocalSystem sing-box TUN engine host so the service can create/destroy valtis-tun0.
func (s *WFPServiceServer) SetTUNHost(h TUNHost) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tunHost = h
}

// NewWFPServiceServer creates a Named Pipe server backed by the given FirewallBackend.
// If backend is nil, uses the real OS WFPFirewallBackend.
func NewWFPServiceServer(pipePath, sddl string, backend FirewallBackend) *WFPServiceServer {
	if pipePath == "" {
		pipePath = DefaultPipePath
	}
	if backend == nil {
		backend = NewWFPFirewallBackend()
	}
	return &WFPServiceServer{
		pipePath: pipePath,
		sddl:     sddl,
		backend:  backend,
	}
}

// Start opens the Named Pipe listener and serves IPC requests until Close is called.
func (s *WFPServiceServer) Start() error {
	ln, err := listenPipe(s.pipePath, s.sddl)
	if err != nil {
		return fmt.Errorf("wfp-ipc listen %s: %w", s.pipePath, err)
	}
	s.mu.Lock()
	s.listener = ln
	s.closed = false
	s.mu.Unlock()

	s.wg.Add(1)
	go s.acceptLoop(ln)
	return nil
}

func (s *WFPServiceServer) acceptLoop(ln net.Listener) {
	defer s.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			continue
		}
		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			s.handleConn(c)
		}(conn)
	}
}

func (s *WFPServiceServer) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))

	// Verify caller executable path/PID via GetNamedPipeClientProcessId (blocks arbitrary local spyware!)
	if err := verifyPipeClient(conn); err != nil {
		writeIPCResponse(conn, IPCResponse{OK: false, Error: "unauthorized ipc peer: " + err.Error()})
		return
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 16384), 2*1024*1024)
	if !scanner.Scan() {
		return
	}
	var req IPCRequest
	if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
		writeIPCResponse(conn, IPCResponse{OK: false, Error: "invalid ipc json: " + err.Error()})
		return
	}
	resp := s.dispatch(req)
	writeIPCResponse(conn, resp)
}

func isPipeNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "file not found") ||
		strings.Contains(low, "cannot find the file") ||
		strings.Contains(low, "the system cannot find the file") ||
		strings.Contains(low, "не удается найти указанный файл") ||
		strings.Contains(low, "no such file")
}

func (s *WFPServiceServer) dispatch(req IPCRequest) IPCResponse {
	// Fast read-only telemetry/status commands read TUNHost (which has its own lock) without blocking behind slow WFP/TUN mutations.
	if req.Cmd == "tun_metrics" {
		s.mu.Lock()
		th := s.tunHost
		act := s.active
		s.mu.Unlock()
		tunAct, tunIface := false, ""
		if th != nil {
			tunAct, tunIface = th.TUNStatus()
		}
		if !tunAct {
			return IPCResponse{OK: false, Active: act, TUNActive: false, Error: "tun session inactive", ServiceName: WindowsServiceName}
		}
		snap := th.TUNMetrics()
		return IPCResponse{OK: true, Active: act, TUNActive: true, TUNInterface: tunIface, Traffic: &snap, ServiceName: WindowsServiceName}
	}
	if req.Cmd == "tun_status" {
		s.mu.Lock()
		th := s.tunHost
		act := s.active
		fc := s.filterCountLocked()
		s.mu.Unlock()
		tunAct, tunIface := false, ""
		if th != nil {
			tunAct, tunIface = th.TUNStatus()
		}
		return IPCResponse{OK: true, Active: act, TUNActive: tunAct, TUNInterface: tunIface, FilterCount: fc, ServiceName: WindowsServiceName}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	switch req.Cmd {
	case "enable":
		if req.ServerIP == "" {
			return IPCResponse{OK: false, Active: s.active, FilterCount: s.filterCountLocked(), ServiceName: WindowsServiceName, Error: "server_ip required"}
		}
		if err := s.backend.InstallKillSwitch(req.ServerIP, req.TunInterface); err != nil {
			fc := s.filterCountLocked()
			s.active = fc > 0
			return IPCResponse{OK: false, Active: s.active, FilterCount: fc, ServiceName: WindowsServiceName, Error: err.Error()}
		}
		s.active = true
		return IPCResponse{OK: true, Active: true, FilterCount: s.filterCountLocked(), ServiceName: WindowsServiceName}
	case "disable":
		if err := s.backend.RemoveKillSwitch(); err != nil {
			fc := s.filterCountLocked()
			s.active = fc > 0
			return IPCResponse{OK: false, Active: s.active, FilterCount: fc, ServiceName: WindowsServiceName, Error: err.Error()}
		}
		s.active = false
		return IPCResponse{OK: true, Active: false, FilterCount: 0, ServiceName: WindowsServiceName}
	case "tun_start":
		if s.tunHost == nil {
			return IPCResponse{OK: false, ServiceName: WindowsServiceName, Error: "tun host not initialized in service"}
		}
		if req.ConfigJSON == "" {
			return IPCResponse{OK: false, ServiceName: WindowsServiceName, Error: "config_json required"}
		}
		iface, err := s.tunHost.StartTUN([]byte(req.ConfigJSON))
		if err != nil {
			return IPCResponse{OK: false, Active: s.active, ServiceName: WindowsServiceName, Error: err.Error()}
		}
		return IPCResponse{OK: true, Active: s.active, TUNActive: true, TUNInterface: iface, FilterCount: s.filterCountLocked(), ServiceName: WindowsServiceName}
	case "tun_stop":
		if s.tunHost != nil {
			if err := s.tunHost.StopTUN(); err != nil {
				return IPCResponse{OK: false, Active: s.active, ServiceName: WindowsServiceName, Error: err.Error()}
			}
		}
		return IPCResponse{OK: true, Active: s.active, TUNActive: false, FilterCount: s.filterCountLocked(), ServiceName: WindowsServiceName}
	case "tun_status":
		tunAct, tunIface := false, ""
		if s.tunHost != nil {
			tunAct, tunIface = s.tunHost.TUNStatus()
		}
		return IPCResponse{OK: true, Active: s.active, TUNActive: tunAct, TUNInterface: tunIface, FilterCount: s.filterCountLocked(), ServiceName: WindowsServiceName}
	case "tun_metrics":
		tunAct, tunIface := false, ""
		if s.tunHost != nil {
			tunAct, tunIface = s.tunHost.TUNStatus()
		}
		if !tunAct {
			return IPCResponse{OK: false, Active: s.active, TUNActive: false, Error: "tun session inactive", ServiceName: WindowsServiceName}
		}
		snap := s.tunHost.TUNMetrics()
		return IPCResponse{OK: true, Active: s.active, TUNActive: true, TUNInterface: tunIface, Traffic: &snap, ServiceName: WindowsServiceName}
	case "tun_close_conn":
		closed := false
		if s.tunHost != nil && req.ConnectionID != "" {
			closed = s.tunHost.CloseTUNConnection(req.ConnectionID)
		}
		if !closed {
			return IPCResponse{OK: false, Active: s.active, Error: "connection not found", ServiceName: WindowsServiceName}
		}
		return IPCResponse{OK: true, Active: s.active, ServiceName: WindowsServiceName}
	case "status", "ping":
		tunAct, tunIface := false, ""
		if s.tunHost != nil {
			tunAct, tunIface = s.tunHost.TUNStatus()
		}
		return IPCResponse{OK: true, Active: s.active, TUNActive: tunAct, TUNInterface: tunIface, FilterCount: s.filterCountLocked(), ServiceName: WindowsServiceName}
	default:
		return IPCResponse{OK: false, Error: "unknown ipc command: " + req.Cmd}
	}
}

func (s *WFPServiceServer) filterCountLocked() int {
	type counter interface {
		ActiveFilterCount() int
	}
	if c, ok := s.backend.(counter); ok {
		return c.ActiveFilterCount()
	}
	if s.active {
		return 1
	}
	return 0
}

// Close shuts down the Named Pipe server and ALWAYS removes any active WFP kill-switch filters
// so stopping the Windows Service (sc stop ValtisNext) immediately restores host traffic.
func (s *WFPServiceServer) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ln := s.listener
	s.listener = nil
	s.mu.Unlock()

	var closeErr error
	if ln != nil {
		closeErr = ln.Close()
	}
	s.wg.Wait()

	s.mu.Lock()
	if s.tunHost != nil {
		_ = s.tunHost.StopTUN()
	}
	rmErr := s.backend.RemoveKillSwitch()
	s.active = false
	s.mu.Unlock()
	if rmErr != nil {
		return rmErr
	}
	return closeErr
}

func writeIPCResponse(conn net.Conn, resp IPCResponse) {
	raw, err := json.Marshal(resp)
	if err != nil {
		return
	}
	raw = append(raw, '\n')
	_, _ = conn.Write(raw)
}

// ServiceFirewallBackend is the elevation-free GUI client that delegates WFP kill-switch operations
// to the LocalSystem ValtisNext SCM service over a Windows Named Pipe.
// The GUI never invokes FwpmEngineOpen0 or requires Administrator privileges.
type ServiceFirewallBackend struct {
	pipePath string
	timeout  time.Duration
}

// NewServiceFirewallBackend creates a Named Pipe FirewallBackend client targeting the ValtisNext SCM service.
func NewServiceFirewallBackend(pipePath string) *ServiceFirewallBackend {
	if pipePath == "" {
		pipePath = DefaultPipePath
	}
	return &ServiceFirewallBackend{
		pipePath: pipePath,
		timeout:  8 * time.Second,
	}
}

// ErrServiceBusyTimeout indicates the service pipe accepted the connection (service IS running)
// but did not reply within timeout; callers MUST NOT treat this as "service stopped / filters cleared".
var ErrServiceBusyTimeout = errors.New("wfp-ipc service busy/timeout")

func (c *ServiceFirewallBackend) roundTrip(req IPCRequest) (IPCResponse, error) {
	conn, err := dialPipe(c.pipePath, c.timeout)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceBusyTimeout, err)
		}
		return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceUnavailable, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(c.timeout))

	raw, err := json.Marshal(req)
	if err != nil {
		return IPCResponse{}, err
	}
	raw = append(raw, '\n')
	if _, err := conn.Write(raw); err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceBusyTimeout, err)
		}
		return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceUnavailable, err)
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 4096), 65536)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceBusyTimeout, err)
			}
			return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceUnavailable, err)
		}
		return IPCResponse{}, fmt.Errorf("%w (empty response)", ErrServiceUnavailable)
	}
	var resp IPCResponse
	if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
		return IPCResponse{}, fmt.Errorf("wfp-ipc invalid response: %w", err)
	}
	return resp, nil
}

// InstallKillSwitch asks the LocalSystem ValtisNext service to install WFP kill-switch filters.
func (c *ServiceFirewallBackend) InstallKillSwitch(allowedServerIP string, tunInterface string) error {
	resp, err := c.roundTrip(IPCRequest{
		Cmd:          "enable",
		ServerIP:     allowedServerIP,
		TunInterface: tunInterface,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("wfp service refused enable: %s", resp.Error)
	}
	return nil
}

// RemoveKillSwitch asks the LocalSystem ValtisNext service to delete active WFP filters.
// Only treats genuine pipe-not-found (service stopped -> dynamic WFP session already gone) as success;
// propagates timeouts, EOF, broken pipe, and access-denied errors truthfully!
func (c *ServiceFirewallBackend) RemoveKillSwitch() error {
	resp, err := c.roundTrip(IPCRequest{Cmd: "disable"})
	if err != nil {
		if errors.Is(err, ErrServiceUnavailable) && isPipeNotFoundError(err) {
			return nil
		}
		return err
	}
	if !resp.OK {
		return fmt.Errorf("wfp service refused disable: %s", resp.Error)
	}
	return nil
}

// QueryStatus checks whether the ValtisNext SCM service is running and whether WFP filters are active.
func (c *ServiceFirewallBackend) QueryStatus() ServiceStatus {
	resp, err := c.roundTrip(IPCRequest{Cmd: "status"})
	if err != nil {
		return ServiceStatus{
			Running:     false,
			Active:      false,
			ServiceName: WindowsServiceName,
			Message:     ErrServiceUnavailable.Error(),
		}
	}
	msg := "Служба ValtisNext активна (LocalSystem): Kill Switch работает без прав администратора"
	if resp.Active {
		msg = fmt.Sprintf("Служба ValtisNext активна: WFP Kill Switch включён (%d фильтров)", resp.FilterCount)
	}
	return ServiceStatus{
		Running:     resp.OK,
		Active:      resp.Active,
		FilterCount: resp.FilterCount,
		ServiceName: WindowsServiceName,
		Message:     msg,
	}
}

// ServiceTUNRunner implements core.RemoteTUNRunner over the ValtisNext LocalSystem Named Pipe
// so the unprivileged desktop GUI creates/removes the real valtis-tun0 Wintun adapter without UAC.
type ServiceTUNRunner struct {
	pipePath string
	timeout  time.Duration
}

// NewServiceTUNRunner creates a Named Pipe TUN client targeting the ValtisNext Windows Service.
func NewServiceTUNRunner(pipePath string) *ServiceTUNRunner {
	if pipePath == "" {
		pipePath = DefaultPipePath
	}
	return &ServiceTUNRunner{
		pipePath: pipePath,
		timeout:  15 * time.Second,
	}
}

func (r *ServiceTUNRunner) roundTrip(req IPCRequest, timeout time.Duration) (IPCResponse, error) {
	conn, err := dialPipe(r.pipePath, timeout)
	if err != nil {
		return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceUnavailable, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	raw, err := json.Marshal(req)
	if err != nil {
		return IPCResponse{}, err
	}
	raw = append(raw, '\n')
	if _, err := conn.Write(raw); err != nil {
		return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceUnavailable, err)
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 16384), 2*1024*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return IPCResponse{}, fmt.Errorf("%w (%v)", ErrServiceUnavailable, err)
		}
		return IPCResponse{}, fmt.Errorf("%w (empty response)", ErrServiceUnavailable)
	}
	var resp IPCResponse
	if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
		return IPCResponse{}, fmt.Errorf("tun-ipc invalid response: %w", err)
	}
	return resp, nil
}

// IsAvailable reports whether the ValtisNext LocalSystem service is currently running and responsive.
func (r *ServiceTUNRunner) IsAvailable() bool {
	resp, err := r.roundTrip(IPCRequest{Cmd: "ping"}, 800*time.Millisecond)
	return err == nil && resp.OK
}

// StartTUN instructs the LocalSystem service to create valtis-tun0 and start sing-box with rawJSON.
func (r *ServiceTUNRunner) StartTUN(rawJSON []byte) (string, error) {
	resp, err := r.roundTrip(IPCRequest{
		Cmd:        "tun_start",
		ConfigJSON: string(rawJSON),
	}, r.timeout)
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", fmt.Errorf("служба ValtisNext не смогла поднять TUN: %s", resp.Error)
	}
	if resp.TUNInterface == "" {
		return "valtis-tun0", nil
	}
	return resp.TUNInterface, nil
}

// StopTUN instructs the LocalSystem service to stop sing-box and destroy the valtis-tun0 adapter.
func (r *ServiceTUNRunner) StopTUN() error {
	// Timeout (12s) exceeds the service's 8s adapter teardown wait so normal teardown never falsely times out.
	resp, err := r.roundTrip(IPCRequest{Cmd: "tun_stop"}, 12*time.Second)
	if err != nil {
		// Only treat a genuinely absent/stopped pipe (ERROR_FILE_NOT_FOUND) as already-stopped;
		// propagate timeouts, EOF, broken pipe, and access-denied errors!
		if errors.Is(err, ErrServiceUnavailable) && isPipeNotFoundError(err) {
			return nil
		}
		return err
	}
	if !resp.OK {
		return fmt.Errorf("tun_stop failed: %s", resp.Error)
	}
	return nil
}

// TUNStatus returns live TUN adapter status from the LocalSystem service.
func (r *ServiceTUNRunner) TUNStatus() (bool, string, error) {
	resp, err := r.roundTrip(IPCRequest{Cmd: "tun_status"}, 1200*time.Millisecond)
	if err != nil {
		return false, "", err
	}
	return resp.TUNActive, resp.TUNInterface, nil
}

// TUNMetrics fetches live session byte totals and active connections from the LocalSystem TUN instance.
func (r *ServiceTUNRunner) TUNMetrics() (core.TrafficSnapshot, error) {
	resp, err := r.roundTrip(IPCRequest{Cmd: "tun_metrics"}, 2*time.Second)
	if err != nil {
		return core.TrafficSnapshot{Connections: []core.ActiveConnection{}}, err
	}
	if !resp.OK || !resp.TUNActive {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = "tun session inactive"
		}
		return core.TrafficSnapshot{Connections: []core.ActiveConnection{}}, errors.New(msg)
	}
	if resp.Traffic == nil {
		return core.TrafficSnapshot{Connections: []core.ActiveConnection{}}, nil
	}
	return *resp.Traffic, nil
}

// CloseTUNConnection closes one active connection (or "*" for all) inside the LocalSystem TUN instance.
func (r *ServiceTUNRunner) CloseTUNConnection(id string) error {
	resp, err := r.roundTrip(IPCRequest{Cmd: "tun_close_conn", ConnectionID: id}, 2*time.Second)
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("tun_close_conn failed: %s", resp.Error)
	}
	return nil
}
