package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ShortcutKind identifies where a Windows shortcut is created.
type ShortcutKind int

const (
	ShortcutDesktop ShortcutKind = iota
	ShortcutStartMenu
)

// RunningProcess describes a running process occupying the install directory.
type RunningProcess struct {
	PID  uint32
	Path string
}

// ErrProcessesRunning indicates an installed binary is still running; the engine
// never silently force-kills user processes.
type ErrProcessesRunning struct {
	Processes []RunningProcess
}

func (e *ErrProcessesRunning) Error() string {
	names := make([]string, 0, len(e.Processes))
	for _, p := range e.Processes {
		names = append(names, filepath.Base(p.Path))
	}
	return "running processes: " + strings.Join(names, ", ")
}

// ErrNotInstalled indicates the target directory does not contain an installation.
var ErrNotInstalled = errors.New("no installation found in target directory")

// ErrInvalidDir indicates an empty, relative, or filesystem-root target directory.
var ErrInvalidDir = errors.New("invalid install directory")

// RegistryInfo holds metadata written to the Windows Uninstall registry key.
type RegistryInfo struct {
	Dir     string
	Exe     string
	Icon    string
	Version string
	SizeKB  uint64
}

// System abstracts platform-specific OS operations for cross-platform unit tests.
type System interface {
	DefaultInstallDir() string
	ExistingInstallDir() string
	RunningProcesses(paths []string) ([]RunningProcess, error)
	InstallRegistry(info RegistryInfo) error
	RemoveRegistry() error
	ShortcutPath(kind ShortcutKind) (string, error)
	LegacyShortcutPaths() []string
	CreateShortcut(lnk, target, workDir, iconPath, description string) error
	Launch(exe, dir string, args ...string) error
	CopySelfToTemp(tag string) (string, error)
	StartWorker(exe string, args []string) error
	WaitProcessExit(pid int, timeout time.Duration)
	ScheduleDelete(path string) error
	UserDataDirs() []string
	ReadAutoStart() (enabled, silent bool)
	SetAutoStart(exe string, enabled, silent bool) error
}

// Progress reports incremental file copy or removal progress.
type Progress struct {
	Label    string
	Done     int64
	Total    int64
	Fraction float64
}

// Engine executes install, upgrade, and uninstall plans for a configured app.
type Engine struct {
	Cfg Config
	Sys System
	// ExecutablePath overrides os.Executable in tests.
	ExecutablePath func() (string, error)
}

func (e *Engine) executablePath() (string, error) {
	if e.ExecutablePath != nil {
		return e.ExecutablePath()
	}
	return os.Executable()
}

// New creates an Engine. When sys is nil, the current OS implementation is used.
func New(cfg Config, sys System) *Engine {
	cfg = cfg.normalized()
	if sys == nil {
		sys = defaultSystem(cfg)
	}
	return &Engine{Cfg: cfg, Sys: sys}
}

// ValidateInstallDir rejects empty, relative, NUL-containing, or filesystem-root paths.
// Windows drive paths (e.g. C:\App) are validated accurately even when running on Linux.
func ValidateInstallDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || strings.ContainsRune(dir, 0) || !isAbsPath(dir) {
		return "", fmt.Errorf("%w: %q", ErrInvalidDir, dir)
	}
	clean := cleanInstallPath(dir)
	if isRootPath(clean) {
		return "", fmt.Errorf("%w: %q", ErrInvalidDir, dir)
	}
	return clean, nil
}

