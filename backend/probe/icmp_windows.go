//go:build windows

package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modIphlpapiProbe    = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFileP = modIphlpapiProbe.NewProc("IcmpCreateFile")
	procIcmpCloseP      = modIphlpapiProbe.NewProc("IcmpCloseHandle")
	procIcmpSendEchoP   = modIphlpapiProbe.NewProc("IcmpSendEcho")
)

type icmpEchoReplyWin struct {
	Address       uint32
	Status        uint32
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	OptionsTTL    uint8
	OptionsTOS    uint8
	OptionsFlags  uint8
	OptionsSize   uint8
	OptionsData   uintptr
}

func isHostElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// rawICMPEcho performs one Windows IcmpSendEcho probe.
// On Windows without Administrator privileges, immediately skips in 0ms with access_denied
// so unprivileged users never pay DNS/syscall latency for ICMP.
// Returns (latencyMs, skipped, errCode, err).
func rawICMPEcho(host string, timeout time.Duration) (int, bool, string, error) {
	if !isHostElevated() {
		return 0, true, "access_denied", errors.New("skipped (no admin)")
	}
	ms, err := sendWindowsEcho(host, timeout)
	if err != nil {
		if isAccessDeniedErr(err) {
			return 0, true, "access_denied", errors.New("skipped (no admin)")
		}
		return 0, false, classifyNetErr(err), err
	}
	return ms, false, "", nil
}

func sendWindowsEcho(host string, timeout time.Duration) (int, error) {
	ip, err := resolveIPv4Only(host)
	if err != nil {
		return 0, err
	}
	destAddr := binary.LittleEndian.Uint32(ip)

	handle, _, callErr := procIcmpCreateFileP.Call()
	if handle == 0 || handle == ^uintptr(0) {
		return 0, fmt.Errorf("IcmpCreateFile failed: %v", callErr)
	}
	defer procIcmpCloseP.Call(handle)

	payload := []byte("valtis-probe-icmp-v2")
	replyBuf := make([]byte, int(unsafe.Sizeof(icmpEchoReplyWin{}))+len(payload)+64)
	timeoutMs := uint32(timeout.Milliseconds())
	if timeoutMs < 100 {
		timeoutMs = 100
	}

	start := time.Now()
	r1, _, sendErr := procIcmpSendEchoP.Call(
		handle,
		uintptr(destAddr),
		uintptr(unsafe.Pointer(&payload[0])),
		uintptr(len(payload)),
		0,
		uintptr(unsafe.Pointer(&replyBuf[0])),
		uintptr(len(replyBuf)),
		uintptr(timeoutMs),
	)
	elapsedMs := int(time.Since(start).Milliseconds())
	runtime.KeepAlive(payload)
	runtime.KeepAlive(replyBuf)

	if r1 == 0 {
		return 0, fmt.Errorf("IcmpSendEcho failed: %v", sendErr)
	}
	reply := (*icmpEchoReplyWin)(unsafe.Pointer(&replyBuf[0]))
	if reply.Status != 0 {
		return 0, fmt.Errorf("icmp status=%d", reply.Status)
	}
	if reply.RoundTripTime > 0 {
		return int(reply.RoundTripTime), nil
	}
	if elapsedMs < 1 {
		elapsedMs = 1
	}
	return elapsedMs, nil
}

func resolveIPv4Only(host string) (net.IP, error) {
	h := strings.TrimSpace(host)
	if parsed, _, err := net.SplitHostPort(h); err == nil {
		h = parsed
	}
	if ip := net.ParseIP(h); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
		return nil, errors.New("ipv4 address required for IcmpSendEcho")
	}
	ips, err := net.LookupIP(h)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
	}
	return nil, fmt.Errorf("no IPv4 record for %s", h)
}

func isAccessDeniedErr(err error) bool {
	if err == nil {
		return false
	}
	l := strings.ToLower(err.Error())
	return strings.Contains(l, "access is denied") ||
		strings.Contains(l, "permission denied") ||
		strings.Contains(l, "operation not permitted") ||
		strings.Contains(l, "icmpsendecho failed")
}
