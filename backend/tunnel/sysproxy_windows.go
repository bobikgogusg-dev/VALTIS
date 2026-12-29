//go:build windows

package tunnel

import (
	"fmt"
	"net"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	winInetRegPath          = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	internetOptionRefresh   = 37 // INTERNET_OPTION_REFRESH
	internetOptionSettings  = 39 // INTERNET_OPTION_SETTINGS_CHANGED
	internetOptionPerConn   = 75 // INTERNET_OPTION_PER_CONNECTION_OPTION
	perConnFlags            = 1  // INTERNET_PER_CONN_FLAGS
	perConnProxyServer      = 2  // INTERNET_PER_CONN_PROXY_SERVER
	perConnProxyBypass      = 3  // INTERNET_PER_CONN_PROXY_BYPASS
	perConnAutoConfigURL    = 4  // INTERNET_PER_CONN_AUTOCONFIG_URL
	proxyTypeDirect         = 1  // PROXY_TYPE_DIRECT
	proxyTypeProxy          = 2  // PROXY_TYPE_PROXY
	proxyTypeAutoProxyURL   = 4  // PROXY_TYPE_AUTO_PROXY_URL
	proxyTypeAutoDetect     = 8  // PROXY_TYPE_AUTO_DETECT
	defaultProxyBypassLocal = "localhost;127.*;10.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;192.168.*;<local>"
)

// internetPerConnOption matches Win32 INTERNET_PER_CONN_OPTIONW across 386/arm (12B) and amd64/arm64 (16B).
// Using uint64 for Value matches the C union containing 8-byte FILETIME (align 4 on 32-bit, align 8 on 64-bit).
type internetPerConnOption struct {
	Option uint32
	Value  uint64
}

// internetPerConnOptionList matches Win32 INTERNET_PER_CONN_OPTION_LISTW.
type internetPerConnOptionList struct {
	Size        uint32
	Connection  *uint16
	OptionCount uint32
	OptionError uint32
	Options     *internetPerConnOption
}

// ProxySnapshot captures pre-existing Windows WinINET proxy settings (including PAC & Auto-Detect) for exact restoration.
type ProxySnapshot struct {
	Enable        uint32
	Server        string
	Override      string
	AutoConfigURL string
	AutoDetect    bool
	RawFlags      uint32
}

// SystemProxyStore abstracts OS proxy settings so unit tests never mutate host registry.
type SystemProxyStore interface {
	Read() (ProxySnapshot, error)
	Write(snap ProxySnapshot) error
}

type windowsWinInetStore struct{}

func (windowsWinInetStore) Read() (ProxySnapshot, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, winInetRegPath, registry.QUERY_VALUE)
	if err != nil {
		return ProxySnapshot{}, err
	}
	defer k.Close()

	var snap ProxySnapshot
	if v, _, err := k.GetIntegerValue("ProxyEnable"); err == nil {
		snap.Enable = uint32(v)
	}
	if v, _, err := k.GetStringValue("ProxyServer"); err == nil {
		snap.Server = v
	}
	if v, _, err := k.GetStringValue("ProxyOverride"); err == nil {
		snap.Override = v
	}
	if v, _, err := k.GetStringValue("AutoConfigURL"); err == nil {
		snap.AutoConfigURL = v
	}
	if flags, ok := queryWinInetFlags(); ok {
		snap.RawFlags = flags
		snap.AutoDetect = (flags & proxyTypeAutoDetect) != 0
	}
	return snap, nil
}

