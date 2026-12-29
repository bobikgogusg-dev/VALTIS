//go:build darwin

package tunnel

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// ProxySnapshot captures exact pre-existing macOS networksetup proxy settings per service.
type ProxySnapshot struct {
	Enable        uint32
	Server        string
	Override      string
	AutoConfigURL string
	AutoDetect    bool
	RawFlags      uint32
	Services      []darwinServiceProxy
}

type darwinServiceProxy struct {
	Service        string
	WebEnabled     bool
	WebHost        string
	WebPort        string
	SecureEnabled  bool
	SecureHost     string
	SecurePort     string
	SocksEnabled   bool
	SocksHost      string
	SocksPort      string
	AutoProxyOn    bool
	AutoProxyURL   string
	AutoDiscovery  bool
	BypassDomains  []string
	HasBypassField bool
}

// SystemProxyStore abstracts OS proxy settings.
type SystemProxyStore interface {
	Read() (ProxySnapshot, error)
	Write(snap ProxySnapshot) error
}

type darwinNetworkSetupStore struct{}

func validateProxyHostPort(addr string) (string, string, error) {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", "", fmt.Errorf("invalid proxy address %q: %w", addr, err)
	}
	if strings.TrimSpace(host) == "" {
		return "", "", fmt.Errorf("empty proxy host in %q", addr)
	}
	p, perr := strconv.Atoi(portStr)
	if perr != nil || p < 1 || p > 65535 {
		return "", "", fmt.Errorf("invalid proxy port %q (must be 1..65535)", portStr)
	}
	return host, portStr, nil
}

func listDarwinNetworkServices() ([]string, error) {
	out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil, fmt.Errorf("networksetup -listallnetworkservices: %w", err)
	}
	var services []string
	for _, raw := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(strings.ToLower(line), "an asterisk") {
			continue
		}
		services = append(services, line)
	}
	return services, nil
}

func readDarwinServiceProxy(service, flag string) (enabled bool, host, port string, err error) {
	out, err := exec.Command("networksetup", flag, service).Output()
	if err != nil {
		return false, "", "", fmt.Errorf("networksetup %s %q: %w", flag, service, err)
	}
	for _, raw := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "Enabled:") {
			enabled = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "Enabled:")), "Yes")
		} else if strings.HasPrefix(line, "Server:") {
			host = strings.TrimSpace(strings.TrimPrefix(line, "Server:"))
		} else if strings.HasPrefix(line, "Port:") {
			port = strings.TrimSpace(strings.TrimPrefix(line, "Port:"))
		}
	}
	return enabled, host, port, nil
}

func readDarwinAutoProxy(service string) (enabled bool, pacURL string, err error) {
	out, err := exec.Command("networksetup", "-getautoproxyurl", service).Output()
	if err != nil {
		return false, "", fmt.Errorf("networksetup -getautoproxyurl %q: %w", service, err)
	}
	for _, raw := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "Enabled:") {
			enabled = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "Enabled:")), "Yes")
		} else if strings.HasPrefix(line, "URL:") {
			pacURL = strings.TrimSpace(strings.TrimPrefix(line, "URL:"))
			if strings.EqualFold(pacURL, "(null)") {
				pacURL = ""
			}
		}
	}
	return enabled, pacURL, nil
}

func readDarwinAutoDiscovery(service string) (bool, error) {
	out, err := exec.Command("networksetup", "-getproxyautodiscovery", service).Output()
	if err != nil {
		return false, fmt.Errorf("networksetup -getproxyautodiscovery %q: %w", service, err)
	}
	return strings.Contains(strings.ToLower(string(out)), ": on"), nil
}

func readDarwinBypassDomains(service string) ([]string, error) {
	out, err := exec.Command("networksetup", "-getproxybypassdomains", service).Output()
	if err != nil {
		return nil, fmt.Errorf("networksetup -getproxybypassdomains %q: %w", service, err)
	}
	text := strings.TrimSpace(string(out))
	if text == "" || strings.Contains(strings.ToLower(text), "there aren't any bypass domains") {
		return []string{}, nil
	}
	var domains []string
	for _, raw := range strings.Split(text, "\n") {
		if d := strings.TrimSpace(raw); d != "" {
			domains = append(domains, d)
		}
	}
	return domains, nil
}

