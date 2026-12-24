package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileAndWriteJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.json")

	type sample struct {
		Name string `json:"name"`
	}
	if err := WriteJSON(path, sample{Name: "lite"}, 0o600); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	data, err := ReadLimited(path, 1024)
	if err != nil {
		t.Fatalf("ReadLimited: %v", err)
	}
	if !strings.Contains(string(data), `"name": "lite"`) {
		t.Fatalf("unexpected content: %q", string(data))
	}

	// Oversized file rejected by ReadLimited.
	if _, err := ReadLimited(path, 4); err == nil {
		t.Fatal("expected size limit error")
	}

	// Failed rename leaves previous file intact and cleans up temp file.
	wantErr := errors.New("rename failed")
	err = WriteFileWith(path, []byte("new"), Options{
		FilePerm: 0o600,
		Rename:   func(string, string) error { return wantErr },
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected rename error, got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(after), `"lite"`) {
		t.Fatalf("previous file corrupted: %q %v", string(after), err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

func TestBackupCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	backup, err := BackupCorrupt(path)
	if err != nil {
		t.Fatalf("BackupCorrupt: %v", err)
	}
	if !strings.HasPrefix(backup, path+".corrupt-") {
		t.Fatalf("unexpected backup path: %q", backup)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("original file should be moved")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}
}
