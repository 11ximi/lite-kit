package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/11ximi/lite-kit/setup"
	"github.com/egoist/mygo"
)

const probeID = "io.lite-kit.update-probe"
const probeExe = "LiteProbe.exe"

// Only RepairInstallation uses this fake OS surface. No real registry entry,
// shortcut, music file, WSL distribution, or application is touched by the probe.
type registeredSystem struct {
	setup.System
	dir string
}

func (s registeredSystem) ExistingInstallDir() string { return s.dir }

type diskSource struct{ root string }

func (s diskSource) Manifest(context.Context, bool) (io.ReadCloser, error) {
	return os.Open(filepath.Join(s.root, "manifest.json"))
}
func (s diskSource) Open(context.Context, string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(s.root, "update.tar.gz"))
}

// Run the actual pinned MyGo signed updater in an isolated installed executable.
// The parent builds a child probe so Install replaces only t.TempDir files.
func TestMyGoUpdateIntegration(t *testing.T) {
	if phase := os.Getenv("LITE_KIT_UPDATE_PROBE"); phase != "" {
		runProbe(t, phase)
		return
	}
	if runtime.GOOS == "darwin" {
		t.Skip("this test exercises the Windows/Linux file swap, not macOS bundles")
	}
	root := t.TempDir()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, "probe-build.exe")
	flags := "-X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageUpdateFeed=probe -X github.com/egoist/mygo.packageUpdateKey=" + base64.StdEncoding.EncodeToString(pub) + " -X github.com/egoist/mygo.packageIdentifier=" + probeID
	cmd := exec.Command("go", "test", "-c", "-tags=mygo_updates", "-ldflags", flags, "-o", binary, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build installed probe: %v\n%s", err, out)
	}
	payload, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	archive := makeArchive(t, payload)
	digest := sha256.Sum256(archive)
	statement := fmt.Sprintf("mygo-update-file-2\napp %s\nkind archive\ntarget %s-%s\nversion 2.0.0\nfrom \nsha256 %x\n", probeID, runtime.GOOS, runtime.GOARCH, digest)
	manifest, err := json.Marshal(map[string]any{
		"version": "2.0.0", "url": "probe-archive", "size": len(archive),
		"signature2": base64.StdEncoding.EncodeToString(ed25519.Sign(private, []byte(statement))),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"protected-update", "legacy-update-then-recovery", "invalid-signature"} {
		t.Run(mode, func(t *testing.T) {
			fixture := t.TempDir()
			dir := filepath.Join(fixture, "installed")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, probeExe), payload)
			write(t, filepath.Join(dir, "Uninstall.exe"), []byte("existing uninstaller"))
			write(t, filepath.Join(dir, ".mygo-files"), []byte(probeExe+"\nUninstall.exe\n.mygo-files\n"))
			write(t, filepath.Join(dir, "user-notes.txt"), []byte("keep user data"))
			write(t, filepath.Join(fixture, "manifest.json"), manifest)
			archiveData := archive
			if mode == "invalid-signature" {
				archiveData = bytes.Clone(archive)
				archiveData[len(archiveData)/2] ^= 1
			}
			write(t, filepath.Join(fixture, "update.tar.gz"), archiveData)
			run := func(phase string) {
				t.Helper()
				cmd := exec.Command(filepath.Join(dir, probeExe), "-test.run=^TestMyGoUpdateIntegration$", "-test.v")
				cmd.Env = append(os.Environ(), "LITE_KIT_UPDATE_PROBE="+phase, "LITE_KIT_PROBE_ROOT="+fixture)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s: %v\n%s", phase, err, out)
				}
			}
			run(mode)
			if mode == "legacy-update-then-recovery" {
				if _, err := os.Stat(filepath.Join(dir, "Uninstall.exe")); !os.IsNotExist(err) {
					t.Fatalf("old updater did not reproduce missing uninstaller: %v", err)
				}
				run("recover")
			}
			if mode == "protected-update" {
				got, err := os.ReadFile(filepath.Join(dir, "Uninstall.exe"))
				if err != nil || string(got) != "existing uninstaller" {
					t.Fatalf("uninstaller was replaced: %q %v", got, err)
				}
				if _, err := os.Stat(filepath.Join(dir, ".mygo-previous", "Uninstall.exe")); !os.IsNotExist(err) {
					t.Fatalf("uninstaller moved into rollback backup: %v", err)
				}
			}
			if mode == "invalid-signature" {
				if _, err := os.Stat(filepath.Join(dir, ".mygo-previous")); !os.IsNotExist(err) {
					t.Fatalf("invalid archive changed the installed payload: %v", err)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "Uninstall.exe")); err != nil {
				t.Fatalf("uninstaller missing after %s: %v", mode, err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "user-notes.txt"))
			if err != nil || string(got) != "keep user data" {
				t.Fatalf("user data changed: %q %v", got, err)
			}
			got, err = os.ReadFile(filepath.Join(dir, ".mygo-files"))
			if err != nil || strings.Contains(string(got), "Uninstall.exe") {
				t.Fatalf("bad manifest after %s: %q %v", mode, got, err)
			}
		})
	}
}

func runProbe(t *testing.T, phase string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(exe)
	root := os.Getenv("LITE_KIT_PROBE_ROOT")
	mygo.App.SetPath(mygo.PathUserData, filepath.Join(root, "userdata"))
	mygo.App.SetVersion("1.0.0")
	mygo.Updater.SetSource(diskSource{root})
	engine := setup.New(setup.Config{AppExeName: probeExe, InstallDirName: "Probe"}, registeredSystem{dir: dir})
	if phase != "legacy-update-then-recovery" {
		if err := engine.RepairInstallation(context.Background(), exe); err != nil {
			t.Fatal(err)
		}
	}
	if phase == "recover" {
		return
	}
	candidate, err := mygo.Updater.Check(context.Background())
	if err != nil || candidate == nil {
		t.Fatalf("official Check: %v, candidate=%v", err, candidate)
	}
	err = candidate.Install(context.Background(), nil)
	if phase == "invalid-signature" {
		if err == nil || !strings.Contains(err.Error(), "not signed") {
			t.Fatalf("invalid signature was not rejected: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("official Install: %v", err)
	}
	if phase == "protected-update" {
		if err := engine.RepairInstallation(context.Background(), exe); err != nil {
			t.Fatal(err)
		}
	}
}

func makeArchive(t *testing.T, payload []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, file := range []struct {
		name string
		data []byte
	}{
		{probeExe, payload},
		{".mygo-files", []byte(probeExe + "\n")},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: file.name, Mode: 0o755, Size: int64(len(file.data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
}