func (s *darwinNetworkSetupStore) Read() (ProxySnapshot, error) {
	svcs, err := listDarwinNetworkServices()
	if err != nil {
		return ProxySnapshot{}, err
	}
	snap := ProxySnapshot{Services: make([]darwinServiceProxy, 0, len(svcs))}
	for _, svc := range svcs {
		we, wh, wp, werr := readDarwinServiceProxy(svc, "-getwebproxy")
		if werr != nil {
			return ProxySnapshot{}, werr
		}
		se, sh, sp, serr := readDarwinServiceProxy(svc, "-getsecurewebproxy")
		if serr != nil {
			return ProxySnapshot{}, serr
		}
		ke, kh, kp, kerr := readDarwinServiceProxy(svc, "-getsocksfirewallproxy")
		if kerr != nil {
			return ProxySnapshot{}, kerr
		}
		ae, au, aerr := readDarwinAutoProxy(svc)
		if aerr != nil {
			return ProxySnapshot{}, aerr
		}
		ad, derr := readDarwinAutoDiscovery(svc)
		if derr != nil {
			return ProxySnapshot{}, derr
		}
		byp, berr := readDarwinBypassDomains(svc)
		if berr != nil {
			return ProxySnapshot{}, berr
		}
		snap.Services = append(snap.Services, darwinServiceProxy{
			Service:        svc,
			WebEnabled:     we,
			WebHost:        wh,
			WebPort:        wp,
			SecureEnabled:  se,
			SecureHost:     sh,
			SecurePort:     sp,
			SocksEnabled:   ke,
			SocksHost:      kh,
			SocksPort:      kp,
			AutoProxyOn:    ae,
			AutoProxyURL:   au,
			AutoDiscovery:  ad,
			BypassDomains:  byp,
			HasBypassField: true,
		})
		if we && wh != "" && wp != "" && snap.Server == "" {
			snap.Enable = 1
			snap.Server = net.JoinHostPort(wh, wp)
		}
	}
	return snap, nil
}

