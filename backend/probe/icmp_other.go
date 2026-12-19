//go:build !windows

package probe

import (
	"errors"
	"time"
)

func rawICMPEcho(_ string, _ time.Duration) (int, bool, string, error) {
	return 0, true, "access_denied", errors.New("skipped (no raw socket privileges)")
}
