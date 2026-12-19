//go:build !windows

package winplatform

import "errors"

const WindowsServiceName = "ValtisNext"

type ServiceConfig struct {
	Name        string
	DisplayName string
	Description string
	ExePath     string
}

func DefaultServiceConfig() ServiceConfig { return ServiceConfig{Name: WindowsServiceName} }
func InstallWindowsService(_ ServiceConfig) error {
	return errors.New("windows service installation is only supported on Windows")
}
func UninstallWindowsService(_ string) error {
	return errors.New("windows service removal is only supported on Windows")
}
func InstallAndStartWindowsService(_ ServiceConfig) error {
	return errors.New("windows service installation is only supported on Windows")
}
func StopAndUninstallWindowsService(_ string) error {
	return errors.New("windows service removal is only supported on Windows")
}
func TriggerElevatedServiceInstall() error {
	return errors.New("windows service installation is only supported on Windows")
}
func IsRunningAsWindowsService() bool { return false }
func RunWindowsService() error {
	return errors.New("windows service execution is only supported on Windows")
}
