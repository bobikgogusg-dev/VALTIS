//go:build windows

package automation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const windowsRunKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

type regStore interface {
	SetString(appName, command string) error
	Delete(appName string) error
	HasString(appName string) bool
}

type hkcuRunStore struct{}

func (hkcuRunStore) SetString(appName, command string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, windowsRunKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(appName, command)
}

func (hkcuRunStore) Delete(appName string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, windowsRunKeyPath, registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	err = k.DeleteValue(appName)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func (hkcuRunStore) HasString(appName string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, windowsRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(appName)
	return err == nil && strings.TrimSpace(v) != ""
}

type windowsRegistryStartup struct {
	store      regStore
	startupDir string
}

func defaultStartupRegistrar() StartupRegistrar {
	appData := os.Getenv("APPDATA")
	dir := ""
	if appData != "" {
		dir = filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	}
	return &windowsRegistryStartup{store: hkcuRunStore{}, startupDir: dir}
}

func (w *windowsRegistryStartup) cmdFilePath(appName string) string {
	if w.startupDir == "" {
		return ""
	}
	return filepath.Join(w.startupDir, appName+".cmd")
}

// Enable registers appName in HKCU\...\Run; if host EDR blocks HKCU Run, falls back to user Startup folder.
func (w *windowsRegistryStartup) Enable(appName, command string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("automation: empty executable command for Windows startup")
	}
	if err := w.store.SetString(appName, command); err == nil {
		return nil
	}
	// Fallback to user Startup folder when EDR restricts HKCU\...\Run writes
	if p := w.cmdFilePath(appName); p != "" {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		script := fmt.Sprintf("@echo off\r\nstart \"\" %s\r\n", command)
		return os.WriteFile(p, []byte(script), 0o600)
	}
	return errors.New("automation: unable to register Windows startup")
}

func (w *windowsRegistryStartup) Disable(appName string) error {
	_ = w.store.Delete(appName)
	if p := w.cmdFilePath(appName); p != "" {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (w *windowsRegistryStartup) IsEnabled(appName string) bool {
	if w.store.HasString(appName) {
		return true
	}
	if p := w.cmdFilePath(appName); p != "" {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
