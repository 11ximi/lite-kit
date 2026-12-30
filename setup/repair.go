package setup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/11ximi/lite-kit/atomicfile"
)

// RepairInstallation migrates an existing registered installation for MyGo updates.
// exe is the application's original executable path, captured before an update can
// rename the running binary. Portable copies and other installations are left alone.
// The app calls this on a worker before checking/installing updates and again after
// installing, because an older updater may already have removed the uninstaller.
func (e *Engine) RepairInstallation(ctx context.Context, exe string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	registered := strings.TrimSpace(e.Sys.ExistingInstallDir())
	if registered == "" || !strings.EqualFold(filepath.Base(exe), e.Cfg.AppExeName) {
		return nil
	}
	dir, err := ValidateInstallDir(registered)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(exe) || !sameFilePath(filepath.Dir(exe), dir) {
		return nil
	}
	info, err := os.Lstat(exe)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("cannot repair installation from non-regular executable %s", exe)
	}

	manifestPath := filepath.Join(dir, ManifestName)
	info, err = os.Lstat(manifestPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var data []byte
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot repair non-regular manifest %s", manifestPath)
		}
		data, err = os.ReadFile(manifestPath)
		if err != nil {
			return err
		}
	}
	// Pre-manifest installations are safe to update without inventing a list:
	// MyGo retains unlisted files and creates its manifest from the next archive.
	// Reject an invalid old manifest before changing any files. Preserve the
	// original bytes of all other entries, including their line endings.
	if _, err := ParseManifest(data); err != nil {
		return err
	}
	var kept strings.Builder
	changed := false
	for line := range strings.Lines(string(data)) {
		name := strings.TrimSpace(line)
		if strings.EqualFold(name, e.Cfg.UninstallExeName) || strings.EqualFold(name, ManifestName) {
			changed = true
			continue
		}
		kept.WriteString(line)
	}

	uninstaller := filepath.Join(dir, e.Cfg.UninstallExeName)
	if info, err := os.Lstat(uninstaller); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot repair non-regular uninstaller %s", uninstaller)
		}
	} else if !os.IsNotExist(err) {
		return err
	} else if err := restoreUninstaller(ctx, exe, uninstaller); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if changed {
		// A failed replacement must retain the old manifest. The default
		// atomicfile Windows fallback removes the target, so use rename alone.
		if err := atomicfile.WriteFileWith(manifestPath, []byte(kept.String()), atomicfile.Options{
			FilePerm: info.Mode().Perm(),
			Rename:   os.Rename,
		}); err != nil {
			return err
		}
	}
	// Best-effort shell icon cache refresh: materializes a content-hashed .ico
	// when the installed executable's icon changed across an auto-update and
	// updates existing shortcuts / DisplayIcon so Explorer picks up the new icon
	// without restarting Explorer. Never fails an otherwise healthy update.
	_, _ = e.RefreshIconCache(ctx, dir)
	return nil
}

func restoreUninstaller(ctx context.Context, exe, target string) error {
	in, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(target), ".lite-uninstaller-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	if _, err := io.Copy(out, repairReader{ctx, in}); err != nil {
		return err
	}
	if err := out.Chmod(0o755); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Publish the complete file without replacing an entry created meanwhile.
	return publishUninstaller(out.Name(), target)
}

type repairReader struct {
	ctx context.Context
	io.Reader
}

func (r repairReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(b)
}
