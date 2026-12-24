package theme

import (
	"math"
	"strconv"
	"strings"
)

// AccentPresets are the shared accent swatches presented in Settings.
var AccentPresets = []string{
	"#5e8bff", "#8b7cff", "#2db7a3", "#f59e0b",
	"#ff6b81", "#38b26f", "#e05d5d", "#c084fc",
}

// ValidAccent reports whether s is empty (use theme default) or a #rrggbb hex color.
func ValidAccent(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	_, _, _, ok := ParseHex(s)
	return ok
}

// NormalizeAccent canonicalizes a valid #rrggbb color to lowercase #rrggbb.
// Empty or invalid inputs return "".
func NormalizeAccent(s string) string {
	s = strings.TrimSpace(s)
	if _, _, _, ok := ParseHex(s); !ok {
		return ""
	}
	return strings.ToLower(s)
}

// ParseHex parses a 7-byte #rrggbb string into RGB components.
func ParseHex(raw string) (r, g, b uint8, ok bool) {
	if len(raw) != 7 || raw[0] != '#' {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(raw[1:], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v), true
}

// RelativeLuminance returns the WCAG 2.1 relative luminance in [0, 1].
func RelativeLuminance(r, g, b uint8) float64 {
	channel := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}

// ContrastRatio returns the WCAG contrast ratio between two sRGB colors.
func ContrastRatio(r1, g1, b1, r2, g2, b2 uint8) float64 {
	x := RelativeLuminance(r1, g1, b1)
	y := RelativeLuminance(r2, g2, b2)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// ContrastHex returns the WCAG contrast ratio between two #rrggbb hex strings.
// Returns 0 if either color is invalid.
func ContrastHex(a, b string) float64 {
	r1, g1, b1, ok1 := ParseHex(strings.TrimSpace(a))
	r2, g2, b2, ok2 := ParseHex(strings.TrimSpace(b))
	if !ok1 || !ok2 {
		return 0
	}
	return ContrastRatio(r1, g1, b1, r2, g2, b2)
}

// ReadableOnHex returns "#ffffff" when white meets 4.5:1 contrast against bgHex,
// otherwise "#1b1e1e".
func ReadableOnHex(bgHex string) string {
	if ContrastHex("#ffffff", bgHex) >= 4.5 {
		return "#ffffff"
	}
	return "#1b1e1e"
}
