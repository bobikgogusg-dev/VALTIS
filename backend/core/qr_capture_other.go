//go:build !windows

package core

import (
	"errors"
	"image"
)

func captureDesktopScreen() (image.Image, error) {
	return nil, errors.New("screen QR capture is supported on Windows; upload a QR image instead")
}
