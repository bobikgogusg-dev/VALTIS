//go:build !windows

package ping

import (
	"fmt"
	"net"
	"time"
)

// probeICMP falls back to UDP/TCP reachability on non-Windows hosts without CAP_NET_RAW.
func probeICMP(host string, timeout time.Duration) (float64, error) {
	target := host
	if _, _, err := net.SplitHostPort(host); err != nil {
		target = net.JoinHostPort(host, "443")
	}
	start := time.Now()
	c, err := net.DialTimeout("tcp", target, timeout)
	if err != nil {
		return 0, fmt.Errorf("icmp fallback dial %s: %w", target, err)
	}
	_ = c.Close()
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}
