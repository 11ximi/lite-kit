package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type fakeSystem struct {
	defaultDir       string
	existingDir      string
	running          []RunningProcess
	registryInfo     *RegistryInfo
	registryRemoved  bool
	shortcuts        map[string]string
	legacyShortcuts  []string
	userDataDirs     []string
	autoStartEnabled bool
	autoStartSilent  bool
	autoStartExe     string
	scheduledDeletes []string
	workerStarted    string
	workerArgs       []string
}

func (f *fakeSystem) DefaultInstallDir() string  { return f.defaultDir }
func (f *fakeSystem) ExistingInstallDir() string { return f.existingDir }
func (f *fakeSystem) RunningProcesses(paths []string) ([]RunningProcess, error) {
	return f.running, nil
}
func (f *fakeSystem) InstallRegistry(info RegistryInfo) error {
	cp := info
	f.registryInfo = &cp
	return nil
}
func (f *fakeSystem) RemoveRegistry() error {
	f.registryRemoved = true
	return nil
}
func (f *fakeSystem) ShortcutPath(kind ShortcutKind) (string, error) {
	if kind == ShortcutStartMenu {
		return filepath.Join(f.defaultDir, "start.lnk"), nil
	}
	return filepath.Join(f.defaultDir, "desk.lnk"), nil
}
func (f *fakeSystem) LegacyShortcutPaths() []string { return f.legacyShortcuts }
func (f *fakeSystem) CreateShortcut(lnk, target, workDir, iconPath, description string) error {
	if f.shortcuts == nil {
		f.shortcuts = map[string]string{}
	}
	f.shortcuts[lnk] = target
	return os.WriteFile(lnk, []byte(target), 0o644)
}
func (f *fakeSystem) Launch(exe, dir string, args ...string) error { return nil }
func (f *fakeSystem) CopySelfToTemp(tag string) (string, error) {
	return filepath.Join(f.defaultDir, "worker.exe"), nil
}
func (f *fakeSystem) StartWorker(exe string, args []string) error {
	f.workerStarted = exe
	f.workerArgs = args
	return nil
}
func (f *fakeSystem) WaitProcessExit(pid int, timeout time.Duration) {}
func (f *fakeSystem) ScheduleDelete(path string) error {
	f.scheduledDeletes = append(f.scheduledDeletes, path)
	return nil
}
func (f *fakeSystem) UserDataDirs() []string      { return f.userDataDirs }
func (f *fakeSystem) ReadAutoStart() (bool, bool) { return f.autoStartEnabled, f.autoStartSilent }
func (f *fakeSystem) SetAutoStart(exe string, enabled, silent bool) error {
	f.autoStartExe = exe
	f.autoStartEnabled = enabled
	f.autoStartSilent = silent
	return nil
}

func TestParseAndUninstallerName(t *testing.T) {
	opts, ok, err := Parse([]string{"--setup", "--dir", `D:\Apps\LiteWsl`, "--silent", "--autostart", "--autostart-silent"})
	if err != nil || !ok {
		t.Fatalf("Parse failed: ok=%v err=%v", ok, err)
	}
	if opts.Mode != ModeInstall || !opts.Silent || opts.Desktop || !opts.StartMenu || !opts.AutoStart || !opts.AutoStartSilent {
		t.Fatalf("unexpected opts: %+v", opts)
	}
	if !IsUninstallerName(`C:\Users\me\AppData\Local\Programs\LiteMusic\Uninstall.exe`) {
		t.Fatal("expected Uninstall.exe detection")
	}
	if IsUninstallerName(`C:\App\LiteMusic.exe`) {
		t.Fatal("main exe should not match Uninstall.exe")
	}
}