// ResolveInstallDir normalizes a user-chosen install directory. Selecting a drive
// root (e.g. D:\) appends installDirName rather than rejecting the drive outright.
func ResolveInstallDir(dir, installDirName string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || strings.ContainsRune(dir, 0) || !isAbsPath(dir) {
		return "", fmt.Errorf("%w: %q", ErrInvalidDir, dir)
	}
	clean := cleanInstallPath(dir)
	if isRootPath(clean) {
		name := strings.TrimSpace(installDirName)
		if name == "" {
			return "", fmt.Errorf("%w: %q", ErrInvalidDir, dir)
		}
		if len(clean) >= 2 && clean[1] == ':' {
			if !strings.HasSuffix(clean, `\`) {
				clean += `\`
			}
			return clean + name, nil
		}
		return filepath.Join(clean, name), nil
	}
	return ValidateInstallDir(clean)
}

func isAbsPath(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		c := p[0]
		return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
	}
	return strings.HasPrefix(p, `\\`)
}

func cleanInstallPath(p string) string {
	if len(p) >= 2 && p[1] == ':' {
		norm := strings.ReplaceAll(p, "/", `\`)
		for strings.Contains(norm, `\\`) {
			norm = strings.ReplaceAll(norm, `\\`, `\`)
		}
		if len(norm) > 3 {
			norm = strings.TrimRight(norm, `\`)
		}
		return norm
	}
	return filepath.Clean(p)
}

func isRootPath(clean string) bool {
	if clean == "/" || clean == `\` || clean == "." {
		return true
	}
	if len(clean) == 2 && clean[1] == ':' {
		return true
	}
	if len(clean) == 3 && clean[1] == ':' && (clean[2] == '\\' || clean[2] == '/') {
		return true
	}
	if strings.HasPrefix(clean, `\\`) {
		rest := strings.Trim(strings.TrimPrefix(clean, `\\`), `\`)
		parts := strings.Split(rest, `\`)
		return len(parts) <= 2 // \\server or \\server\share
	}
	vol := filepath.VolumeName(clean)
	rest := strings.TrimLeft(strings.TrimPrefix(clean, vol), `\/`)
	return rest == ""
}

// DefaultDir returns an existing installation location if detected, otherwise
// the platform default directory.
func (e *Engine) DefaultDir() string {
	if dir := strings.TrimSpace(e.Sys.ExistingInstallDir()); dir != "" {
		if clean, err := ValidateInstallDir(dir); err == nil {
			return clean
		}
	}
	return e.Sys.DefaultInstallDir()
}

// IsInstalled reports whether dir contains the managed manifest or app executable.
func (e *Engine) IsInstalled(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, ManifestName)); err == nil {
		return true
	}
	names := append([]string{e.Cfg.AppExeName}, e.Cfg.LegacyExeNames...)
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func (e *Engine) watchedExePaths(dir string) []string {
	out := []string{filepath.Join(dir, e.Cfg.AppExeName)}
	for _, legacy := range e.Cfg.LegacyExeNames {
		if legacy != "" {
			out = append(out, filepath.Join(dir, legacy))
		}
	}
	return out
}

func (e *Engine) iconPath(dir string) string {
	if strings.TrimSpace(e.Cfg.IconFileName) != "" {
		candidate := filepath.Join(dir, e.Cfg.IconFileName)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return filepath.Join(dir, e.Cfg.AppExeName)
}

// Install installs or upgrades the application atomically. Non-exe files are
// written first, followed by AppExeName and Uninstall.exe last.
func (e *Engine) Install(ctx context.Context, opts Options, progress func(Progress)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := filepath.Abs(strings.TrimSpace(opts.Source))
	if err != nil {
		return err
	}
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return fmt.Errorf("payload directory not found: %s", src)
	}
	dir, err := ResolveInstallDir(opts.Dir, e.Cfg.InstallDirName)
	if err != nil {
		return err
	}
	srcExe := filepath.Join(src, e.Cfg.AppExeName)
	if info, err := os.Stat(srcExe); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("payload is missing %s", e.Cfg.AppExeName)
	}
	manifest, err := ReadManifest(src)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", ManifestName, err)
	}
	if len(manifest) == 0 {
		if len(e.Cfg.DefaultManifest) > 0 {
			manifest = append([]string(nil), e.Cfg.DefaultManifest...)
		} else {
			manifest = []string{e.Cfg.AppExeName}
		}
	}

	entries := make([]string, 0, len(manifest)+2)
	hasExe, hasReadme := false, false
	for _, entry := range manifest {
		if strings.EqualFold(entry, e.Cfg.AppExeName) {
			hasExe = true
			entries = append(entries, entry)
		} else if !strings.EqualFold(entry, ManifestName) && !strings.EqualFold(entry, e.Cfg.UninstallExeName) {
			entries = append(entries, entry)
		}
		if strings.EqualFold(entry, "README.md") {
			hasReadme = true
		}
	}
	if !hasExe {
		entries = append(entries, e.Cfg.AppExeName)
	}
	if !hasReadme {
		if info, err := os.Stat(filepath.Join(src, "README.md")); err == nil && info.Mode().IsRegular() {
			entries = append(entries, "README.md")
		}
	}

	procs, err := e.Sys.RunningProcesses(e.watchedExePaths(dir))
	if err != nil {
		return err
	}
	if len(procs) > 0 {
		return &ErrProcessesRunning{Processes: procs}
	}

	oldEntries, _ := ReadManifest(dir)
	newSet := make(map[string]bool, len(entries)+2)
	for _, entry := range entries {
		newSet[strings.ToLower(entry)] = true
	}
	newSet[strings.ToLower(e.Cfg.UninstallExeName)] = true
	newSet[strings.ToLower(ManifestName)] = true

	for _, old := range oldEntries {
		if !newSet[strings.ToLower(old)] {
			_ = removePath(dir, old)
		}
	}
	for _, stale := range append(append([]string(nil), e.Cfg.LegacyExeNames...), e.Cfg.LegacyFiles...) {
		if stale != "" && !newSet[strings.ToLower(stale)] {
			_ = removePath(dir, stale)
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	total := int64(0)
	for _, entry := range entries {
		total += treeSize(filepath.Join(src, filepath.FromSlash(entry)))
	}
	// Uninstall.exe is a copy of the main executable.
	total += treeSize(srcExe)
	if total <= 0 {
		total = 1
	}
	report := func(label string, done, total int64) {
		if progress == nil {
			return
		}
		frac := float64(0)
		if total > 0 {
			frac = float64(done) / float64(total)
		}
		progress(Progress{Label: label, Done: done, Total: total, Fraction: frac})
	}

	var progressAt int64
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.EqualFold(entry, e.Cfg.AppExeName) {
			continue
		}
		srcPath := filepath.Join(src, filepath.FromSlash(entry))
		if _, err := os.Stat(srcPath); os.IsNotExist(err) {
			continue
		}
		if err := copyEntry(ctx, srcPath, dir, func(label string, n int64) {
			progressAt += n
			report(label, progressAt, total)
		}); err != nil {
			return err
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	dstExe := filepath.Join(dir, e.Cfg.AppExeName)
	if !sameFilePath(srcExe, dstExe) {
		if err := copyFileAtomic(ctx, srcExe, dstExe, 0o755, func(n int64) {
			progressAt += n
			report(e.Cfg.AppExeName, progressAt, total)
		}); err != nil {
			return err
		}
	} else {
		progressAt += treeSize(srcExe)
		report(e.Cfg.AppExeName, progressAt, total)
	}

	dstUninst := filepath.Join(dir, e.Cfg.UninstallExeName)
	if !sameFilePath(srcExe, dstUninst) {
		if err := copyFileAtomic(ctx, srcExe, dstUninst, 0o755, func(n int64) {
			progressAt += n
			report(e.Cfg.UninstallExeName, progressAt, total)
		}); err != nil {
			return err
		}
	}

	// List only the payload entries: MyGo's updater removes entries named by
	// this file that a newer archive lacks, so the installer-created
	// Uninstall.exe and the manifest itself must stay out of it.
	if err := WriteManifest(dir, entries); err != nil {
		return err
	}

	iconPath := e.iconPath(dir)
	if cached, _, err := e.syncHashedIcon(dir); err == nil && cached != "" {
		iconPath = cached
	}

	info := RegistryInfo{
		Dir:     dir,
		Exe:     dstExe,
		Icon:    iconPath,
		Version: e.Cfg.Version,
		SizeKB:  uint64(treeSize(dir) / 1024),
	}
	if err := e.Sys.InstallRegistry(info); err != nil {
		return err
	}
	if opts.AutoStartSet {
		silent := opts.AutoStart && opts.AutoStartSilent
		if err := e.Sys.SetAutoStart(dstExe, opts.AutoStart, silent); err != nil {
			return err
		}
	}
	notifyPaths := []string{dstExe, iconPath}
	if opts.Desktop {
		lnk, err := e.createShortcutWithIcon(ShortcutDesktop, dir, iconPath)
		if err != nil {
			return err
		}
		notifyPaths = append(notifyPaths, lnk)
	}
	if opts.StartMenu {
		lnk, err := e.createShortcutWithIcon(ShortcutStartMenu, dir, iconPath)
		if err != nil {
			return err
		}
		notifyPaths = append(notifyPaths, lnk)
	}
	if shell, ok := e.Sys.(IconCacheSystem); ok {
		shell.NotifyIconChange(notifyPaths...)
	}
	report("done", total, total)
	return nil
}

func (e *Engine) createShortcutWithIcon(kind ShortcutKind, dir, iconPath string) (string, error) {
	lnk, err := e.Sys.ShortcutPath(kind)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(lnk), 0o755); err != nil {
		return "", err
	}
	if err := e.Sys.CreateShortcut(lnk, filepath.Join(dir, e.Cfg.AppExeName), dir, iconPath, e.Cfg.DisplayName); err != nil {
		return "", err
	}
	return lnk, nil
}

// Uninstall removes managed files, legacy files, shortcuts, registry entries,
// autostart entries, and optionally user data directories.
func (e *Engine) Uninstall(ctx context.Context, opts Options, progress func(Progress)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := ValidateInstallDir(opts.Dir)
	if err != nil {
		return err
	}
	if !e.IsInstalled(dir) {
		return fmt.Errorf("%w: %s", ErrNotInstalled, dir)
	}
	manifest, _ := ReadManifest(dir)
	known := []string{ManifestName, "README.md", e.Cfg.AppExeName, e.Cfg.UninstallExeName}
	known = append(known, listCachedIconFiles(dir)...)
	known = append(known, e.Cfg.DefaultManifest...)
	known = append(known, e.Cfg.LegacyExeNames...)
	known = append(known, e.Cfg.LegacyFiles...)

	entries := make([]string, 0, len(manifest)+len(known))
	seen := make(map[string]bool)
	add := func(entry string) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return
		}
		key := strings.ToLower(entry)
		if !seen[key] {
			seen[key] = true
			entries = append(entries, entry)
		}
	}
	for _, k := range known {
		add(k)
	}
	for _, m := range manifest {
		add(m)
	}

	var firstErr error
	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if progress != nil {
			progress(Progress{Label: entry, Done: int64(i), Total: int64(len(entries)), Fraction: float64(i) / float64(len(entries))})
		}
		if err := removePathRetry(ctx, dir, entry, 40, 50*time.Millisecond); err != nil && firstErr == nil && !os.IsNotExist(err) {
			firstErr = err
		}
	}
	removeEmptyTree(dir)

	// Always clean shortcuts, registry, and autostart even if a file was locked externally.
	e.removeShortcuts()
	if err := e.Sys.RemoveRegistry(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := e.Sys.SetAutoStart(filepath.Join(dir, e.Cfg.AppExeName), false, false); err != nil && firstErr == nil {
		firstErr = err
	}
	if opts.RemoveUserData {
		for _, d := range e.Sys.UserDataDirs() {
			clean, err := ValidateInstallDir(d)
			if err != nil || strings.EqualFold(clean, dir) {
				continue
			}
			if err := os.RemoveAll(clean); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	if progress != nil {
		progress(Progress{Label: "done", Done: int64(len(entries)), Total: int64(len(entries)), Fraction: 1})
	}
	return firstErr
}

func (e *Engine) removeShortcuts() {
	for _, kind := range []ShortcutKind{ShortcutDesktop, ShortcutStartMenu} {
		if lnk, err := e.Sys.ShortcutPath(kind); err == nil {
			_ = os.Remove(lnk)
		}
	}
	for _, lnk := range e.Sys.LegacyShortcutPaths() {
		_ = os.Remove(lnk)
		_ = os.Remove(filepath.Dir(lnk)) // removes empty legacy Start Menu subfolder if applicable
	}
}

// WithinDir reports whether exe resides inside dir (case-insensitive on Windows).
func WithinDir(dir, exe string) bool {
	dir, exe = filepath.Clean(dir), filepath.Clean(exe)
	if runtime.GOOS == "windows" {
		dir, exe = strings.ToLower(dir), strings.ToLower(exe)
	}
	rel, err := filepath.Rel(dir, exe)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (e *Engine) moveRunningSelf(self, dir string) (string, error) {
	prefix := e.Cfg.InstallDirName
	if prefix == "" {
		prefix = "lite-app"
	}
	dirs := []string{os.TempDir(), filepath.Dir(filepath.Clean(dir))}
	var lastErr error
	for _, tempDir := range dirs {
		f, err := os.CreateTemp(tempDir, prefix+"-uninstall-*.exe")
		if err != nil {
			lastErr = err
			continue
		}
		tmp := f.Name()
		_ = f.Close()
		if err := os.Remove(tmp); err != nil {
			lastErr = err
			continue
		}
		if err := os.Rename(self, tmp); err != nil {
			_ = os.Remove(tmp)
			lastErr = err
			continue
		}
		return tmp, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no temp directory available")
	}
	return "", lastErr
}

// HandOffUninstall releases Windows file locks on a running uninstaller inside
// the install directory. Same-volume installs rename the running binary into temp
// (avoiding a 20+ MB copy); cross-volume installs fall back to --uninstall-worker.
func (e *Engine) HandOffUninstall(ctx context.Context, opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	dir, err := ValidateInstallDir(opts.Dir)
	if err != nil {
		return err
	}
	if !e.IsInstalled(dir) {
		return fmt.Errorf("%w: %s", ErrNotInstalled, dir)
	}
	self := uint32(os.Getpid())
	procs, err := e.Sys.RunningProcesses(e.watchedExePaths(dir))
	if err != nil {
		return err
	}
	var others []RunningProcess
	for _, p := range procs {
		if p.PID != self {
			others = append(others, p)
		}
	}
	if len(others) > 0 {
		return &ErrProcessesRunning{Processes: others}
	}
	if exe, err := e.executablePath(); err == nil && WithinDir(dir, exe) {
		if tmp, err := e.moveRunningSelf(exe, dir); err == nil {
			_ = os.Chdir(os.TempDir())
			err := e.Uninstall(ctx, opts, nil)
			if err != nil {
				if restoreErr := os.Rename(tmp, exe); restoreErr != nil {
					_ = e.Sys.ScheduleDelete(tmp)
				}
				return err
			}
			return e.Sys.ScheduleDelete(tmp)
		}
	}
	worker, err := e.Sys.CopySelfToTemp("uninstall")
	if err != nil {
		return err
	}
	args := []string{"--uninstall-worker", "--dir", dir, "--wait-pid", strconv.Itoa(os.Getpid())}
	if opts.Silent {
		args = append(args, "--silent")
	}
	if opts.RemoveUserData {
		args = append(args, "--remove-user-data")
	}
	if err := e.Sys.StartWorker(worker, args); err != nil {
		_ = os.Remove(worker)
		return err
	}
	return nil
}

// RunWorker executes the background uninstall cleanup and schedules deletion of the worker copy.
func (e *Engine) RunWorker(ctx context.Context, opts Options) error {
	if opts.WaitPID > 0 {
		e.Sys.WaitProcessExit(opts.WaitPID, 15*time.Second)
	}
	err := e.Uninstall(ctx, opts, nil)
	if self, exeErr := e.executablePath(); exeErr == nil {
		_ = e.Sys.ScheduleDelete(self)
	}
	return err
}

func sameFilePath(a, b string) bool {
	return strings.EqualFold(cleanInstallPath(a), cleanInstallPath(b))
}

func copyEntry(ctx context.Context, src, dstDir string, onBytes func(string, int64)) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	rel := filepath.Base(src)
	if info.IsDir() {
		return filepath.WalkDir(src, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			sub, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			target := filepath.Join(dstDir, rel, sub)
			if entry.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("unsupported file type: %s", path)
			}
			if sameFilePath(path, target) {
				return nil
			}
			return copyFileAtomic(ctx, path, target, info.Mode().Perm(), func(n int64) {
				onBytes(filepath.Base(path), n)
			})
		})
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported file type: %s", src)
	}
	target := filepath.Join(dstDir, rel)
	if sameFilePath(src, target) {
		return nil
	}
	return copyFileAtomic(ctx, src, target, info.Mode().Perm(), func(n int64) {
		onBytes(filepath.Base(src), n)
	})
}

func copyFileAtomic(ctx context.Context, src, dst string, mode os.FileMode, onBytes func(int64)) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".lite-copy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName)
		}
	}()
	buf := make([]byte, 256*1024)
	for {
		if cerr := ctx.Err(); cerr != nil {
			_ = tmp.Close()
			return cerr
		}
		n, readErr := in.Read(buf)
		if n > 0 {
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				_ = tmp.Close()
				return werr
			}
			if onBytes != nil {
				onBytes(int64(n))
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = tmp.Close()
			return readErr
		}
	}
	if cerr := tmp.Chmod(mode); cerr != nil && !errors.Is(cerr, os.ErrPermission) {
		_ = tmp.Close()
		return cerr
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(dst)
		err = os.Rename(tmpName, dst)
	}
	return err
}

func treeSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		if info.Mode().IsRegular() {
			return info.Size()
		}
		return 0
	}
	var total int64
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

func safeJoin(dir, entry string) (string, error) {
	entry = strings.ReplaceAll(entry, "\\", "/")
	clean := filepath.Clean(filepath.FromSlash(entry))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid entry %q", entry)
	}
	joined := filepath.Join(dir, clean)
	rel, err := filepath.Rel(dir, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("entry escapes install directory: %q", entry)
	}
	return joined, nil
}

func removePath(dir, entry string) error {
	path, err := safeJoin(dir, entry)
	if err != nil {
		return err
	}
	return os.RemoveAll(path)
}

func removePathRetry(ctx context.Context, dir, entry string, attempts int, delay time.Duration) error {
	var err error
	for i := 0; i < attempts; i++ {
		err = removePath(dir, entry)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		if i+1 < attempts {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return err
}

func removeEmptyTree(dir string) {
	var dirs []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
}
