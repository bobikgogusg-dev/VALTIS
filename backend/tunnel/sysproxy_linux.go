//go:build linux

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

// ProxySnapshot captures complete pre-existing Linux desktop (GNOME / KDE) proxy settings.
type ProxySnapshot struct {
	Enable           uint32
	Server           string
	Override         string
	AutoConfigURL    string
	AutoDetect       bool
	RawFlags         uint32
	HasGnome         bool
	GnomeMode        string
	GnomeHTTPHost    string
	GnomeHTTPPort    string
	GnomeHTTPSHost   string
	GnomeHTTPSPort   string
	GnomeIgnoreHosts string
	HasKDE           bool
	KDEProxyType     string
	KDEHTTPProxy     string
	KDEHTTPSProxy    string
	KDENoProxyFor    string
}

// SystemProxyStore abstracts OS proxy settings.
type SystemProxyStore interface {
	Read() (ProxySnapshot, error)
	Write(snap ProxySnapshot) error
}

type linuxDesktopProxyStore struct{}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func validateLinuxProxyAddr(addr string) (string, string, error) {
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

func trimGSettings(out []byte) string {
	return strings.Trim(strings.TrimSpace(string(out)), "'\"")
}

func kdeTools() (writeTool, readTool string) {
	if hasBinary("kwriteconfig6") && hasBinary("kreadconfig6") {
		return "kwriteconfig6", "kreadconfig6"
	}
	if hasBinary("kwriteconfig5") && hasBinary("kreadconfig5") {
		return "kwriteconfig5", "kreadconfig5"
	}
	return "", ""
}

func readKDEKey(readTool, key string) (string, error) {
	b, err := exec.Command(readTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func (s *linuxDesktopProxyStore) Read() (ProxySnapshot, error) {
	snap := ProxySnapshot{}
	if hasBinary("gsettings") {
		if m, err := exec.Command("gsettings", "get", "org.gnome.system.proxy", "mode").Output(); err == nil {
			snap.HasGnome = true
			snap.GnomeMode = trimGSettings(m)
			if b, err := exec.Command("gsettings", "get", "org.gnome.system.proxy.http", "host").Output(); err == nil {
				snap.GnomeHTTPHost = trimGSettings(b)
			}
			if b, err := exec.Command("gsettings", "get", "org.gnome.system.proxy.http", "port").Output(); err == nil {
				snap.GnomeHTTPPort = trimGSettings(b)
			}
			if b, err := exec.Command("gsettings", "get", "org.gnome.system.proxy.https", "host").Output(); err == nil {
				snap.GnomeHTTPSHost = trimGSettings(b)
			}
			if b, err := exec.Command("gsettings", "get", "org.gnome.system.proxy.https", "port").Output(); err == nil {
				snap.GnomeHTTPSPort = trimGSettings(b)
			}
			if b, err := exec.Command("gsettings", "get", "org.gnome.system.proxy", "ignore-hosts").Output(); err == nil {
				snap.GnomeIgnoreHosts = strings.TrimSpace(string(b))
			}
			if snap.GnomeMode == "manual" && snap.GnomeHTTPHost != "" && snap.GnomeHTTPPort != "" && snap.GnomeHTTPPort != "0" {
				snap.Enable = 1
				snap.Server = net.JoinHostPort(snap.GnomeHTTPHost, snap.GnomeHTTPPort)
			}
		}
	}
	if _, rtool := kdeTools(); rtool != "" {
		if pt, err := readKDEKey(rtool, "ProxyType"); err == nil {
			snap.HasKDE = true
			snap.KDEProxyType = pt
			snap.KDEHTTPProxy, _ = readKDEKey(rtool, "httpProxy")
			snap.KDEHTTPSProxy, _ = readKDEKey(rtool, "httpsProxy")
			snap.KDENoProxyFor, _ = readKDEKey(rtool, "NoProxyFor")
			if snap.Enable == 0 && pt == "1" && snap.KDEHTTPProxy != "" {
				snap.Enable = 1
				snap.Server = strings.TrimPrefix(strings.TrimPrefix(snap.KDEHTTPProxy, "http://"), "https://")
			}
		}
	}
	return snap, nil
}

func (s *linuxDesktopProxyStore) Write(snap ProxySnapshot) error {
	if snap.Enable == 1 && snap.Server != "" {
		host, port, err := validateLinuxProxyAddr(snap.Server)
		if err != nil {
			return err
		}
		var errs []error
		appliedAny := false
		if hasBinary("gsettings") {
			cmds := [][]string{
				{"gsettings", "set", "org.gnome.system.proxy", "mode", "manual"},
				{"gsettings", "set", "org.gnome.system.proxy.http", "host", host},
				{"gsettings", "set", "org.gnome.system.proxy.http", "port", port},
				{"gsettings", "set", "org.gnome.system.proxy.https", "host", host},
				{"gsettings", "set", "org.gnome.system.proxy.https", "port", port},
				{"gsettings", "set", "org.gnome.system.proxy", "ignore-hosts", "['localhost', '127.0.0.0/8', '::1', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16']"},
			}
			okGnome := true
			for _, c := range cmds {
				if err := exec.Command(c[0], c[1:]...).Run(); err != nil {
					errs = append(errs, fmt.Errorf("gnome %s: %w", c[2], err))
					okGnome = false
					break
				}
			}
			if okGnome {
				appliedAny = true
			}
		}
		if wtool, _ := kdeTools(); wtool != "" {
			proxyURL := "http://" + net.JoinHostPort(host, port)
			cmds := [][]string{
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", "1"},
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "httpProxy", proxyURL},
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "httpsProxy", proxyURL},
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "NoProxyFor", "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"},
			}
			okKDE := true
			for _, c := range cmds {
				if err := exec.Command(c[0], c[1:]...).Run(); err != nil {
					errs = append(errs, fmt.Errorf("kde %s: %w", c[5], err))
					okKDE = false
					break
				}
			}
			if okKDE {
				appliedAny = true
			}
		}
		if !appliedAny {
			if len(errs) > 0 {
				return errors.Join(errs...)
			}
			return errors.New("no supported Linux desktop proxy backend (GNOME/KDE) available")
		}
		return nil
	}

	var errs []error
	if snap.HasGnome && hasBinary("gsettings") {
		httpPort := snap.GnomeHTTPPort
		if httpPort == "" {
			httpPort = "0"
		}
		httpsPort := snap.GnomeHTTPSPort
		if httpsPort == "" {
			httpsPort = "0"
		}
		ignoreHosts := snap.GnomeIgnoreHosts
		if ignoreHosts == "" {
			ignoreHosts = "['localhost', '127.0.0.0/8', '::1']"
		}
		mode := snap.GnomeMode
		if mode == "" {
			mode = "none"
		}
		// Restore all endpoint/bypass keys BEFORE re-enabling saved proxy mode, collecting every error.
		cmds := [][]string{
			{"gsettings", "set", "org.gnome.system.proxy.http", "host", snap.GnomeHTTPHost},
			{"gsettings", "set", "org.gnome.system.proxy.http", "port", httpPort},
			{"gsettings", "set", "org.gnome.system.proxy.https", "host", snap.GnomeHTTPSHost},
			{"gsettings", "set", "org.gnome.system.proxy.https", "port", httpsPort},
			{"gsettings", "set", "org.gnome.system.proxy", "ignore-hosts", ignoreHosts},
			{"gsettings", "set", "org.gnome.system.proxy", "mode", mode},
		}
		for _, c := range cmds {
			if err := exec.Command(c[0], c[1:]...).Run(); err != nil {
				errs = append(errs, fmt.Errorf("gnome restore %s %s: %w", c[2], c[3], err))
			}
		}
	}
	if snap.HasKDE {
		if wtool, _ := kdeTools(); wtool != "" {
			pt := snap.KDEProxyType
			if pt == "" {
				pt = "0"
			}
			// Restore URLs and bypass list BEFORE restoring ProxyType, collecting every error.
			cmds := [][]string{
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "httpProxy", snap.KDEHTTPProxy},
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "httpsProxy", snap.KDEHTTPSProxy},
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "NoProxyFor", snap.KDENoProxyFor},
				{wtool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", pt},
			}
			for _, c := range cmds {
				if err := exec.Command(c[0], c[1:]...).Run(); err != nil {
					errs = append(errs, fmt.Errorf("kde restore %s: %w", c[5], err))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// SystemProxyManager manages Linux GNOME/KDE system proxy settings with full snapshot/restore.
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
		store = &linuxDesktopProxyStore{}
	}
	return &SystemProxyManager{store: store}
}

func (m *SystemProxyManager) Apply(proxyAddr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasSnapshot {
		snap, err := m.store.Read()
		if err != nil {
			return fmt.Errorf("tunnel: failed to snapshot Linux system proxy: %w", err)
		}
		// Never capture a dead crashed loopback proxy as original snapshot (would break internet on Disconnect).
		if snap.Enable != 0 && isDeadLoopbackProxy(snap.Server) {
			snap.Enable = 0
			snap.Server = ""
			if snap.HasGnome && snap.GnomeMode == "manual" {
				snap.GnomeMode = "none"
				snap.GnomeHTTPHost = ""
				snap.GnomeHTTPPort = "0"
				snap.GnomeHTTPSHost = ""
				snap.GnomeHTTPSPort = "0"
			}
			if snap.HasKDE && snap.KDEProxyType == "1" {
				snap.KDEProxyType = "0"
				snap.KDEHTTPProxy = ""
				snap.KDEHTTPSProxy = ""
			}
		}
		m.snapshot = snap
		m.hasSnapshot = true
	}
	if err := m.store.Write(ProxySnapshot{Enable: 1, Server: proxyAddr}); err != nil {
		return fmt.Errorf("tunnel: failed to apply Linux system proxy: %w", err)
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
			// Another application took ownership of the desktop system proxy; do NOT overwrite it with a stale snapshot!
			m.applied = false
			m.appliedAddr = ""
			m.hasSnapshot = false
			return nil
		}
	}
	if err := m.store.Write(m.snapshot); err != nil {
		return fmt.Errorf("tunnel: failed to restore Linux system proxy: %w", err)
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

// VerifyLive reads GNOME or KDE live proxy state and compares it strictly against expectedAddr.
func (m *SystemProxyManager) VerifyLive(expectedAddr string) bool {
	snap, err := m.store.Read()
	if err != nil || (!snap.HasGnome && !snap.HasKDE) {
		return false
	}
	return snap.Enable == 1 && strings.EqualFold(strings.TrimSpace(snap.Server), strings.TrimSpace(expectedAddr))
}

// ReadSystemProxyState reads live Linux desktop system proxy state.
func ReadSystemProxyState() (bool, string, error) {
	snap, err := (&linuxDesktopProxyStore{}).Read()
	if err != nil {
		return false, "", err
	}
	return snap.Enable == 1, snap.Server, nil
}
