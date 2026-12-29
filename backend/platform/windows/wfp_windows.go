//go:build windows

package winplatform

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	rpcCAuthnWinNT              = 10
	fwpmSessionFlagDynamic      = 0x00000001
	fwpActionBlock              = 0x00001001
	fwpActionPermit             = 0x00001002
	fwpMatchEqual               = 0
	fwpMatchFlagsAllSet         = 6
	fwpUint8                    = 1
	fwpUint16                   = 2
	fwpUint32                   = 3
	fwpUint64                   = 4
	fwpV4AddrMask               = 256 // FWP_V4_ADDR_MASK (0x100) verified against <fwptypes.h>
	fwpV6AddrMask               = 257 // FWP_V6_ADDR_MASK (0x101) verified against <fwptypes.h>
	fwpConditionFlagIsLoopback  = 0x00000001
	fwpmFilterFlagNone          = 0
	fwpErrAlreadyExists         = 0x80320009
	fwpErrFilterNotFound        = 0x80320003
	ipProtoTCP                  = 6
	ipProtoUDP                  = 17
)

var (
	modFwpuclnt              = windows.NewLazySystemDLL("fwpuclnt.dll")
	modIphlpapi              = windows.NewLazySystemDLL("iphlpapi.dll")
	procFwpmEngineOpen0      = modFwpuclnt.NewProc("FwpmEngineOpen0")
	procFwpmEngineClose0     = modFwpuclnt.NewProc("FwpmEngineClose0")
	procFwpmSubLayerAdd0     = modFwpuclnt.NewProc("FwpmSubLayerAdd0")
	procFwpmSubLayerDelete0  = modFwpuclnt.NewProc("FwpmSubLayerDeleteByKey0")
	procFwpmFilterAdd0       = modFwpuclnt.NewProc("FwpmFilterAdd0")
	procFwpmFilterDeleteById = modFwpuclnt.NewProc("FwpmFilterDeleteById0")
	procFwpmTxnBegin0        = modFwpuclnt.NewProc("FwpmTransactionBegin0")
	procFwpmTxnCommit0       = modFwpuclnt.NewProc("FwpmTransactionCommit0")
	procFwpmTxnAbort0        = modFwpuclnt.NewProc("FwpmTransactionAbort0")
	procConvertIfIdxToLuid   = modIphlpapi.NewProc("ConvertInterfaceIndexToLuid")

	// Official Microsoft WFP Layer & Condition GUIDs (verified against Windows SDK / fwpmu.h)
	fwpmLayerALEAuthConnectV4 = windows.GUID{
		Data1: 0xc38d57d1, Data2: 0x05a7, Data3: 0x4c33,
		Data4: [8]byte{0x90, 0x4f, 0x7f, 0xbc, 0xee, 0xe6, 0x0e, 0x82},
	}
	fwpmLayerALEAuthConnectV6 = windows.GUID{
		Data1: 0x4a72393b, Data2: 0x319f, Data3: 0x44bc,
		Data4: [8]byte{0x84, 0xc3, 0xba, 0x54, 0xdc, 0xb3, 0xb6, 0xb4},
	}
	fwpmConditionIPRemoteAddress = windows.GUID{
		Data1: 0xb235ae9a, Data2: 0x1d64, Data3: 0x49b8,
		Data4: [8]byte{0xa4, 0x4c, 0x5f, 0xf3, 0xd9, 0x09, 0x50, 0x45},
	}
	fwpmConditionIPLocalInterface = windows.GUID{
		Data1: 0x4cd62a49, Data2: 0x59c3, Data3: 0x4969,
		Data4: [8]byte{0xb7, 0xf3, 0xbd, 0xa5, 0xd3, 0x28, 0x90, 0xa4},
	}
	fwpmConditionIPRemotePort = windows.GUID{
		Data1: 0xc35a604d, Data2: 0xd22b, Data3: 0x4e1a,
		Data4: [8]byte{0x91, 0xb4, 0x68, 0xf6, 0x74, 0xee, 0x67, 0x4b},
	}
	fwpmConditionIPProtocol = windows.GUID{
		Data1: 0x3971ef2b, Data2: 0x623e, Data3: 0x4f9a,
		Data4: [8]byte{0x8c, 0xb1, 0x6e, 0x79, 0xb8, 0x06, 0xb9, 0xa7},
	}
	fwpmConditionFlags = windows.GUID{
		Data1: 0x632ce23b, Data2: 0x5167, Data3: 0x435c,
		Data4: [8]byte{0x86, 0xd7, 0xe9, 0x03, 0x68, 0x4a, 0xa8, 0x0c},
	}
	valtisSubLayerKey = windows.GUID{
		Data1: 0x7a2194f1, Data2: 0x5b6c, Data3: 0x4e83,
		Data4: [8]byte{0x9d, 0x20, 0x56, 0x41, 0x4c, 0x54, 0x49, 0x53},
	}
)

