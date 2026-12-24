// Command litekit-ci validates release metadata, extracts changelog notes,
// builds MyGo native packages with the thin NSIS Windows self-extractor,
// and collects release artifacts with SHA-256 checksums.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/11ximi/lite-kit/packaging"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		return fmt.Errorf("usage: litekit-ci <version|notes [version]|build|package|installer|collect> [args]")
	}
	root, err := packaging.FindRepoRoot()
	if err != nil {
		return err
	}
	requireChangelog := true
	cmd := args[0]
	rest := args[1:]
	if len(rest) > 0 && rest[0] == "--optional-changelog" {
		requireChangelog = false
		rest = rest[1:]
	}
	cfg, err := packaging.LoadMetadata(root, os.Getenv, packaging.MetadataOptions{
		RequireChangelog: requireChangelog,
	})
	if err != nil {
		return err
	}

	switch cmd {
	case "version":
		if len(rest) != 0 {
			return fmt.Errorf("version takes no arguments")
		}
		fmt.Println(cfg.Version)
		return nil
	case "notes":
		ver := cfg.Version
		if len(rest) == 1 {
			ver = strings.TrimPrefix(rest[0], "v")
		} else if len(rest) > 1 {
			return fmt.Errorf("notes takes at most one version argument")
		}
		notes, err := packaging.ReleaseNotes(filepath.Join(root, "CHANGELOG.md"), ver)
		if err != nil {
			return err
		}
		fmt.Print(notes)
		return nil
	case "package", "build":
		if len(rest) < 1 {
			return fmt.Errorf("usage: litekit-ci %s <os/arch> [mygo build flags...]", cmd)
		}
		return packageTarget(root, cfg, rest[0], rest[1:])
	case "installer":
		if len(rest) < 2 {
			return fmt.Errorf("usage: litekit-ci installer <build-dir> <goarch>")
		}
		out, err := packaging.BuildWindowsInstaller(context.Background(), cfg, rest[0], rest[1])
		if err != nil {
			return err
		}
		fmt.Println(out)
		return nil
	case "collect":
		if len(rest) != 1 {
			return fmt.Errorf("usage: litekit-ci collect <os/arch>")
		}
		names, err := packaging.Collect(root, cfg, rest[0])
		if err != nil {
			return err
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q", cmd)
	}
}

func packageTarget(root string, cfg packaging.Config, target string, extra []string) error {
	if !slices.Contains(packaging.SupportedPlatforms, target) {
		return fmt.Errorf("unsupported platform %q", target)
	}
	goos, goarch, _ := strings.Cut(target, "/")
	env := withEnv(os.Environ(), map[string]string{
		"CGO_ENABLED": "0",
		"GOOS":        goos,
		"GOARCH":      goarch,
	})
	out, err := cmdOutput(root, env, "go", "list", "-f", `{{join .Deps "\n"}}`, ".")
	if err != nil {
		return err
	}
	if err := packaging.CheckBackend(strings.Split(out, "\n"), target); err != nil {
		return err
	}
	outDir := filepath.Join(root, cfg.OutDir(), goos+"-"+goarch)
	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	buildArgs := packaging.MyGoBuildArgs(outDir, target, extra)
	buildEnv := withEnv(os.Environ(), map[string]string{"GOOS": "", "GOARCH": "", "CGO_ENABLED": "0"})
	if goos == "windows" {
		if goflags := strings.TrimSpace(os.Getenv("GOFLAGS")); !strings.Contains(goflags, "-gcflags=") {
			buildEnv = withEnv(buildEnv, map[string]string{"GOFLAGS": strings.TrimSpace(goflags + " -gcflags=all=-l")})
		}
	}
	if err := runCmd(context.Background(), root, buildEnv, "go", buildArgs...); err != nil {
		return err
	}
	if goos == "windows" {
		if _, err := packaging.BuildWindowsInstaller(context.Background(), cfg, outDir, goarch); err != nil {
			return err
		}
	}
	names, err := packaging.Collect(root, cfg, target)
	if err != nil {
		return err
	}
	for _, n := range names {
		fmt.Println(n)
	}
	return nil
}

func withEnv(base []string, changes map[string]string) []string {
	out := make([]string, 0, len(base)+len(changes))
	for _, item := range base {
		k, _, _ := strings.Cut(item, "=")
		if _, ok := changes[k]; !ok {
			out = append(out, item)
		}
	}
	for k, v := range changes {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func cmdOutput(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %v: %w\n%s", name, args, err, stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}

func runCmd(ctx context.Context, dir string, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %v: %w", name, args, err)
	}
	return nil
}
