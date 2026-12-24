package theme

import (
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultUIFontStack is the shared CJK-friendly geometric sans-serif fallback stack.
const DefaultUIFontStack = "MiSans, HarmonyOS Sans SC, PingFang SC, Noto Sans SC, Source Han Sans CN, Segoe UI Variable Text, Segoe UI, Microsoft YaHei UI, Noto Sans CJK SC, sans-serif"

// DefaultMonoFontStack is the shared developer monospace fallback stack.
const DefaultMonoFontStack = "0xProto Nerd Font Mono, JetBrains Mono, Maple Mono, Cascadia Mono, Fira Code, Noto Sans Mono CJK SC, Consolas, monospace"

// MaxFontFamilyRunes caps custom font family names to reject malformed or hostile input.
const MaxFontFamilyRunes = 64

// ValidFontFamily reports whether name is empty (use default) or a safe single font family name.
func ValidFontFamily(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return true
	}
	if utf8.RuneCountInString(name) > MaxFontFamilyRunes {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`,;"'{}`, r) {
			return false
		}
	}
	return true
}

// UIFontStack resolves the effective UI font stack for the current OS.
// On Windows an empty custom font uses DefaultUIFontStack; on other platforms
// it returns "" so MyGo keeps the native platform UI font.
func UIFontStack(custom string) string {
	return UIFontStackFor(runtime.GOOS, custom)
}

// UIFontStackFor resolves the UI font stack for a specific GOOS.
func UIFontStackFor(goos, custom string) string {
	custom = strings.TrimSpace(custom)
	if custom == "" {
		if goos == "windows" {
			return DefaultUIFontStack
		}
		return ""
	}
	if !ValidFontFamily(custom) {
		return ""
	}
	return custom + ", " + DefaultUIFontStack
}

// AlwaysFallbackUIFontStack always includes DefaultUIFontStack even when custom is empty.
func AlwaysFallbackUIFontStack(custom string) string {
	custom = strings.TrimSpace(custom)
	if custom == "" || !ValidFontFamily(custom) {
		return DefaultUIFontStack
	}
	return custom + ", " + DefaultUIFontStack
}

// NormalizeFontChoices filters, deduplicates (case-insensitively), and sorts
// font family names for settings pickers, always preserving current if valid.
func NormalizeFontChoices(current string, installed []string) []string {
	seen := make(map[string]bool, len(installed)+1)
	choices := make([]string, 0, len(installed)+1)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || !ValidFontFamily(name) {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		choices = append(choices, name)
	}
	add(current)
	for _, name := range installed {
		add(name)
	}
	sort.SliceStable(choices, func(i, j int) bool {
		li, lj := strings.ToLower(choices[i]), strings.ToLower(choices[j])
		if li == lj {
			return choices[i] < choices[j]
		}
		return li < lj
	})
	return choices
}