type fwpmDisplayData0 struct {
	Name        *uint16
	Description *uint16
}

type fwpmSession0 struct {
	SessionKey           windows.GUID
	DisplayData          fwpmDisplayData0
	Flags                uint32
	TxnWaitTimeoutInMSec uint32
	ProcessId            uint32
	Sid                  uintptr
	Username             *uint16
	KernelMode           int32
}

type fwpByteBlob struct {
	Size uint32
	Data *byte
}

type fwpmSubLayer0 struct {
	SubLayerKey  windows.GUID
	DisplayData  fwpmDisplayData0
	Flags        uint16
	ProviderKey  *windows.GUID
	ProviderData fwpByteBlob
	Weight       uint16
}

type fwpV4AddrAndMask struct {
	Addr uint32
	Mask uint32
}

type fwpV6AddrAndMask struct {
	Addr         [16]byte
	PrefixLength uint8
}

type fwpmAction0 struct {
	Type           uint32
	FilterTypeGUID windows.GUID
}

// IsElevated reports whether the current Windows process token has Administrator or SYSTEM privileges.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

type wfpAPI struct {
	isElevated     func() bool
	engineOpen     func(session *fwpmSession0) (uintptr, uint32)
	engineClose    func(handle uintptr)
	engineCloseRC  func(handle uintptr) uint32
	subLayerAdd    func(handle uintptr, sl *fwpmSubLayer0) uint32
	subLayerDelete func(handle uintptr, key *windows.GUID)
	filterAdd      func(handle uintptr, flt *fwpmFilter0) (uint64, uint32)
	filterDelete   func(handle uintptr, id uint64)
	filterDeleteRC func(handle uintptr, id uint64) uint32
	txnBegin       func(handle uintptr) uint32
	txnCommit      func(handle uintptr) uint32
	txnAbort       func(handle uintptr) uint32
	lookupLUID     func(ifaceName string) (uint64, bool)
}

func realWFPAPI() wfpAPI {
	return wfpAPI{
		isElevated: IsElevated,
		engineOpen: func(session *fwpmSession0) (uintptr, uint32) {
			var handle uintptr
			r1, _, _ := procFwpmEngineOpen0.Call(
				0, rpcCAuthnWinNT, 0,
				uintptr(unsafe.Pointer(session)),
				uintptr(unsafe.Pointer(&handle)),
			)
			runtime.KeepAlive(session)
			return handle, uint32(r1)
		},
		engineClose: func(handle uintptr) {
			_, _, _ = procFwpmEngineClose0.Call(handle)
		},
		engineCloseRC: func(handle uintptr) uint32 {
			r, _, _ := procFwpmEngineClose0.Call(handle)
			return uint32(r)
		},
		subLayerAdd: func(handle uintptr, sl *fwpmSubLayer0) uint32 {
			r, _, _ := procFwpmSubLayerAdd0.Call(handle, uintptr(unsafe.Pointer(sl)), 0)
			runtime.KeepAlive(sl)
			return uint32(r)
		},
		subLayerDelete: func(handle uintptr, key *windows.GUID) {
			_, _, _ = procFwpmSubLayerDelete0.Call(handle, uintptr(unsafe.Pointer(key)))
			runtime.KeepAlive(key)
		},
		filterAdd: func(handle uintptr, flt *fwpmFilter0) (uint64, uint32) {
			var filterID uint64
			r, _, _ := procFwpmFilterAdd0.Call(
				handle,
				uintptr(unsafe.Pointer(flt)),
				0,
				uintptr(unsafe.Pointer(&filterID)),
			)
			runtime.KeepAlive(flt)
			return filterID, uint32(r)
		},
		filterDelete: func(handle uintptr, id uint64) {
			_ = callFilterDeleteByID(handle, id)
		},
		filterDeleteRC: func(handle uintptr, id uint64) uint32 {
			return callFilterDeleteByID(handle, id)
		},
		txnBegin: func(handle uintptr) uint32 {
			r, _, _ := procFwpmTxnBegin0.Call(handle, 0)
			return uint32(r)
		},
		txnCommit: func(handle uintptr) uint32 {
			r, _, _ := procFwpmTxnCommit0.Call(handle)
			return uint32(r)
		},
		txnAbort: func(handle uintptr) uint32 {
			r, _, _ := procFwpmTxnAbort0.Call(handle)
			return uint32(r)
		},
		lookupLUID: lookupInterfaceLUID,
	}
}