func (s *darwinNetworkSetupStore) Write(snap ProxySnapshot) error {
	if snap.Enable == 1 && snap.Server != "" {
		host, port, err := validateProxyHostPort(snap.Server)
		if err != nil {
			return err
		}
		svcs, err := listDarwinNetworkServices()
		if err != nil {
			return err
		}
		if len(svcs) == 0 {
			return errors.New("no active macOS network services found")
		}
		bypass := []string{"localhost", "127.0.0.1", "::1", "*.local", "169.254/16", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
		var errs []error
		for _, svc := range svcs {
			cmds := [][]string{
				{"-setautoproxystate", svc, "off"},
				{"-setproxyautodiscovery", svc, "off"},
				{"-setwebproxy", svc, host, port},
				{"-setsecurewebproxy", svc, host, port},
				{"-setwebproxystate", svc, "on"},
				{"-setsecurewebproxystate", svc, "on"},
				append([]string{"-setproxybypassdomains", svc}, bypass...),
			}
			for _, args := range cmds {
				if err := exec.Command("networksetup", args...).Run(); err != nil {
					errs = append(errs, fmt.Errorf("%s %s: %w", svc, args[0], err))
				}
			}
		}
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
		return nil
	}

	if len(snap.Services) == 0 {
		return errors.New("cannot restore macOS proxy: missing pre-apply snapshot")
	}
	var errs []error
	for _, st := range snap.Services {
		if st.WebEnabled && st.WebHost != "" && st.WebPort != "" {
			if err := exec.Command("networksetup", "-setwebproxy", st.Service, st.WebHost, st.WebPort).Run(); err != nil {
				errs = append(errs, err)
			}
			if err := exec.Command("networksetup", "-setwebproxystate", st.Service, "on").Run(); err != nil {
				errs = append(errs, err)
			}
		} else {
			if err := exec.Command("networksetup", "-setwebproxystate", st.Service, "off").Run(); err != nil {
				errs = append(errs, err)
			}
		}
		if st.SecureEnabled && st.SecureHost != "" && st.SecurePort != "" {
			if err := exec.Command("networksetup", "-setsecurewebproxy", st.Service, st.SecureHost, st.SecurePort).Run(); err != nil {
				errs = append(errs, err)
			}
			if err := exec.Command("networksetup", "-setsecurewebproxystate", st.Service, "on").Run(); err != nil {
				errs = append(errs, err)
			}
		} else {
			if err := exec.Command("networksetup", "-setsecurewebproxystate", st.Service, "off").Run(); err != nil {
				errs = append(errs, err)
			}
		}
		if st.SocksEnabled && st.SocksHost != "" && st.SocksPort != "" {
			if err := exec.Command("networksetup", "-setsocksfirewallproxy", st.Service, st.SocksHost, st.SocksPort).Run(); err != nil {
				errs = append(errs, err)
			}
			if err := exec.Command("networksetup", "-setsocksfirewallproxystate", st.Service, "on").Run(); err != nil {
				errs = append(errs, err)
			}
		} else {
			if err := exec.Command("networksetup", "-setsocksfirewallproxystate", st.Service, "off").Run(); err != nil {
				errs = append(errs, err)
			}
		}
		if st.AutoProxyOn && st.AutoProxyURL != "" {
			if err := exec.Command("networksetup", "-setautoproxyurl", st.Service, st.AutoProxyURL).Run(); err != nil {
				errs = append(errs, err)
			}
			if err := exec.Command("networksetup", "-setautoproxystate", st.Service, "on").Run(); err != nil {
				errs = append(errs, err)
			}
		} else {
			if err := exec.Command("networksetup", "-setautoproxystate", st.Service, "off").Run(); err != nil {
				errs = append(errs, err)
			}
		}
		adState := "off"
		if st.AutoDiscovery {
			adState = "on"
		}
		if err := exec.Command("networksetup", "-setproxyautodiscovery", st.Service, adState).Run(); err != nil {
			errs = append(errs, err)
		}
		if st.HasBypassField {
			var bypArgs []string
			if len(st.BypassDomains) == 0 {
				bypArgs = []string{"-setproxybypassdomains", st.Service, "Empty"}
			} else {
				bypArgs = append([]string{"-setproxybypassdomains", st.Service}, st.BypassDomains...)
			}
			if err := exec.Command("networksetup", bypArgs...).Run(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// SystemProxyManager manages macOS system proxy settings with exact snapshot/restore.
type SystemProxyManager struct {
	mu          sync.Mutex
	store       SystemProxyStore
	applied     bool
	appliedAddr string
	hasSnapshot bool
	snapshot    ProxySnapshot
}

func NewSystemProxyManager(store SystemProxyStore) *SystemProxyManager {
	if store == nil {
		store = &darwinNetworkSetupStore{}
	}
	return &SystemProxyManager{store: store}
}

func (m *SystemProxyManager) Apply(proxyAddr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasSnapshot {
		snap, err := m.store.Read()
		if err != nil {
			return fmt.Errorf("tunnel: failed to snapshot macOS system proxy: %w", err)
		}
		// Never capture a dead crashed loopback proxy as original snapshot (would break internet on Disconnect).
		if snap.Enable != 0 && isDeadLoopbackProxy(snap.Server) {
			snap.Enable = 0
			snap.Server = ""
			for i := range snap.Services {
				svc := &snap.Services[i]
				if svc.WebEnabled && isDeadLoopbackProxy(net.JoinHostPort(svc.WebHost, svc.WebPort)) {
					svc.WebEnabled = false
					svc.WebHost = ""
					svc.WebPort = ""
				}
				if svc.SecureEnabled && isDeadLoopbackProxy(net.JoinHostPort(svc.SecureHost, svc.SecurePort)) {
					svc.SecureEnabled = false
					svc.SecureHost = ""
					svc.SecurePort = ""
				}
				if svc.SocksEnabled && isDeadLoopbackProxy(net.JoinHostPort(svc.SocksHost, svc.SocksPort)) {
					svc.SocksEnabled = false
					svc.SocksHost = ""
					svc.SocksPort = ""
				}
			}
		}
		m.snapshot = snap
		m.hasSnapshot = true
	}
	if err := m.store.Write(ProxySnapshot{Enable: 1, Server: proxyAddr}); err != nil {
		// Fail closed: roll back any partially configured service to the exact pre-apply snapshot.
		_ = m.store.Write(m.snapshot)
		m.hasSnapshot = false
		return fmt.Errorf("tunnel: failed to apply macOS system proxy (rolled back): %w", err)
	}
	m.applied = true
	m.appliedAddr = proxyAddr
	return nil
}

func (m *SystemProxyManager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.applied {
		return nil
	}
	if cur, rerr := m.store.Read(); rerr == nil {
		curSrv := strings.TrimSpace(cur.Server)
		appliedSrv := strings.TrimSpace(m.appliedAddr)
		if cur.Enable != 0 && curSrv != "" && appliedSrv != "" && !strings.EqualFold(curSrv, appliedSrv) {
			// Another application took ownership of the macOS system proxy; do NOT overwrite it with a stale snapshot!
			m.applied = false
			m.appliedAddr = ""
			m.hasSnapshot = false
			return nil
		}
	}
	if err := m.store.Write(m.snapshot); err != nil {
		return fmt.Errorf("tunnel: failed to restore macOS system proxy: %w", err)
	}
	m.applied = false
	m.appliedAddr = ""
	m.hasSnapshot = false
	return nil
}

func (m *SystemProxyManager) IsApplied() (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied, m.appliedAddr
}

// VerifyLive confirms the active macOS system proxy still points to expectedAddr.
func (m *SystemProxyManager) VerifyLive(expectedAddr string) bool {
	snap, err := m.store.Read()
	if err != nil {
		return false
	}
	return snap.Enable == 1 && strings.EqualFold(strings.TrimSpace(snap.Server), strings.TrimSpace(expectedAddr))
}

// ReadSystemProxyState reads live macOS networksetup proxy status.
func ReadSystemProxyState() (bool, string, error) {
	snap, err := (&darwinNetworkSetupStore{}).Read()
	if err != nil {
		return false, "", err
	}
	return snap.Enable == 1, snap.Server, nil
}
