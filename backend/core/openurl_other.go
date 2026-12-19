//go:build !windows

package core

import (
	"os/exec"
	"runtime"
)

func openExternalOS(cleanURL string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", cleanURL).Start()
	}
	return exec.Command("xdg-open", cleanURL).Start()
}