// WFPFirewallBackend installs real Windows Filtering Platform (FwpmEngineOpen0 / FwpmFilterAdd0)
// outbound kill-switch rules on FWPM_LAYER_ALE_AUTH_CONNECT_V4 and V6.
type WFPFirewallBackend struct {
	mu           sync.Mutex
	api          wfpAPI
	luidRetries  int
	engineHandle uintptr
	filterIDs    []uint64
	subLayerUp   bool
}

// NewWFPFirewallBackend returns the real Windows Filtering Platform backend.
func NewWFPFirewallBackend() *WFPFirewallBackend {
	return &WFPFirewallBackend{
		api:         realWFPAPI(),
		luidRetries: 10,
	}
}

// ActiveFilterCount reports the number of currently installed WFP filters.
func (w *WFPFirewallBackend) ActiveFilterCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.filterIDs)
}

// InstallKillSwitch opens (or atomically updates) a dynamic WFP session, adds PERMIT filters for loopback (V4/V6),
// all resolved VPN server endpoints (IPv4 + IPv6 A/AAAA, supporting comma-separated multi-outbound JSON hosts),
// and the TUN interface (if present), then adds BLOCK-ALL outbound filters on V4 and V6 layers.
// During replacement, existing filters remain ACTIVE until every replacement filter is installed (zero leak window),
// and any failure rolls back ONLY the new filters while preserving the prior blocking policy fail-closed.
func (w *WFPFirewallBackend) InstallKillSwitch(allowedServerIP string, tunInterface string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.api.isElevated == nil {
		w.api = realWFPAPI()
	}
	if !w.api.isElevated() {
		return ErrElevationRequired
	}

	// Pre-resolve TUN interface LUID BEFORE touching any active WFP filters so a lookup failure
	// during server switch or wake-from-sleep NEVER drops existing fail-closed protection!
	var (
		tunLUID uint64
		hasTUN  bool
	)
	if iface := strings.TrimSpace(tunInterface); iface != "" {
		attempts := 1 + w.luidRetries
		if attempts < 1 {
			attempts = 1
		}
		for i := 0; i < attempts; i++ {
			if luid, ok := w.api.lookupLUID(iface); ok {
				tunLUID = luid
				hasTUN = true
				break
			}
			if i+1 < attempts {
				time.Sleep(150 * time.Millisecond)
			}
		}
		if !hasTUN {
			return fmt.Errorf("wfp: TUN-адаптер %q не найден, Kill Switch не изменен во избежание блокировки или утечки", iface)
		}
	}

	// Pre-resolve all allowed VPN server hosts (single host or comma-separated multi-outbound JSON hosts).
	// FAIL-CLOSED: never install BLOCK-ALL filters with zero permitted VPN endpoints (prevents permanent self-lockout).
	v4Addrs, v6Addrs := resolveAllEndpoints(allowedServerIP)
	if len(v4Addrs) == 0 && len(v6Addrs) == 0 {
		return fmt.Errorf("wfp: не удалось разрешить ни одного IP VPN-сервера (%q); Kill Switch не изменен во избежание самоблокировки", allowedServerIP)
	}

	openedNewSession := false
	if w.engineHandle == 0 {
		namePtr, _ := syscall.UTF16PtrFromString("VALTIS_NEXT WFP Kill Switch")
		descPtr, _ := syscall.UTF16PtrFromString("Dynamic fail-closed outbound filter session")
		session := fwpmSession0{
			DisplayData: fwpmDisplayData0{Name: namePtr, Description: descPtr},
			Flags:       fwpmSessionFlagDynamic,
		}

		handle, r1 := w.api.engineOpen(&session)
		runtime.KeepAlive(namePtr)
		runtime.KeepAlive(descPtr)
		if r1 != 0 || handle == 0 {
			return fmt.Errorf("wfp: FwpmEngineOpen0 failed with code 0x%x", r1)
		}
		w.engineHandle = handle
		openedNewSession = true

		// Register dedicated VALTIS sublayer with max weight.
		subLayer := fwpmSubLayer0{
			SubLayerKey: valtisSubLayerKey,
			DisplayData: fwpmDisplayData0{Name: namePtr, Description: descPtr},
			Weight:      0xFFFF,
		}
		r2 := w.api.subLayerAdd(handle, &subLayer)
		runtime.KeepAlive(namePtr)
		runtime.KeepAlive(descPtr)
		if r2 != 0 && r2 != fwpErrAlreadyExists {
			w.removeLocked()
			return fmt.Errorf("wfp: FwpmSubLayerAdd0 failed with code 0x%x", r2)
		}
		w.subLayerUp = true
	}

	oldFilterIDs := append([]uint64(nil), w.filterIDs...)
	w.filterIDs = nil

	// Use an explicit WFP kernel transaction when available so adding replacement filters AND
	// deleting superseded filters commit in ONE atomic kernel swap (zero coexistence, zero gap!).
	inTxn := false
	if w.api.txnBegin != nil && w.api.txnCommit != nil && w.api.txnAbort != nil {
		if rc := w.api.txnBegin(w.engineHandle); rc != 0 {
			w.filterIDs = oldFilterIDs
			if openedNewSession {
				w.removeLocked()
			}
			return fmt.Errorf("wfp: FwpmTransactionBegin0 failed with code 0x%x", rc)
		}
		inTxn = true
	}

	rollbackNew := func() {
		if inTxn {
			_ = w.api.txnAbort(w.engineHandle)
			inTxn = false
			if openedNewSession {
				w.filterIDs = nil
				w.removeLocked()
			} else {
				w.filterIDs = oldFilterIDs
			}
			return
		}
		for _, id := range w.filterIDs {
			w.api.filterDelete(w.engineHandle, id)
		}
		if openedNewSession {
			w.filterIDs = nil
			w.removeLocked()
		} else {
			// Preserve previous active kill-switch filters fail-closed!
			w.filterIDs = oldFilterIDs
		}
	}

	// 1. Permit loopback traffic on V4 and V6 (IS_LOOPBACK flag + 127.0.0.0/8 + ::1/128).
	if err := w.addPermitLoopbackFlagLocked("VALTIS Permit Loopback Flag V4", fwpmLayerALEAuthConnectV4, 15); err != nil {
		rollbackNew()
		return err
	}
	if err := w.addPermitLoopbackFlagLocked("VALTIS Permit Loopback Flag V6", fwpmLayerALEAuthConnectV6, 15); err != nil {
		rollbackNew()
		return err
	}
	if err := w.addPermitV4CIDRLocked("VALTIS Permit Loopback V4", 0x7f000000, 0xff000000, 15); err != nil {
		rollbackNew()
		return err
	}
	if err := w.addPermitV6LoopbackLocked("VALTIS Permit Loopback V6", 15); err != nil {
		rollbackNew()
		return err
	}

	// 2. Hardened DNS leak protection: do NOT permit blanket RFC1918 UDP/TCP port 53 to LAN routers!
	// All DNS queries must travel exclusively inside the encrypted TUN adapter (valtis-tun0) to dns-proxy (DoH/DoT).

	// 3. Permit ALL VPN server endpoints (IPv4 + IPv6 A/AAAA) so multi-outbound JSON balancers work under Kill Switch.
	for _, ip := range v4Addrs {
		if err := w.addPermitV4CIDRLocked("VALTIS Permit VPN Endpoint V4", ip, 0xffffffff, 14); err != nil {
			rollbackNew()
			return err
		}
	}
	for _, v6 := range v6Addrs {
		if err := w.addPermitV6HostLocked("VALTIS Permit VPN Endpoint V6", v6, 14); err != nil {
			rollbackNew()
			return err
		}
	}

	// 4. Permit traffic routed through the VALTIS TUN adapter LUID.
	if hasTUN {
		if err := w.addPermitInterfaceLUIDLocked("VALTIS Permit TUN V4", fwpmLayerALEAuthConnectV4, tunLUID, 13); err != nil {
			rollbackNew()
			return err
		}
		if err := w.addPermitInterfaceLUIDLocked("VALTIS Permit TUN V6", fwpmLayerALEAuthConnectV6, tunLUID, 13); err != nil {
			rollbackNew()
			return err
		}
	}

	// 5. Block all remaining outbound IPv4 and IPv6 traffic (fail-closed kill switch).
	if err := w.addBlockAllLocked("VALTIS Block Outbound V4", fwpmLayerALEAuthConnectV4, 1); err != nil {
		rollbackNew()
		return err
	}
	if err := w.addBlockAllLocked("VALTIS Block Outbound V6", fwpmLayerALEAuthConnectV6, 1); err != nil {
		rollbackNew()
		return err
	}

	// 6. ONLY AFTER all replacement filters (including BLOCK-ALL V4/V6) are staged,
	// delete superseded filter IDs (tolerating already-deleted FWP_E_FILTER_NOT_FOUND) and commit atomically!
	for _, id := range oldFilterIDs {
		if w.api.filterDeleteRC != nil {
			if rc := w.api.filterDeleteRC(w.engineHandle, id); rc != 0 && rc != fwpErrFilterNotFound {
				rollbackNew()
				return fmt.Errorf("wfp: FwpmFilterDeleteById0(%d) failed with code 0x%x", id, rc)
			}
		} else if w.api.filterDelete != nil {
			w.api.filterDelete(w.engineHandle, id)
		}
	}
	if inTxn {
		if rc := w.api.txnCommit(w.engineHandle); rc != 0 {
			rollbackNew()
			return fmt.Errorf("wfp: FwpmTransactionCommit0 failed with code 0x%x", rc)
		}
		inTxn = false
	}

	return nil
}

