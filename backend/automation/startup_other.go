//go:build !windows && !linux && !darwin

package automation

import (
	"errors"
	"sync"
)

type noopStartupRegistrar struct {
	mu      sync.Mutex
	enabled map[string]string
}

func defaultStartupRegistrar() StartupRegistrar {
	return &noopStartupRegistrar{enabled: make(map[string]string)}
}

func (n *noopStartupRegistrar) Enable(appName, command string) error {
	return errors.New("automation: OS startup registration is not supported on this platform")
}

func (n *noopStartupRegistrar) Disable(appName string) error {
	n.mu.Lock()
	delete(n.enabled, appName)
	n.mu.Unlock()
	return nil
}

func (n *noopStartupRegistrar) IsEnabled(appName string) bool {
	n.mu.Lock()
	_, ok := n.enabled[appName]
	n.mu.Unlock()
	return ok
}
