//go:build windows

package winplatform

import (
	"net"
	"time"

	"github.com/Microsoft/go-winio"
)

func listenPipe(pipePath, sddl string) (net.Listener, error) {
	cfg := &winio.PipeConfig{
		SecurityDescriptor: sddl,
		MessageMode:        false,
		InputBufferSize:    262144,
		OutputBufferSize:   65536,
	}
	return winio.ListenPipe(pipePath, cfg)
}

func dialPipe(pipePath string, timeout time.Duration) (net.Conn, error) {
	return winio.DialPipe(pipePath, &timeout)
}