// RemoveKillSwitch deletes all installed WFP filters and closes the WFP session cleanly,
// propagating any Win32 WFP error instead of falsely reporting success.
func (w *WFPFirewallBackend) RemoveKillSwitch() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.removeLockedErr()
}

func (w *WFPFirewallBackend) removeLocked() {
	_ = w.removeLockedErr()
}

func (w *WFPFirewallBackend) removeLockedErr() error {
	if w.engineHandle == 0 {
		return nil
	}
	var firstErr error
	var remaining []uint64
	// Delete filters in reverse order so BLOCK-ALL rules are removed BEFORE PERMIT rules.
	for i := len(w.filterIDs) - 1; i >= 0; i-- {
		id := w.filterIDs[i]
		if w.api.filterDeleteRC != nil {
			rc := w.api.filterDeleteRC(w.engineHandle, id)
			if rc != 0 && rc != fwpErrFilterNotFound {
				if firstErr == nil {
					firstErr = fmt.Errorf("wfp: FwpmFilterDeleteById0(%d) failed: 0x%08x", id, rc)
				}
				remaining = append(remaining, id)
			}
		} else if w.api.filterDelete != nil {
			w.api.filterDelete(w.engineHandle, id)
		}
	}
	w.filterIDs = remaining
	if w.subLayerUp {
		w.api.subLayerDelete(w.engineHandle, &valtisSubLayerKey)
		w.subLayerUp = false
	}
	if w.api.engineCloseRC != nil {
		rc := w.api.engineCloseRC(w.engineHandle)
		if rc != 0 {
			if firstErr == nil {
				firstErr = fmt.Errorf("wfp: FwpmEngineClose0 failed: 0x%08x", rc)
			}
			// Keep handle non-zero on close failure so retry remains possible.
			return firstErr
		}
	} else if w.api.engineClose != nil {
		w.api.engineClose(w.engineHandle)
	}
	w.engineHandle = 0
	// Closing the dynamic WFP session deletes any dynamic filters on success.
	w.filterIDs = nil
	return firstErr
}

