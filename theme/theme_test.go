package theme

import (
	"slices"
	"strings"
	"testing"
)

func TestThemeResolveAndNormalize(t *testing.T) {
	if Normalize("") != Default || Normalize("catppuccin-mocha") != Default {
		t.Fatal("unknown theme should normalize to Default")
	}
	if Normalize("light") != "light" || Normalize("system") != "system" {
		t.Fatal("builtin theme should be preserved")
	}
	if Resolve("system", true).ID != Dark.ID {
		t.Fatal("system dark should resolve to Dark")
	}
	if Resolve("system", false).ID != Light.ID {
		t.Fatal("system light should resolve to Light")
	}
	if IsDark("light", true) {
		t.Fatal("light must not be dark")
	}
}

func TestAccentAndContrast(t *testing.T) {
	if !ValidAccent("") || !ValidAccent("#5E8BFF") || !ValidAccent("#5e8bff") {
		t.Fatal("valid accents rejected")
	}
	if ValidAccent("5e8bff") || ValidAccent("#12345") || ValidAccent("#gggggg") {
		t.Fatal("invalid accents accepted")
	}
	if got := NormalizeAccent(" #5E8BFF "); got != "#5e8bff" {
		t.Fatalf("NormalizeAccent = %q, want #5e8bff", got)
	}
	if c := ContrastHex("#ffffff", "#000000"); c < 20.9 {
		t.Fatalf("white/black contrast too low: %.2f", c)
	}
	if ReadableOnHex("#1b1d26") != "#ffffff" {
		t.Fatal("expected white text on dark bg")
	}
	if ReadableOnHex("#f8f9fb") != "#1b1e1e" {
		t.Fatal("expected dark text on light bg")
	}
}

func TestFontValidationAndChoices(t *testing.T) {
	if !ValidFontFamily("") || !ValidFontFamily("MiSans") || !ValidFontFamily("思源黑体 CN") {
		t.Fatal("valid font rejected")
	}
	for _, bad := range []string{"a,b", "a;b", `a"b`, "a'b", "a{b}", "a\nb", strings.Repeat("a", 65)} {
		if ValidFontFamily(bad) {
			t.Fatalf("invalid font %q accepted", bad)
		}
	}
	if got := UIFontStackFor("windows", ""); got != DefaultUIFontStack {
		t.Fatalf("windows default stack mismatch: %q", got)
	}
	if got := UIFontStackFor("linux", ""); got != "" {
		t.Fatalf("linux default stack should be empty, got %q", got)
	}
	if got := UIFontStackFor("linux", "Inter"); !strings.HasPrefix(got, "Inter, ") {
		t.Fatalf("custom stack = %q", got)
	}
	got := NormalizeFontChoices("MiSans", []string{"misans", "Arial", "bad;font", "Consolas"})
	want := []string{"Arial", "Consolas", "MiSans"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeFontChoices = %v, want %v", got, want)
	}
}
