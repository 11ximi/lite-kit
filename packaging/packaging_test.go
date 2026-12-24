package packaging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/11ximi/lite-kit/setup"
)

func TestLoadMetadataAndChangelog(t *testing.T) {
	root := t.TempDir()
	mygoJSON := `{
  "name": "LiteWsl",
  "slug": "lite-wsl",
  "identifier": "io.lite-wsl.desktop",
  "version": "0.5.0",
  "windows": { "displayName": "Lite WSL", "installDirName": "LiteWsl" }
}`
	changelog := `# Changelog

## [Unreleased]

## [0.5.0] - 2026-12-24
### Added
- Shared lite-kit foundation.
`
	if err := os.WriteFile(filepath.Join(root, "mygo.json"), []byte(mygoJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte(changelog), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadMetadata(root, func(k string) string {
		if k == "GITHUB_REF_TYPE" {
			return "tag"
		}
		if k == "GITHUB_REF_NAME" {
			return "v0.5.0"
		}
		return ""
	}, MetadataOptions{RequireChangelog: true})
	if err != nil {
		t.Fatalf("LoadMetadata failed: %v", err)
	}
	if cfg.DisplayName() != "Lite WSL" || cfg.InstallDirName() != "LiteWsl" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	notes, err := ReleaseNotes(filepath.Join(root, "CHANGELOG.md"), "0.5.0")
	if err != nil || !strings.Contains(notes, "Shared lite-kit foundation.") {
		t.Fatalf("unexpected notes: %q, err=%v", notes, err)
	}
}

func TestWindowsInstallerScriptAndCollect(t *testing.T) {
	root := t.TempDir()
	cfg := Config{
		Name:       "LiteWsl",
		Slug:       "lite-wsl",
		Identifier: "io.lite-wsl.desktop",
		Version:    "0.5.0",
	}
	cfg.Windows.DisplayName = "Lite WSL"
	cfg.Windows.InstallDirName = "LiteWsl"

	buildDir := filepath.Join(root, "dist", "windows-amd64")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "LiteWsl.exe"), []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, WindowsInstallerName(cfg, "amd64")), []byte("installer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := setup.WriteManifest(buildDir, []string{"LiteWsl.exe"}); err != nil {
		t.Fatal(err)
	}

	entries, err := InstallerEntries(buildDir, "LiteWsl.exe")
	if err != nil || len(entries) != 1 {
		t.Fatalf("InstallerEntries = %v, %v", entries, err)
	}
	script := WindowsInstallerScript(cfg, `C:\out\setup.exe`, entries)
	if !strings.Contains(script, `LiteWsl.exe" --setup`) || !strings.Contains(script, `io.lite-wsl.desktop`) {
		t.Fatalf("unexpected NSIS script:\n%s", script)
	}

	names, err := Collect(root, cfg, "windows/amd64")
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("expected installer + portable zip, got %v", names)
	}
	sums, err := os.ReadFile(filepath.Join(root, "dist", "release", "SHA256SUMS-windows-amd64.txt"))
	if err != nil || !strings.Contains(string(sums), "lite-wsl-setup-0.5.0-amd64.exe") {
		t.Fatalf("unexpected checksums: %q, %v", string(sums), err)
	}
}