func (w *WFPFirewallBackend) addPermitLoopbackFlagLocked(label string, layer windows.GUID, weight uint8) error {
	cond := fwpmFilterCondition0{
		FieldKey:  fwpmConditionFlags,
		MatchType: fwpMatchFlagsAllSet,
		ConditionValue: fwpValue0{
			Type:  fwpUint32,
			Value: uintptr(fwpConditionFlagIsLoopback),
		},
	}
	err := w.addFilterLocked(label, layer, fwpActionPermit, weight, &cond, 1)
	runtime.KeepAlive(&cond)
	return err
}

func (w *WFPFirewallBackend) addPermitV4CIDRLocked(label string, addr, mask uint32, weight uint8) error {
	am := fwpV4AddrAndMask{Addr: addr, Mask: mask}
	cond := fwpmFilterCondition0{
		FieldKey:  fwpmConditionIPRemoteAddress,
		MatchType: fwpMatchEqual,
		ConditionValue: fwpValue0{
			Type:  fwpV4AddrMask,
			Value: uintptr(unsafe.Pointer(&am)),
		},
	}
	err := w.addFilterLocked(label, fwpmLayerALEAuthConnectV4, fwpActionPermit, weight, &cond, 1)
	runtime.KeepAlive(&am)
	runtime.KeepAlive(&cond)
	return err
}