func (windowsWinInetStore) Write(snap ProxySnapshot) error {
	// 1. Apply via official Win32 INTERNET_OPTION_PER_CONNECTION_OPTION so Windows 10/11
	// atomically updates Connections\DefaultConnectionSettings (picked up instantly by Chrome/Edge/WinHTTP).
	perConnErr := applyWinInetPerConnection(snap)

	// 2. Also sync registry keys (including AutoConfigURL) for legacy readers and notify WinINET.
	k, regErr := registry.OpenKey(registry.CURRENT_USER, winInetRegPath, registry.SET_VALUE)
	if regErr == nil {
		defer k.Close()
		var writeErr error
		if err := k.SetDWordValue("ProxyEnable", snap.Enable); err != nil {
			writeErr = err
		}
		if err := k.SetStringValue("ProxyServer", snap.Server); err != nil && writeErr == nil {
			writeErr = err
		}
		if err := k.SetStringValue("ProxyOverride", snap.Override); err != nil && writeErr == nil {
			writeErr = err
		}
		if strings.TrimSpace(snap.AutoConfigURL) != "" {
			if err := k.SetStringValue("AutoConfigURL", snap.AutoConfigURL); err != nil && writeErr == nil {
				writeErr = err
			}
		} else {
			_ = k.DeleteValue("AutoConfigURL")
		}
		if writeErr == nil || perConnErr == nil {
			notifyWinInetChange()
			return nil
		}
		return fmt.Errorf("wininet proxy update failed (api=%v, reg=%w)", perConnErr, writeErr)
	}
	if perConnErr == nil {
		notifyWinInetChange()
		return nil
	}
	return fmt.Errorf("wininet proxy update failed (api=%v, reg=%w)", perConnErr, regErr)
}

var (
	wininetDLL          = windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOp   = wininetDLL.NewProc("InternetSetOptionW")
	procInternetQueryOp = wininetDLL.NewProc("InternetQueryOptionW")
)

func queryWinInetFlags() (uint32, bool) {
	if procInternetQueryOp.Find() != nil {
		return 0, false
	}
	opts := [1]internetPerConnOption{
		{Option: perConnFlags},
	}
	list := internetPerConnOptionList{
		Size:        uint32(unsafe.Sizeof(internetPerConnOptionList{})),
		Connection:  nil,
		OptionCount: 1,
		Options:     &opts[0],
	}
	sz := list.Size
	ret, _, _ := procInternetQueryOp.Call(
		0,
		uintptr(internetOptionPerConn),
		uintptr(unsafe.Pointer(&list)),
		uintptr(unsafe.Pointer(&sz)),
	)
	runtime.KeepAlive(&opts)
	runtime.KeepAlive(&list)
	if ret == 0 {
		return 0, false
	}
	return uint32(opts[0].Value), true
}

func applyWinInetPerConnection(snap ProxySnapshot) error {
	if procInternetSetOp.Find() != nil {
		return fmt.Errorf("wininet InternetSetOptionW unavailable")
	}
	flags := snap.RawFlags
	if flags == 0 {
		flags = proxyTypeDirect
		if snap.Enable != 0 && snap.Server != "" {
			flags |= proxyTypeProxy
		}
		if strings.TrimSpace(snap.AutoConfigURL) != "" {
			flags |= proxyTypeAutoProxyURL
		}
		if snap.AutoDetect {
			flags |= proxyTypeAutoDetect
		}
	}
	srvPtr, err := windows.UTF16PtrFromString(snap.Server)
	if err != nil {
		return err
	}
	bypassPtr, err := windows.UTF16PtrFromString(snap.Override)
	if err != nil {
		return err
	}
	pacPtr, err := windows.UTF16PtrFromString(snap.AutoConfigURL)
	if err != nil {
		return err
	}

	opts := [4]internetPerConnOption{
		{Option: perConnFlags, Value: uint64(flags)},
		{Option: perConnProxyServer, Value: uint64(uintptr(unsafe.Pointer(srvPtr)))},
		{Option: perConnProxyBypass, Value: uint64(uintptr(unsafe.Pointer(bypassPtr)))},
		{Option: perConnAutoConfigURL, Value: uint64(uintptr(unsafe.Pointer(pacPtr)))},
	}
	list := internetPerConnOptionList{
		Size:        uint32(unsafe.Sizeof(internetPerConnOptionList{})),
		Connection:  nil, // LAN / default connection
		OptionCount: uint32(len(opts)),
		OptionError: 0,
		Options:     &opts[0],
	}
	ret, _, callErr := procInternetSetOp.Call(
		0,
		uintptr(internetOptionPerConn),
		uintptr(unsafe.Pointer(&list)),
		uintptr(list.Size),
	)
	runtime.KeepAlive(srvPtr)
	runtime.KeepAlive(bypassPtr)
	runtime.KeepAlive(pacPtr)
	runtime.KeepAlive(&opts)
	runtime.KeepAlive(&list)
	if ret == 0 {
		return fmt.Errorf("InternetSetOptionW(PER_CONNECTION_OPTION) failed: %v", callErr)
	}
	return nil
}

