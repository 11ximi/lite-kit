package platform

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
)

// AutoStartRunKey is the current-user Windows Run registry key.
const AutoStartRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// DefaultSilentFlag is the standard CLI flag used for minimized tray autostart.
const DefaultSilentFlag = "--minimized"

// ErrUnsupportedPlatform is returned when an OS-specific action is called on an unsupported OS.
var ErrUnsupportedPlatform = errors.New("operation is only supported on Windows")

// AutoStartSupported reports whether OS autostart management is supported on the current OS.
func AutoStartSupported() bool {
	return runtime.GOOS == "windows"
}

// FormatAutoStartCommand formats a Windows Run registry command line with a
// quoted executable path and optional extra flags.
func FormatAutoStartCommand(exePath string, extraArgs ...string) (string, error) {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return "", errors.New("empty executable path for auto-start")
	}
	cmd := `"` + cleanWindowsOrHostPath(exePath) + `"`
	for _, arg := range extraArgs {
		arg = strings.TrimSpace(arg)
		if arg == "" {
			continue
		}
		cmd += " " + arg
	}
	return cmd, nil
}

// ParseAutoStartSilent reports whether a Windows Run command value includes the
// given silent-startup flag as a distinct token (case-insensitive).
func ParseAutoStartSilent(cmd, silentFlag string) bool {
	return HasSilentFlag(strings.Fields(cmd), silentFlag)
}

// HasSilentFlag reports whether args contains silentFlag (case-insensitive).
// When silentFlag is empty, DefaultSilentFlag ("--minimized") is checked.
func HasSilentFlag(args []string, silentFlag string) bool {
	silentFlag = strings.TrimSpace(silentFlag)
	if silentFlag == "" {
		silentFlag = DefaultSilentFlag
	}
	for _, arg := range args {
		if strings.EqualFold(strings.TrimSpace(arg), silentFlag) {
			return true
		}
	}
	return false
}

// HasMinimizedFlag reports whether args contains DefaultSilentFlag ("--minimized").
func HasMinimizedFlag(args []string) bool {
	return HasSilentFlag(args, DefaultSilentFlag)
}

func cleanWindowsOrHostPath(p string) string {
	if len(p) >= 2 && p[1] == ':' {
		norm := strings.ReplaceAll(p, "/", `\`)
		for strings.Contains(norm, `\\`) {
			norm = strings.ReplaceAll(norm, `\\`, `\`)
		}
		if len(norm) > 3 {
			norm = strings.TrimRight(norm, `\`)
		}
		return norm
	}
	return filepath.Clean(p)
}