func (w *WFPFirewallBackend) addPermitV4DNSLocked(label string, addr, mask uint32, weight uint8) error {
	am := fwpV4AddrAndMask{Addr: addr, Mask: mask}
	for _, proto := range []struct {
		suffix string
		id     uint8
	}{
		{" UDP", ipProtoUDP},
		{" TCP", ipProtoTCP},
	} {
		conds := [3]fwpmFilterCondition0{
			{
				FieldKey:  fwpmConditionIPRemoteAddress,
				MatchType: fwpMatchEqual,
				ConditionValue: fwpValue0{
					Type:  fwpV4AddrMask,
					Value: uintptr(unsafe.Pointer(&am)),
				},
			},
			{
				FieldKey:  fwpmConditionIPRemotePort,
				MatchType: fwpMatchEqual,
				ConditionValue: fwpValue0{
					Type:  fwpUint16,
					Value: uintptr(53),
				},
			},
			{
				FieldKey:  fwpmConditionIPProtocol,
				MatchType: fwpMatchEqual,
				ConditionValue: fwpValue0{
					Type:  fwpUint8,
					Value: uintptr(proto.id),
				},
			},
		}
		err := w.addFilterLocked(label+proto.suffix, fwpmLayerALEAuthConnectV4, fwpActionPermit, weight, &conds[0], 3)
		runtime.KeepAlive(&am)
		runtime.KeepAlive(&conds)
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *WFPFirewallBackend) addPermitV6LoopbackLocked(label string, weight uint8) error {
	var lo [16]byte
	lo[15] = 1
	return w.addPermitV6HostLocked(label, lo, weight)
}

func (w *WFPFirewallBackend) addPermitV6HostLocked(label string, addr [16]byte, weight uint8) error {
	am := fwpV6AddrAndMask{Addr: addr, PrefixLength: 128}
	cond := fwpmFilterCondition0{
		FieldKey:  fwpmConditionIPRemoteAddress,
		MatchType: fwpMatchEqual,
		ConditionValue: fwpValue0{
			Type:  fwpV6AddrMask,
			Value: uintptr(unsafe.Pointer(&am)),
		},
	}
	err := w.addFilterLocked(label, fwpmLayerALEAuthConnectV6, fwpActionPermit, weight, &cond, 1)
	runtime.KeepAlive(&am)
	runtime.KeepAlive(&cond)
	return err
}

func (w *WFPFirewallBackend) addPermitInterfaceLUIDLocked(label string, layer windows.GUID, luid uint64, weight uint8) error {
	val := luid
	cond := fwpmFilterCondition0{
		FieldKey:  fwpmConditionIPLocalInterface,
		MatchType: fwpMatchEqual,
		ConditionValue: fwpValue0{
			Type:  fwpUint64,
			Value: uintptr(unsafe.Pointer(&val)),
		},
	}
	err := w.addFilterLocked(label, layer, fwpActionPermit, weight, &cond, 1)
	runtime.KeepAlive(&val)
	runtime.KeepAlive(&cond)
	return err
}

func (w *WFPFirewallBackend) addBlockAllLocked(label string, layer windows.GUID, weight uint8) error {
	return w.addFilterLocked(label, layer, fwpActionBlock, weight, nil, 0)
}

func (w *WFPFirewallBackend) addFilterLocked(label string, layer windows.GUID, actionType uint32, weight uint8, conds *fwpmFilterCondition0, numConds uint32) error {
	namePtr, _ := syscall.UTF16PtrFromString(label)
	flt := fwpmFilter0{
		DisplayData:         fwpmDisplayData0{Name: namePtr},
		Flags:               fwpmFilterFlagNone,
		LayerKey:            layer,
		SubLayerKey:         valtisSubLayerKey,
		Weight:              fwpValue0{Type: fwpUint8, Value: uintptr(weight)},
		NumFilterConditions: numConds,
		FilterCondition:     conds,
		Action:              fwpmAction0{Type: actionType},
	}
	filterID, r1 := w.api.filterAdd(w.engineHandle, &flt)
	runtime.KeepAlive(namePtr)
	runtime.KeepAlive(&flt)
	if r1 != 0 {
		return fmt.Errorf("wfp: FwpmFilterAdd0(%s) failed with code 0x%x", label, r1)
	}
	w.filterIDs = append(w.filterIDs, filterID)
	return nil
}

func resolveAllEndpoints(raw string) ([]uint32, [][16]byte) {
	seenV4 := make(map[uint32]bool)
	seenV6 := make(map[[16]byte]bool)
	var v4List []uint32
	var v6List [][16]byte

	addIP := func(ip net.IP) {
		if ip == nil {
			return
		}
		if v4 := ip.To4(); v4 != nil {
			u := binary.BigEndian.Uint32(v4)
			if u != 0 && !seenV4[u] {
				seenV4[u] = true
				v4List = append(v4List, u)
			}
			return
		}
		if len(ip) == net.IPv6len {
			var b [16]byte
			copy(b[:], ip.To16())
			if !seenV6[b] {
				seenV6[b] = true
				v6List = append(v6List, b)
			}
		}
	}

	for _, part := range strings.Split(raw, ",") {
		host := strings.TrimSpace(part)
		if host == "" {
			continue
		}
		if ip := net.ParseIP(host); ip != nil {
			addIP(ip)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		cancel()
		if err == nil {
			for _, ipAddr := range ips {
				addIP(ipAddr.IP)
			}
		}
	}
	return v4List, v6List
}

func resolveIPv4Uint32(host string) uint32 {
	v4s, _ := resolveAllEndpoints(host)
	if len(v4s) > 0 {
		return v4s[0]
	}
	return 0
}

func resolveIPv6Bytes(host string) ([16]byte, bool) {
	_, v6s := resolveAllEndpoints(host)
	if len(v6s) > 0 {
		return v6s[0], true
	}
	var out [16]byte
	return out, false
}

func lookupInterfaceLUID(ifaceName string) (uint64, bool) {
	if ifaceName == "" {
		return 0, false
	}
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil || iface.Index <= 0 {
		return 0, false
	}
	var luid uint64
	r1, _, _ := procConvertIfIdxToLuid.Call(uintptr(uint32(iface.Index)), uintptr(unsafe.Pointer(&luid)))
	if r1 != 0 || luid == 0 {
		return 0, false
	}
	return luid, true
}
