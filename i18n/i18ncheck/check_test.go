package i18ncheck

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckCatalogAndNoChinese(t *testing.T) {
	dir := t.TempDir()
	src := `package sample
import "github.com/11ximi/lite-kit/i18n"
var _ = i18n.T("Settings")
var _ = i18n.Tf("Updated %s to %d", "app", 2)
var _ = i18n.TC("Save", "library")
`
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Dirs: []string{dir},
		Translations: map[string]string{
			"Settings":         "设置",
			"Updated %s to %d": "已将 %[2]d 更新到 %[1]s",
			"Save|library":     "收藏",
		},
		MinKeys: 3,
	}
	CheckCatalog(t, opts)
	CheckNoChineseInCode(t, opts)
}
