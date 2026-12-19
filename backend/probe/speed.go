package probe

import (
	"context"
	"strings"
	"time"
)

const (
	DefaultSpeedTestURL     = "https://speed.cloudflare.com/__down?bytes=102400"
	DefaultSpeedTestTimeout = 5 * time.Second
)

// RunSpeedTest performs an explicit on-demand 100 KB download test (never invoked automatically).
func RunSpeedTest(
	ctx context.Context,
	sizeKB int,
	endpoint string,
	timeout time.Duration,
	hook func(context.Context, string, int64) (int, int64, error),
) LayerResult {
	if sizeKB <= 0 {
		sizeKB = DefaultDataProbeKB
	}
	if sizeKB > MaxDataProbeKB {
		sizeKB = MaxDataProbeKB
	}
	urlStr := strings.TrimSpace(endpoint)
	if urlStr == "" {
		urlStr = DefaultSpeedTestURL
	}
	if timeout <= 0 {
		timeout = DefaultSpeedTestTimeout
	}
	return RunDataLayer(ctx, urlStr, sizeKB, timeout, hook)
}
