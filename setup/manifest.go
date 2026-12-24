package setup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ManifestName is the managed file list written into the install directory.
const ManifestName = ".mygo-files"

// ParseManifest parses a .mygo-files manifest, rejecting absolute paths and traversal.
func ParseManifest(data []byte) ([]string, error) {
	var entries []string
	seen := make(map[string]bool)
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		line = strings.ReplaceAll(line, "\\", "/")
		if strings.HasPrefix(line, "/") || strings.Contains(line, ":") {
			return nil, fmt.Errorf("invalid manifest entry %q", line)
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(line)))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("invalid manifest entry %q", line)
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, clean)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

// ReadManifest reads .mygo-files from dir; returns nil, nil when absent.
func ReadManifest(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseManifest(data)
}

// WriteManifest writes .mygo-files atomically into dir.
func WriteManifest(dir string, entries []string) error {
	var b strings.Builder
	seen := make(map[string]bool)
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		key := strings.ToLower(entry)
		if seen[key] {
			continue
		}
		seen[key] = true
		b.WriteString(entry)
		b.WriteByte('\n')
	}
	return writeFileAtomic(filepath.Join(dir, ManifestName), []byte(b.String()), 0o644)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".lite-install-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil && !errors.Is(err, os.ErrPermission) {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			return err2
		}
	}
	return nil
}