func notifyWinInetChange() {
	if procInternetSetOp.Find() != nil {
		return
	}
	_, _, _ = procInternetSetOp.Call(0, uintptr(internetOptionSettings), 0, 0)
	_, _, _ = procInternetSetOp.Call(0, uintptr(internetOptionRefresh), 0, 0)
}

// SystemProxyManager safely applies and restores Windows WinINET System Proxy settings.
type SystemProxyManager struct {
	mu          sync.Mutex
	store       SystemProxyStore
	applied     bool
	appliedAddr string
	hasSnapshot bool
	snapshot    ProxySnapshot
}

// NewSystemProxyManager constructs a Windows WinINET SystemProxyManager (or uses custom store in tests).
func NewSystemProxyManager(store SystemProxyStore) *SystemProxyManager {
	if store == nil {
		store = windowsWinInetStore{}
	}
	return &SystemProxyManager{store: store}
}

// Apply snapshots existing WinINET settings (once) and activates proxyAddr (e.g. "127.0.0.1:20809").
func (m *SystemProxyManager) Apply(proxyAddr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.hasSnapshot {
		snap, err := m.store.Read()
		if err != nil {
			return fmt.Errorf("tunnel: failed to snapshot existing Windows system proxy (refusing to overwrite): %w", err)
		}
		// Never capture a dead crashed loopback proxy (e.g. leftover 127.0.0.1:20809) as the original snapshot,
		// otherwise Disconnect would restore the dead proxy and permanently break host internet!
		if snap.Enable != 0 && strings.TrimSpace(snap.Server) != "" {
			if targets, allLoop := extractLoopbackProxyTargets(snap.Server); allLoop && len(targets) > 0 {
				anyAlive := false
				for _, addr := range targets {
					if conn, derr := net.DialTimeout("tcp", addr, 250*time.Millisecond); derr == nil {
						_ = conn.Close()
						anyAlive = true
						break
					}
				}
				if !anyAlive {
					snap.Enable = 0
					snap.Server = ""
					snap.RawFlags &^= proxyTypeProxy
					if snap.RawFlags == 0 {
						snap.RawFlags = proxyTypeDirect
					}
				}
			}
		}
		m.snapshot = snap
		m.hasSnapshot = true
	}
	next := ProxySnapshot{
		Enable:   1,
		Server:   proxyAddr,
		Override: defaultProxyBypassLocal,
		RawFlags: proxyTypeDirect | proxyTypeProxy,
	}
	if err := m.store.Write(next); err != nil {
		return fmt.Errorf("tunnel: failed to apply Windows system proxy: %w", err)
	}
	m.applied = true
	m.appliedAddr = proxyAddr
	return nil
}

// Restore safely restores the snapshotted WinINET proxy settings when previously applied,
// without clobbering a live third-party proxy (e.g. another VPN client) that took ownership mid-session.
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
			// Another application took ownership of WinINET System Proxy; do NOT overwrite it with a stale snapshot!
			m.applied = false
			m.appliedAddr = ""
			m.hasSnapshot = false
			return nil
		}
	}
	if err := m.store.Write(m.snapshot); err != nil {
		return fmt.Errorf("tunnel: failed to restore Windows system proxy: %w", err)
	}
	m.applied = false
	m.appliedAddr = ""
	m.hasSnapshot = false
	return nil
}

// IsApplied returns whether System Proxy is currently active and its configured address.
func (m *SystemProxyManager) IsApplied() (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied, m.appliedAddr
}

// VerifyLive inspects the real Windows WinINET registry store (not cached memory) to detect external tampering.
func (m *SystemProxyManager) VerifyLive(expectedAddr string) bool {
	m.mu.Lock()
	store := m.store
	applied := m.applied
	m.mu.Unlock()
	if !applied || store == nil {
		return false
	}
	snap, err := store.Read()
	if err != nil {
		return false
	}
	return snap.Enable != 0 && strings.EqualFold(strings.TrimSpace(snap.Server), strings.TrimSpace(expectedAddr))
}

// ReadSystemProxyState reads the live Windows WinINET ProxyEnable and ProxyServer values (read-only).
func ReadSystemProxyState() (bool, string, error) {
	snap, err := (windowsWinInetStore{}).Read()
	if err != nil {
		return false, "", err
	}
	return snap.Enable != 0, snap.Server, nil
}