func TestValidateAndResolveInstallDir(t *testing.T) {
	for _, bad := range []string{"", "relative/dir", "/", `C:\`, `D:`, `\\server\share`} {
		if _, err := ValidateInstallDir(bad); err == nil {
			t.Fatalf("ValidateInstallDir(%q) should fail", bad)
		}
	}
	if got, err := ResolveInstallDir(`D:\`, "LiteWsl"); err != nil || got != `D:\LiteWsl` {
		t.Fatalf("ResolveInstallDir(D:\\) = %q, %v", got, err)
	}
	if got, err := ValidateInstallDir(`D:/Apps/LiteWsl/`); err != nil || got != `D:\Apps\LiteWsl` {
		t.Fatalf("ValidateInstallDir(D:/Apps/LiteWsl/) = %q, %v", got, err)
	}
}

func TestInstallUpgradeAndUninstall(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "payload")
	dst := filepath.Join(root, "installed")
	userData := filepath.Join(root, "userdata")
	if err := os.MkdirAll(filepath.Join(src, "licenses"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "LiteApp.exe"), []byte("binary-v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "licenses", "LICENSE.txt"), []byte("GPL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(src, []string{"LiteApp.exe", "licenses"}); err != nil {
		t.Fatal(err)
	}
	// Seed a legacy file that upgrade must remove.
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "old-app.exe"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	sys := &fakeSystem{
		defaultDir:   filepath.Join(root, "default"),
		userDataDirs: []string{userData},
	}
	eng := New(Config{
		AppExeName:     "LiteApp.exe",
		DisplayName:    "Lite App",
		InstallDirName: "LiteApp",
		Identifier:     "io.lite-app.desktop",
		Version:        "1.2.3",
		LegacyExeNames: []string{"old-app.exe"},
	}, sys)

	err := eng.Install(context.Background(), Options{
		Mode:            ModeInstall,
		Source:          src,
		Dir:             dst,
		Desktop:         true,
		StartMenu:       true,
		AutoStart:       true,
		AutoStartSet:    true,
		AutoStartSilent: true,
	}, nil)
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	for _, want := range []string{"LiteApp.exe", "Uninstall.exe", ManifestName, filepath.Join("licenses", "LICENSE.txt")} {
		if _, err := os.Stat(filepath.Join(dst, want)); err != nil {
			t.Fatalf("expected installed file %s: %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "old-app.exe")); !os.IsNotExist(err) {
		t.Fatal("stale legacy exe should have been deleted")
	}
	if sys.registryInfo == nil || sys.registryInfo.Version != "1.2.3" {
		t.Fatalf("unexpected registry info: %+v", sys.registryInfo)
	}
	if !sys.autoStartEnabled || !sys.autoStartSilent {
		t.Fatalf("expected autostart enabled+silent, got %v/%v", sys.autoStartEnabled, sys.autoStartSilent)
	}

	// Running process blocks install.
	sys.running = []RunningProcess{{PID: 999999, Path: filepath.Join(dst, "LiteApp.exe")}}
	var runningErr *ErrProcessesRunning
	if err := eng.Install(context.Background(), Options{Source: src, Dir: dst}, nil); !errors.As(err, &runningErr) {
		t.Fatalf("expected ErrProcessesRunning, got %v", err)
	}
	sys.running = nil

	// Uninstall cleans files, registry, autostart, and user data.
	if err := eng.Uninstall(context.Background(), Options{Dir: dst, RemoveUserData: true}, nil); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("expected install dir removed, err=%v", err)
	}
	if _, err := os.Stat(userData); !os.IsNotExist(err) {
		t.Fatalf("expected userData removed, err=%v", err)
	}
	if !sys.registryRemoved || sys.autoStartEnabled {
		t.Fatal("expected registry removed and autostart disabled")
	}
}

// The manifest feeds MyGo's updater, which removes listed entries that a newer archive
// lacks; installer-created files must stay out of it on fresh install and upgrade.
func TestInstallManifestListsOnlyPayloadEntries(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "payload")
	dst := filepath.Join(root, "installed")
	if err := os.MkdirAll(filepath.Join(src, "licenses"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "LiteApp.exe"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "licenses", "LICENSE.txt"), []byte("license"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(src, []string{"LiteApp.exe", "licenses"}); err != nil {
		t.Fatal(err)
	}
	eng := New(Config{
		AppExeName:     "LiteApp.exe",
		DisplayName:    "Lite App",
		InstallDirName: "LiteApp",
		Identifier:     "io.lite-app.desktop",
		Version:        "1.0.0",
	}, &fakeSystem{defaultDir: filepath.Join(root, "default")})
	install := func() {
		t.Helper()
		if err := eng.Install(context.Background(), Options{Mode: ModeInstall, Source: src, Dir: dst}, nil); err != nil {
			t.Fatalf("Install: %v", err)
		}
	}
	assertManifest := func(when string) {
		t.Helper()
		got, err := ReadManifest(dst)
		if err != nil {
			t.Fatalf("%s: ReadManifest: %v", when, err)
		}
		if !slices.Equal(got, []string{"LiteApp.exe", "licenses"}) {
			t.Fatalf("%s manifest = %v, want only payload entries", when, got)
		}
		if _, err := os.Stat(filepath.Join(dst, DefaultUninstallExeName)); err != nil {
			t.Fatalf("%s: uninstaller missing: %v", when, err)
		}
	}
	install()
	assertManifest("fresh install")
	// Older lite-kit manifests listed the installer's uninstaller and the manifest itself.
	if err := WriteManifest(dst, []string{"LiteApp.exe", "licenses", DefaultUninstallExeName, ManifestName}); err != nil {
		t.Fatal(err)
	}
	install()
	assertManifest("upgrade from legacy manifest")
}

func TestManifestRejectsTraversal(t *testing.T) {
	for _, bad := range []string{"../evil.exe", "/etc/passwd", `C:\Windows\foo`} {
		if _, err := ParseManifest([]byte(bad + "\n")); err == nil {
			t.Fatalf("expected traversal %q to be rejected", bad)
		}
	}
	entries, err := ParseManifest([]byte("LiteApp.exe\nlicenses/LICENSE\nliteapp.exe\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(entries, []string{"LiteApp.exe", "licenses/LICENSE"}) {
		t.Fatalf("unexpected manifest entries: %v", entries)
	}
}
