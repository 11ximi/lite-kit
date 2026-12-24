package packaging

import (
	"archive/zip"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type releaseFile struct {
	src string
	dst string
}

// Collect gathers release artifacts for platform (e.g. "windows/amd64"), builds
// a Windows portable ZIP alongside the installer, and writes SHA256SUMS-<target>.txt.
func Collect(root string, c Config, platform string) ([]string, error) {
	goos, goarch, ok := strings.Cut(platform, "/")
	if !ok {
		return nil, fmt.Errorf("invalid platform %q", platform)
	}
	target := goos + "-" + goarch
	outBase := filepath.Join(root, c.OutDir())
	buildDir := filepath.Join(outBase, target)
	releaseDir := filepath.Join(outBase, "release")
	if err := os.MkdirAll(releaseDir, 0o755); err != nil {
		return nil, err
	}

	var files []releaseFile
	switch goos {
	case "darwin":
		name := fmt.Sprintf("%s-%s-%s.dmg", c.Slug, c.Version, goarch)
		files = append(files, releaseFile{src: name, dst: name})
	case "windows":
		name := WindowsInstallerName(c, goarch)
		files = append(files, releaseFile{src: name, dst: name})
	case "linux":
		debVer := c.Version
		if base, pre, ok := strings.Cut(debVer, "-"); ok {
			debVer = base + "~" + strings.ReplaceAll(pre, "-", ".")
		}
		deb := fmt.Sprintf("%s_%s_%s.deb", c.Slug, debVer, goarch)
		tarball := fmt.Sprintf("%s-%s-%s.tar.gz", c.Slug, c.Version, target)
		files = append(files,
			releaseFile{src: deb, dst: deb},
			releaseFile{src: tarball, dst: tarball},
		)
	default:
		return nil, fmt.Errorf("unsupported platform %q", platform)
	}

	for _, f := range files {
		info, err := os.Stat(filepath.Join(buildDir, f.src))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("missing or empty package: %s", filepath.Join(buildDir, f.src))
		}
	}

	updates, err := UpdateFiles(buildDir, c, target)
	if err != nil {
		return nil, err
	}
	for _, name := range updates {
		if !slices.ContainsFunc(files, func(f releaseFile) bool { return f.src == name }) {
			files = append(files, releaseFile{src: name, dst: name})
		}
	}

	if goos == "linux" {
		rpms, err := filepath.Glob(filepath.Join(buildDir, "*.rpm"))
		if err != nil {
			return nil, err
		}
		for _, p := range rpms {
			name := filepath.Base(p)
			if !slices.ContainsFunc(files, func(f releaseFile) bool { return f.src == name }) {
				files = append(files, releaseFile{src: name, dst: name})
			}
		}
	}

	var names []string
	for _, f := range files {
		names = append(names, f.dst)
	}

	portable := ""
	if goos == "windows" {
		exe := filepath.Join(buildDir, c.Name+".exe")
		info, err := os.Stat(exe)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("missing executable: %s", exe)
		}
		portable = fmt.Sprintf("%s-%s-%s.zip", c.Slug, c.Version, target)
		if err := PortableZIP(buildDir, filepath.Join(releaseDir, portable), names); err != nil {
			return nil, err
		}
	}

	for _, f := range files {
		if err := CopyFile(filepath.Join(buildDir, f.src), filepath.Join(releaseDir, f.dst)); err != nil {
			return nil, err
		}
	}
	if portable != "" {
		names = append(names, portable)
	}
	slices.Sort(names)

	var checksums strings.Builder
	for _, name := range names {
		sum, err := HashFile(filepath.Join(releaseDir, name))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&checksums, "%s  %s\n", sum, name)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "SHA256SUMS-"+target+".txt"), []byte(checksums.String()), 0o644); err != nil {
		return nil, err
	}
	return names, nil
}

// UpdateFiles lists optional signed update manifest, archive, and delta files in dir.
func UpdateFiles(dir string, c Config, target string) ([]string, error) {
	manifest := "update-" + target + ".json"
	if _, err := os.Stat(filepath.Join(dir, manifest)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	archive := fmt.Sprintf("%s-%s-%s.tar.gz", c.Slug, c.Version, target)
	if info, err := os.Stat(filepath.Join(dir, archive)); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("update manifest without its archive: %s", filepath.Join(dir, archive))
	}
	names := []string{manifest, archive}
	deltas, err := filepath.Glob(filepath.Join(dir, "*.delta"))
	if err != nil {
		return nil, err
	}
	for _, d := range deltas {
		names = append(names, filepath.Base(d))
	}
	return names, nil
}

// PortableZIP archives all regular files in source except excluded filenames.
func PortableZIP(source, target string, excluded []string) (err error) {
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	archive := zip.NewWriter(f)
	archive.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})
	err = filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || slices.Contains(excluded, entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", path)
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		dest, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(dest, in)
		closeErr := in.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeErr := archive.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// MyGoBuildArgs builds the `go tool mygo build` argument list, skipping MyGo's
// built-in MUI installer on Windows so BuildWindowsInstaller supplies the thin NSIS shell.
func MyGoBuildArgs(outDir, target string, extra []string) []string {
	if len(extra) > 0 && extra[0] == "--" {
		extra = extra[1:]
	}
	args := []string{"tool", "mygo", "build", "-platform", target, "-o", outDir}
	if strings.HasPrefix(target, "windows/") && !slices.Contains(extra, "-skip-installer") {
		args = append(args, "-skip-installer")
	}
	return append(args, extra...)
}

// CopyFile copies a regular file preserving its permissions.
func CopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// HashFile computes the lowercase hex SHA-256 digest of a file.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
