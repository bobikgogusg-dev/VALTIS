//go:build !windows && !linux && !darwin

package automation

type noopStartupRegistrar struct {
	enabled map[string]string
}

func defaultStartupRegistrar() StartupRegistrar {
	return &noopStartupRegistrar{enabled: make(map[string]string)}
}

func (n *noopStartupRegistrar) Enable(appName, command string) error {
	n.enabled[appName] = command
	return nil
}

func (n *noopStartupRegistrar) Disable(appName string) error {
	delete(n.enabled, appName)
	return nil
}

func (n *noopStartupRegistrar) IsEnabled(appName string) bool {
	_, ok := n.enabled[appName]
	return ok
}
