package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repairFixture(t *testing.T) (*Engine, string, string) {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "LiteApp.exe")
	if err := os.WriteFile(exe, []byte("installed executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "LiteApp.exe\r\nlicenses\r\nUninstall.exe\r\n.mygo-files\r\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	e := New(Config{AppExeName: "LiteApp.exe", InstallDirName: "LiteApp"}, &fakeSystem{existingDir: dir})
	return e, exe, manifest
}

func TestRepairInstallationMigratesLegacyAndRecoversMissingUninstaller(t *testing.T) {
	e, exe, _ := repairFixture(t)
	dir := filepath.Dir(exe)
	if err := os.WriteFile(filepath.Join(dir, "user-notes.txt"), []byte("user data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.RepairInstallation(context.Background(), exe); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil || string(manifest) != "LiteApp.exe\r\nlicenses\r\n" {
		t.Fatalf("manifest = %q, %v", manifest, err)
	}
	uninstaller := filepath.Join(dir, e.Cfg.UninstallExeName)
	got, err := os.ReadFile(uninstaller)
	if err != nil || string(got) != "installed executable" {
		t.Fatalf("restored uninstaller = %q, %v", got, err)
	}
	// Simulate an old updater removing the uninstaller when it replaces the
	// payload. The new app must recover without asking the user to reinstall.
	if err := os.Remove(uninstaller); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("updated executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.RepairInstallation(context.Background(), exe); err != nil {
			t.Fatal(err)
		}
	}
	got, err = os.ReadFile(uninstaller)
	if err != nil || string(got) != "updated executable" {
		t.Fatalf("uninstaller after legacy update = %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(dir, "user-notes.txt"))
	if err != nil || string(got) != "user data" {
		t.Fatalf("user data = %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".lite-uninstaller-") {
			t.Fatalf("temporary file left: %s", entry.Name())
		}
	}
}

func TestRepairInstallationLeavesExistingUninstaller(t *testing.T) {
	e, exe, _ := repairFixture(t)
	path := filepath.Join(filepath.Dir(exe), e.Cfg.UninstallExeName)
	if err := os.WriteFile(path, []byte("existing uninstaller"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.RepairInstallation(context.Background(), exe); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "existing uninstaller" {
		t.Fatalf("existing uninstaller changed: %q, %v", got, err)
	}
}

func TestRepairInstallationRefusesUnsafeOrUnrelatedTargets(t *testing.T) {
	for _, mode := range []string{"portable", "other-install", "uninstaller-process", "invalid-manifest", "uninstaller-directory", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			e, exe, original := repairFixture(t)
			dir := filepath.Dir(exe)
			ctx := context.Background()
			wantErr := false
			switch mode {
			case "portable":
				e.Sys.(*fakeSystem).existingDir = ""
			case "other-install":
				e.Sys.(*fakeSystem).existingDir = t.TempDir()
			case "uninstaller-process":
				exe = filepath.Join(dir, e.Cfg.UninstallExeName)
			case "invalid-manifest":
				original = "LiteApp.exe\n../user-data\nUninstall.exe\n"
				if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(original), 0o644); err != nil {
					t.Fatal(err)
				}
				wantErr = true
			case "uninstaller-directory":
				if err := os.Mkdir(filepath.Join(dir, e.Cfg.UninstallExeName), 0o755); err != nil {
					t.Fatal(err)
				}
				wantErr = true
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				wantErr = true
			}
			err := e.RepairInstallation(ctx, exe)
			if (err != nil) != wantErr {
				t.Fatalf("RepairInstallation = %v, want error %v", err, wantErr)
			}
			if mode == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("want context.Canceled, got %v", err)
			}
			got, readErr := os.ReadFile(filepath.Join(dir, ManifestName))
			if readErr != nil || string(got) != original {
				t.Fatalf("manifest changed: %q, %v", got, readErr)
			}
			if mode != "uninstaller-directory" {
				if _, err := os.Lstat(filepath.Join(dir, e.Cfg.UninstallExeName)); !os.IsNotExist(err) {
					t.Fatalf("uninstaller unexpectedly created: %v", err)
				}
			}
		})
	}
}

func TestRepairInstallationWithoutManifestDoesNotInventFileList(t *testing.T) {
	e, exe, _ := repairFixture(t)
	manifest := filepath.Join(filepath.Dir(exe), ManifestName)
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if err := e.RepairInstallation(context.Background(), exe); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(manifest); !os.IsNotExist(err) {
		t.Fatalf("invented manifest for pre-manifest installation: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(filepath.Dir(exe), e.Cfg.UninstallExeName))
	if err != nil || string(got) != "installed executable" {
		t.Fatalf("restored uninstaller = %q, %v", got, err)
	}
}

func TestPublishUninstallerNeverReplacesExistingFile(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "complete.tmp"), filepath.Join(dir, "Uninstall.exe")
	if err := os.WriteFile(src, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("existing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := publishUninstaller(src, dst); err == nil {
		t.Fatal("publication unexpectedly replaced an existing file")
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "existing" {
		t.Fatalf("existing file changed: %q, %v", got, err)
	}
}
