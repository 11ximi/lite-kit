// Package setup implements a pure-Go Windows installer and uninstaller engine
// decoupled from UI frameworks so every flow can be unit-tested on any OS.
package setup

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/11ximi/lite-kit/platform"
)

// DefaultUninstallExeName is the visible uninstaller binary placed in the install directory.
const DefaultUninstallExeName = "Uninstall.exe"

// Config parameterizes the setup engine for a specific lite-* application.
type Config struct {
	AppExeName          string   // e.g. "LiteMusic.exe" or "LiteWsl.exe"
	UninstallExeName    string   // defaults to "Uninstall.exe"
	DisplayName         string   // e.g. "Lite Music" or "Lite WSL"
	InstallDirName      string   // e.g. "LiteMusic" or "LiteWsl"
	Identifier          string   // e.g. "io.lite-music.desktop"
	Publisher           string   // defaults to DisplayName
	Version             string   // defaults to "0.0.0"
	IconFileName        string   // optional .ico in install dir; defaults to AppExeName
	LegacyExeNames      []string // old exe names checked for running processes and cleaned up
	LegacyFiles         []string // extra stale files/shortcuts inside install dir to remove
	LegacyUninstallIDs  []string // old Uninstall subkey names under HKCU\...\Uninstall
	LegacyRegistryKeys  []string // old extra HKCU registry keys (e.g. Software\LiteWSL)
	LegacyShortcutNames []string // old shortcut filenames in Desktop / Start Menu (e.g. "Lite.lnk")
	StartMenuSubdir     bool     // if true, also clean up legacy Programs\<DisplayName>\* shortcuts
	DefaultManifest     []string // fallback entries when .mygo-files is missing
	AutoStartSilentFlag string   // defaults to platform.DefaultSilentFlag ("--minimized")
}

func (c Config) normalized() Config {
	if strings.TrimSpace(c.UninstallExeName) == "" {
		c.UninstallExeName = DefaultUninstallExeName
	}
	if strings.TrimSpace(c.Publisher) == "" {
		c.Publisher = c.DisplayName
	}
	if strings.TrimSpace(c.Version) == "" {
		c.Version = "0.0.0"
	}
	if strings.TrimSpace(c.AutoStartSilentFlag) == "" {
		c.AutoStartSilentFlag = platform.DefaultSilentFlag
	}
	return c
}

// UninstallKey returns the primary HKCU Uninstall registry key path.
func (c Config) UninstallKey() string {
	return `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + c.Identifier
}

// LegacyUninstallKeys returns full HKCU Uninstall key paths for LegacyUninstallIDs.
func (c Config) LegacyUninstallKeys() []string {
	out := make([]string, 0, len(c.LegacyUninstallIDs))
	for _, id := range c.LegacyUninstallIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			out = append(out, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+id)
		}
	}
	return out
}

// DefaultUserDataDirs returns standard per-user config and cache directories for DisplayName.
func DefaultUserDataDirs(displayName string) []string {
	var dirs []string
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		dirs = append(dirs, filepath.Join(base, displayName))
	}
	if base, err := os.UserCacheDir(); err == nil && base != "" {
		dirs = append(dirs, filepath.Join(base, displayName))
	}
	return dirs
}
