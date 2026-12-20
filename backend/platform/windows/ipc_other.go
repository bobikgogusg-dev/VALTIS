//go:build !windows

package winplatform

import (
	"errors"
	"net"
	"time"
)

func listenPipe(_, _ string) (net.Listener, error) {
	return nil, errors.New("windows named pipe IPC is only supported on Windows")
}

func dialPipe(_ string, _ time.Duration) (net.Conn, error) {
	return nil, errors.New("windows named pipe IPC is only supported on Windows")
}

func verifyPipeClient(_ net.Conn) error { return nil }
