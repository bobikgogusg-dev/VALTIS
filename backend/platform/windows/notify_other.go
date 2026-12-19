//go:build !windows

package winplatform

// ShowNativeNotification is a no-op stub on non-Windows targets.
func ShowNativeNotification(title, body string) error {
	return nil
}
