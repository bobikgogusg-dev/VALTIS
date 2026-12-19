//go:build windows

package ping

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modIphlpapiPing      = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile   = modIphlpapiPing.NewProc("IcmpCreateFile")
	procIcmpCloseHandle  = modIphlpapiPing.NewProc("IcmpCloseHandle")
	procIcmpSendEcho     = modIphlpapiPing.NewProc("IcmpSendEcho")
)

type icmpEchoReply struct {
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

// probeICMP sends a real Windows ICMP echo request via IcmpSendEcho (elevation-free on Windows).
func probeICMP(host string, timeout time.Duration) (float64, error) {
	ip, err := resolveIPv4Host(host)
	if err != nil {
		return 0, err
	}
	// IcmpSendEcho expects IPv4 in network byte order stored in a little-endian uint32.
	destAddr := binary.LittleEndian.Uint32(ip)

	handle, _, callErr := procIcmpCreateFile.Call()
	if handle == 0 || handle == ^uintptr(0) {
		return 0, fmt.Errorf("icmp: IcmpCreateFile failed: %v", callErr)
	}
	defer procIcmpCloseHandle.Call(handle)

	payload := []byte("valtis-icmp-probe-v1")
	replyBuf := make([]byte, int(unsafe.Sizeof(icmpEchoReply{}))+len(payload)+64)
	timeoutMs := uint32(timeout.Milliseconds())
	if timeoutMs < 100 {
		timeoutMs = 100
	}

	start := time.Now()
	r1, _, sendErr := procIcmpSendEcho.Call(
		handle,
		uintptr(destAddr),
		uintptr(unsafe.Pointer(&payload[0])),
		uintptr(len(payload)),
		0,
		uintptr(unsafe.Pointer(&replyBuf[0])),
		uintptr(len(replyBuf)),
		uintptr(timeoutMs),
	)
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	runtime.KeepAlive(payload)
	runtime.KeepAlive(replyBuf)

	if r1 == 0 {
		return 0, fmt.Errorf("icmp: IcmpSendEcho failed for %s: %v", host, sendErr)
	}
	reply := (*icmpEchoReply)(unsafe.Pointer(&replyBuf[0]))
	if reply.Status != 0 {
		return 0, fmt.Errorf("icmp: echo reply status=%d for %s", reply.Status, host)
	}
	if reply.RoundTripTime > 0 {
		return float64(reply.RoundTripTime), nil
	}
	if elapsedMs < 0.1 {
		elapsedMs = 0.1
	}
	return elapsedMs, nil
}

func resolveIPv4Host(host string) (net.IP, error) {
	h := host
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		h = parsedHost
	}
	if ip := net.ParseIP(h); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
		return nil, errors.New("icmp: ipv6 echo requires IPv4 address")
	}
	ips, err := net.LookupIP(h)
	if err != nil {
		return nil, fmt.Errorf("icmp: resolve %s: %w", h, err)
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
	}
	return nil, fmt.Errorf("icmp: no IPv4 address for %s", h)
}
