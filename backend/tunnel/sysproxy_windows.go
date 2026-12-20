//go:build windows

package tunnel

import (
	"fmt"
	"strings"
	"sync"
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
	proxyTypeDirect         = 1  // PROXY_TYPE_DIRECT
	proxyTypeProxy          = 2  // PROXY_TYPE_PROXY
	defaultProxyBypassLocal = "localhost;127.*;10.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;192.168.*;<local>"
)

// internetPerConnOption matches Win32 INTERNET_PER_CONN_OPTIONW (both amd64 and 386).
type internetPerConnOption struct {
	Option uint32
	Value  uintptr // Union: DWORD or LPWSTR (pointer-sized on 32-bit, 8-byte aligned on 64-bit; matches Go struct alignment)
}

// internetPerConnOptionList matches Win32 INTERNET_PER_CONN_OPTION_LISTW.
type internetPerConnOptionList struct {
	Size        uint32
	Connection  *uint16
	OptionCount uint32
	OptionError uint32
	Options     *internetPerConnOption
}

// ProxySnapshot captures pre-existing Windows WinINET proxy settings for exact restoration.
type ProxySnapshot struct {
	Enable   uint32
	Server   string
	Override string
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
	return snap, nil
}

func (windowsWinInetStore) Write(snap ProxySnapshot) error {
	// 1. Apply via official Win32 INTERNET_OPTION_PER_CONNECTION_OPTION so Windows 10/11
	// atomically updates Connections\DefaultConnectionSettings (picked up instantly by Chrome/Edge/WinHTTP).
	perConnErr := applyWinInetPerConnection(snap)

	// 2. Also sync registry keys for legacy readers and notify WinINET.
	k, regErr := registry.OpenKey(registry.CURRENT_USER, winInetRegPath, registry.SET_VALUE)
	if regErr == nil {
		defer k.Close()
		_ = k.SetDWordValue("ProxyEnable", snap.Enable)
		_ = k.SetStringValue("ProxyServer", snap.Server)
		_ = k.SetStringValue("ProxyOverride", snap.Override)
		notifyWinInetChange()
		return nil
	}
	if perConnErr == nil {
		notifyWinInetChange()
		return nil
	}
	return regErr
}

var (
	wininetDLL        = windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOp = wininetDLL.NewProc("InternetSetOptionW")
)

func applyWinInetPerConnection(snap ProxySnapshot) error {
	if procInternetSetOp.Find() != nil {
		return fmt.Errorf("wininet InternetSetOptionW unavailable")
	}
	flags := uint32(proxyTypeDirect)
	if snap.Enable != 0 && snap.Server != "" {
		flags = proxyTypeDirect | proxyTypeProxy
	}
	srvPtr, err := windows.UTF16PtrFromString(snap.Server)
	if err != nil {
		return err
	}
	bypassPtr, err := windows.UTF16PtrFromString(snap.Override)
	if err != nil {
		return err
	}

	opts := [3]internetPerConnOption{
		{Option: perConnFlags, Value: uintptr(flags)},
		{Option: perConnProxyServer, Value: uintptr(unsafe.Pointer(srvPtr))},
		{Option: perConnProxyBypass, Value: uintptr(unsafe.Pointer(bypassPtr))},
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
		if err == nil {
			m.snapshot = snap
		}
		m.hasSnapshot = true
	}
	next := ProxySnapshot{
		Enable:   1,
		Server:   proxyAddr,
		Override: defaultProxyBypassLocal,
	}
	if err := m.store.Write(next); err != nil {
		return fmt.Errorf("tunnel: failed to apply Windows system proxy: %w", err)
	}
	m.applied = true
	m.appliedAddr = proxyAddr
	return nil
}

// Restore unconditionally restores the snapshotted WinINET proxy settings when previously applied.
func (m *SystemProxyManager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.applied {
		return nil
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
