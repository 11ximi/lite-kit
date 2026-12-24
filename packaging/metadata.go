// Package packaging provides pure-Go release metadata validation, changelog
// extraction, thin NSIS Windows self-extractor generation, and artifact collection.
package packaging

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const MyGoPkg = "github.com/egoist/mygo"

var semverRe = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*)?$`)

// SupportedPlatforms lists all standard 6 desktop targets.
var SupportedPlatforms = []string{
	"darwin/amd64",
	"darwin/arm64",
	"windows/amd64",
	"windows/arm64",
	"linux/amd64",
	"linux/arm64",
}

// Config mirrors the relevant fields of mygo.json.
type Config struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Identifier string `json:"identifier"`
	Version    string `json:"version"`
	Out        string `json:"out"`
	Windows    struct {
		DisplayName    string `json:"displayName"`
		InstallDirName string `json:"installDirName"`
	} `json:"windows"`
}

// OutDir returns the configured output directory, defaulting to "dist".
func (c Config) OutDir() string {
	if strings.TrimSpace(c.Out) != "" {
		return strings.TrimSpace(c.Out)
	}
	return "dist"
}

// AppIdentifier returns the bundle/app identifier, falling back to io.<slug>.desktop.
func (c Config) AppIdentifier() string {
	if id := strings.TrimSpace(c.Identifier); id != "" {
		return id
	}
	return "io." + c.Slug + ".desktop"
}

// InstallDirName returns the Windows install directory name, defaulting to Name.
func (c Config) InstallDirName() string {
	if d := strings.TrimSpace(c.Windows.InstallDirName); d != "" {
		return d
	}
	return c.Name
}

// DisplayName returns the Windows display name, defaulting to Name.
func (c Config) DisplayName() string {
	if d := strings.TrimSpace(c.Windows.DisplayName); d != "" {
		return d
	}
	return c.Name
}

// MetadataOptions configures LoadMetadata checks.
type MetadataOptions struct {
	// RequireChangelog enforces that CHANGELOG.md exists and its top heading
	// matches mygo.json version. When false, CHANGELOG.md is validated only if present.
	RequireChangelog bool
}

// FindRepoRoot walks upwards from the current working directory until a directory
// containing mygo.json is found.
func FindRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, "mygo.json")); err == nil && info.Mode().IsRegular() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not locate mygo.json in any parent directory")
		}
		dir = parent
	}
}

// LoadMetadata reads and validates mygo.json, optional/required CHANGELOG.md,
// and CI tag alignment (GITHUB_REF_TYPE / GITHUB_REF_NAME).
func LoadMetadata(root string, getenv func(string) string, opts MetadataOptions) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	var c Config
	data, err := os.ReadFile(filepath.Join(root, "mygo.json"))
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("mygo.json: %w", err)
	}
	if !semverRe.MatchString(c.Version) {
		return c, fmt.Errorf("mygo.json version %q must be X.Y.Z or X.Y.Z-prerelease", c.Version)
	}
	if c.Name == "" || c.Slug == "" || strings.ContainsAny(c.Name+c.Slug, `/\`) {
		return c, fmt.Errorf("mygo.json name and slug must be nonempty filenames")
	}

	if opts.RequireChangelog {
		changelogPath := filepath.Join(root, "CHANGELOG.md")
		notes, top, err := ReleaseSection(changelogPath, c.Version)
		if err != nil {
			return c, err
		}
		if top != c.Version {
			return c, fmt.Errorf("mygo.json version %s must match the top CHANGELOG.md release heading %s", c.Version, top)
		}
		if strings.TrimSpace(notes) == "" {
			return c, fmt.Errorf("CHANGELOG.md has no release notes for version %s", c.Version)
		}
	}

	if getenv("GITHUB_REF_TYPE") == "tag" && getenv("GITHUB_REF_NAME") != "v"+c.Version {
		return c, fmt.Errorf("release tag %q must match v%s", getenv("GITHUB_REF_NAME"), c.Version)
	}
	return c, nil
}

// ReleaseNotes extracts the body under "## [<version>] - YYYY-MM-DD" up to the next "## ".
func ReleaseNotes(changelogPath, version string) (string, error) {
	notes, _, err := ReleaseSection(changelogPath, version)
	return notes, err
}

// ReleaseSection extracts release notes for version and returns the first versioned heading.
func ReleaseSection(changelogPath, version string) (string, string, error) {
	data, err := os.ReadFile(changelogPath)
	if err != nil {
		return "", "", err
	}
	heading := regexp.MustCompile(`^## \[([^\]]+)\](?: - (.*))?$`)
	targetHeading := regexp.MustCompile(`^## \[` + regexp.QuoteMeta(version) + `\] - (\d{4}-\d{2}-\d{2})$`)
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var body []string
	found := false
	count := 0
	top := ""
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			match := heading.FindStringSubmatch(line)
			if match == nil {
				return "", "", fmt.Errorf("CHANGELOG.md heading %q must be '## [X.Y.Z] - YYYY-MM-DD' or '## [Unreleased]'", line)
			}
			name := match[1]
			if name != "Unreleased" && top == "" {
				top = name
			}
			if name == version {
				dated := targetHeading.FindStringSubmatch(line)
				if dated == nil {
					return "", "", fmt.Errorf("CHANGELOG.md release heading for %s must be '## [%s] - YYYY-MM-DD'", version, version)
				}
				if _, err := time.Parse("2006-01-02", dated[1]); err != nil {
					return "", "", fmt.Errorf("CHANGELOG.md heading %q has an invalid release date: %w", line, err)
				}
				count++
				found = true
			} else {
				found = false
			}
			continue
		}
		if found {
			body = append(body, line)
		}
	}
	if count > 1 {
		return "", "", fmt.Errorf("CHANGELOG.md has duplicate headings for [%s]", version)
	}
	if count == 0 {
		return "", "", fmt.Errorf("CHANGELOG.md is missing heading for [%s]", version)
	}
	return strings.TrimSpace(strings.Join(body, "\n")) + "\n", top, nil
}

// CheckBackend rejects builds whose resolved imports pull in MyGo's stub backend.
func CheckBackend(imports []string, target string) error {
	if slices.Contains(imports, MyGoPkg+"/internal/unsupported") {
		return fmt.Errorf("%s has no MyGo native backend; refusing to package a stub binary", target)
	}
	return nil
}
