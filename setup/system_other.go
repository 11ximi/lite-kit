//go:build !windows

package setup

import (
	"os"
	"path/filepath"
	"time"

	"github.com/11ximi/lite-kit/platform"
)

type stubSystem struct {
	cfg Config
}

func defaultSystem(cfg Config) System { return stubSystem{cfg: cfg} }

func (s stubSystem) DefaultInstallDir() string {
	return filepath.Join(os.TempDir(), s.cfg.InstallDirName)
}
func (s stubSystem) ExistingInstallDir() string { return "" }
func (s stubSystem) RunningProcesses([]string) ([]RunningProcess, error) {
	return nil, platform.ErrUnsupportedPlatform
}
func (s stubSystem) InstallRegistry(RegistryInfo) error { return platform.ErrUnsupportedPlatform }
func (s stubSystem) RemoveRegistry() error              { return platform.ErrUnsupportedPlatform }
func (s stubSystem) ShortcutPath(kind ShortcutKind) (string, error) {
	name := s.cfg.DisplayName + ".lnk"
	if kind == ShortcutStartMenu {
		name = filepath.Join("Programs", name)
	}
	return filepath.Join(os.TempDir(), name), nil
}
func (s stubSystem) LegacyShortcutPaths() []string { return nil }
func (s stubSystem) CreateShortcut(string, string, string, string, string) error {
	return platform.ErrUnsupportedPlatform
}
func (s stubSystem) Launch(string, string, ...string) error { return platform.ErrUnsupportedPlatform }
func (s stubSystem) CopySelfToTemp(string) (string, error) {
	return "", platform.ErrUnsupportedPlatform
}
func (s stubSystem) StartWorker(string, []string) error { return platform.ErrUnsupportedPlatform }
func (s stubSystem) WaitProcessExit(int, time.Duration) {}
func (s stubSystem) ScheduleDelete(string) error        { return platform.ErrUnsupportedPlatform }
func (s stubSystem) UserDataDirs() []string             { return DefaultUserDataDirs(s.cfg.DisplayName) }
func (s stubSystem) ReadAutoStart() (bool, bool)        { return false, false }
func (s stubSystem) SetAutoStart(string, bool, bool) error {
	return platform.ErrUnsupportedPlatform
}
