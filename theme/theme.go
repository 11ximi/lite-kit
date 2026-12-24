// Package theme provides the canonical Arc Light/Dark base palettes, contrast math,
// accent normalization, and font-stack helpers shared across lite-* apps.
package theme

// Theme defines a base color palette using #rrggbb hex strings.
type Theme struct {
	ID, Name                       string
	Appearance                     string
	Page, Sidebar, Surface, Raise  string
	Text, Muted, Accent, Selection string
	Success, Warning, Danger       string
}

// Default is the initial theme mode used on first launch.
const Default = "dark"

// Light and Dark are the canonical Arc / Zen neutral palettes.
var Light = Theme{
	ID: "light", Name: "Arc Light", Appearance: "light",
	Page: "#F8F9FB", Sidebar: "#E6EEF1", Surface: "#FFFFFF", Raise: "#EDF2F5",
	Text: "#16181D", Muted: "#5C606C", Accent: "#3B66F5", Selection: "#E3EBFF",
	Success: "#238F5E", Warning: "#B86E00", Danger: "#D9383E",
}

var Dark = Theme{
	ID: "dark", Name: "Arc Dark", Appearance: "dark",
	Page: "#1B1D26", Sidebar: "#0B151A", Surface: "#272B36", Raise: "#313643",
	Text: "#ECEDF1", Muted: "#8E92A0", Accent: "#5E8BFF", Selection: "#1E2942",
	Success: "#3ECF8E", Warning: "#F5A524", Danger: "#FF646A",
}

// Builtin reports whether id is one of the three built-in modes ("system", "light", "dark").
func Builtin(id string) bool { return id == "system" || id == "light" || id == "dark" }

// Valid reports whether id can be persisted as a theme mode.
func Valid(id string) bool { return Builtin(id) }

// Normalize maps empty or unknown theme IDs (such as retired third-party themes)
// back to Default.
func Normalize(id string) string {
	if Valid(id) {
		return id
	}
	return Default
}

// IsDark reports whether the resolved appearance for id is dark.
func IsDark(id string, systemDark bool) bool {
	switch id {
	case "light":
		return false
	case "dark", "":
		return true
	case "system":
		return systemDark
	default:
		return true
	}
}

// Resolve returns the concrete Theme palette for id.
func Resolve(id string, systemDark bool) Theme {
	switch id {
	case "light":
		return Light
	case "dark":
		return Dark
	case "", "system":
		if systemDark {
			return Dark
		}
		return Light
	default:
		return Dark
	}
}
