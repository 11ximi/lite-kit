package i18n

import (
	"testing"
	"time"
)

func TestResolveAndNormalizeSetting(t *testing.T) {
	if got := Resolve("zh", nil); got != Chinese {
		t.Fatalf("legacy zh -> %q, want %q", got, Chinese)
	}
	if got := Resolve(System, []string{"zh-Hans-CN", "en-US"}); got != Chinese {
		t.Fatalf("system zh -> %q", got)
	}
	if got := Resolve(System, []string{"ja-JP", "en-GB"}); got != English {
		t.Fatalf("system fallback en -> %q", got)
	}
	if got := Resolve("unknown", []string{"fr-FR"}); got != English {
		t.Fatalf("unknown fallback -> %q", got)
	}
}

func TestCatalogTranslationAndContext(t *testing.T) {
	cat := New(map[string]string{
		"Save":         "保存",
		"Save|library": "收藏",
		"%d items":     "%d 项",
		"just now":     "刚刚",
	})
	if got := cat.T("Save"); got != "Save" {
		t.Fatalf("default English = %q", got)
	}
	cat.SetLanguage("zh")
	if cat.Language() != Chinese {
		t.Fatalf("Language = %q", cat.Language())
	}
	if got := cat.T("Save"); got != "保存" {
		t.Fatalf("T(Save) = %q", got)
	}
	if got := cat.TC("Save", "library"); got != "收藏" {
		t.Fatalf("TC(Save, library) = %q", got)
	}
	if got := cat.Tf("%d items", 3); got != "3 项" {
		t.Fatalf("Tf = %q", got)
	}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	if got := cat.Ago(now.Add(-10*time.Second), now); got != "刚刚" {
		t.Fatalf("Ago = %q", got)
	}
	cat.SetLanguage("fr")
	if cat.Language() != English || cat.TC("Save", "library") != "Save" {
		t.Fatal("unsupported language should fall back to English")
	}
}
