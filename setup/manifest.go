package setup

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/11ximi/lite-kit/atomicfile"
)

// ManifestName is the release payload file list in the install directory.
// MyGo's updater removes listed entries that a newer archive lacks, so
// installer-created files such as Uninstall.exe are not listed.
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
	return atomicfile.WriteFileWith(filepath.Join(dir, ManifestName), []byte(b.String()), atomicfile.Options{
		DirPerm:  0o755,
		FilePerm: 0o644,
	})
}
