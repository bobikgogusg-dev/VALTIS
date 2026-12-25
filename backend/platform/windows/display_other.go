//go:build !windows

package winplatform

// GetPrimaryWorkAreaDIP returns a safe default work area on non-Windows hosts.
func GetPrimaryWorkAreaDIP() (int, int) {
	return 1280, 720
}

// ComputeClampedWindowSize clamps target dimensions to safe work-area bounds.
func ComputeClampedWindowSize(targetW, targetH, minW, minH int) (w, h, effMinW, effMinH int) {
	if targetW < minW {
		minW = targetW
	}
	if targetH < minH {
		minH = targetH
	}
	return targetW, targetH, minW, minH
}
