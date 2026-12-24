//go:build windows

package platform

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// ReadAutoStart reads the current user's Run registry value and reports whether
// autostart is enabled and whether it carries silentFlag (default "--minimized").
func ReadAutoStart(valueName, silentFlag string) (enabled, silent bool) {
	valueName = strings.TrimSpace(valueName)
	if valueName == "" {
		return false, false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, AutoStartRunKey, registry.QUERY_VALUE)
	if err != nil {
		return false, false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(valueName)
	if err != nil || strings.TrimSpace(v) == "" {
		return false, false
	}
	return true, ParseAutoStartSilent(v, silentFlag)
}

// SetAutoStart creates or removes the current user's Run registry entry.
func SetAutoStart(valueName, exePath string, enabled bool, extraArgs ...string) error {
	valueName = strings.TrimSpace(valueName)
	if valueName == "" {
		return errors.New("empty auto-start registry value name")
	}
	if !enabled {
		k, err := registry.OpenKey(registry.CURRENT_USER, AutoStartRunKey, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer k.Close()
		if err := k.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	cmd, err := FormatAutoStartCommand(exePath, extraArgs...)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, AutoStartRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(valueName, cmd)
}
