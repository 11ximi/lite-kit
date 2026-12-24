// Package atomicfile provides crash-safe atomic file writes, limited reads,
// and corrupt-file backup helpers shared across lite-* desktop applications.
package atomicfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Options customizes WriteFileWith behavior.
type Options struct {
	// DirPerm sets permissions for newly created parent directories (default 0o700).
	DirPerm os.FileMode
	// FilePerm sets permissions on the written file (default 0o600).
	FilePerm os.FileMode
	// SkipSync skips fsync when writing disposable cache files where speed matters
	// more than power-loss durability.
	SkipSync bool
	// Rename overrides os.Rename in tests.
	Rename func(oldpath, newpath string) error
}

// WriteFile writes data to path atomically via a same-directory temp file,
// syncing to disk before replacing path. Parent directories are created with 0o700.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	return WriteFileWith(path, data, Options{FilePerm: perm})
}

// WriteFileWith writes data atomically according to opts.
func WriteFileWith(path string, data []byte, opts Options) (err error) {
	if opts.DirPerm == 0 {
		opts.DirPerm = 0o700
	}
	if opts.FilePerm == 0 {
		opts.FilePerm = 0o600
	}
	rename := opts.Rename
	if rename == nil {
		rename = replaceFile
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, opts.DirPerm); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if cerr := f.Chmod(opts.FilePerm); cerr != nil && !errors.Is(cerr, os.ErrPermission) {
		return cerr
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if !opts.SkipSync {
		if err := f.Sync(); err != nil {
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteJSON marshals v with two-space indentation plus trailing newline and
// writes it atomically to path.
func WriteJSON(path string, v any, perm os.FileMode) error {
	return WriteJSONWith(path, v, Options{FilePerm: perm})
}

// WriteJSONWith marshals v with two-space indentation and writes it using opts.
func WriteJSONWith(path string, v any, opts Options) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return WriteFileWith(path, b, opts)
}

// ReadLimited reads a regular file up to maxBytes, rejecting directories,
// symlinks to non-regular files, and oversized files before allocating memory.
func ReadLimited(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, maxBytes)
	}
	return os.ReadFile(path)
}

// BackupCorrupt renames a corrupt file aside to "<path>.corrupt-<unix>" so user
// data is preserved before resetting to defaults.
func BackupCorrupt(path string) (string, error) {
	backup := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
	if err := os.Rename(path, backup); err != nil {
		return "", err
	}
	return backup, nil
}

// replaceFile atomically replaces dst with src, retrying briefly on Windows
// when antivirus or search indexers transiently hold dst open.
func replaceFile(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil || runtime.GOOS != "windows" {
		return err
	}
	for i := 0; i < 5; i++ {
		_ = os.Remove(dst)
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
		time.Sleep(time.Duration(i+1) * 20 * time.Millisecond)
	}
	return err
}
