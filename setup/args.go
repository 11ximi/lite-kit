package setup

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Mode distinguishes normal app launch from setup/uninstall entry points.
type Mode int

const (
	ModeNone Mode = iota
	ModeInstall
	ModeUninstall
	ModeUninstallWorker
)

// Options controls an install, uninstall, or background uninstall worker run.
type Options struct {
	Mode               Mode
	Source             string
	Dir                string
	Silent             bool
	Desktop            bool
	DesktopSet         bool
	StartMenu          bool
	StartMenuSet       bool
	AutoStart          bool
	AutoStartSet       bool
	AutoStartSilent    bool
	AutoStartSilentSet bool
	RemoveUserData     bool
	WaitPID            int
}

// Parse extracts installer/uninstaller arguments from args.
// When no mode flag is present, ok is false and the application launches normally.
func Parse(args []string) (opts Options, ok bool, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, val, hasVal := strings.Cut(arg, "=")
		next := func() (string, error) {
			if hasVal {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("missing value for %s", name)
			}
			i++
			return args[i], nil
		}
		switch name {
		case "--setup":
			opts.Mode, ok = ModeInstall, true
		case "--uninstall":
			opts.Mode, ok = ModeUninstall, true
		case "--uninstall-worker":
			opts.Mode, ok = ModeUninstallWorker, true
		case "--source":
			v, err := next()
			if err != nil {
				return Options{}, true, err
			}
			opts.Source = v
		case "--dir":
			v, err := next()
			if err != nil {
				return Options{}, true, err
			}
			opts.Dir = v
		case "--silent":
			opts.Silent = true
		case "--desktop":
			opts.Desktop, opts.DesktopSet = true, true
		case "--no-desktop":
			opts.Desktop, opts.DesktopSet = false, true
		case "--start-menu":
			opts.StartMenu, opts.StartMenuSet = true, true
		case "--no-start-menu":
			opts.StartMenu, opts.StartMenuSet = false, true
		case "--autostart":
			opts.AutoStart, opts.AutoStartSet = true, true
		case "--no-autostart":
			opts.AutoStart, opts.AutoStartSet = false, true
		case "--autostart-silent":
			opts.AutoStartSilent, opts.AutoStartSilentSet = true, true
		case "--no-autostart-silent":
			opts.AutoStartSilent, opts.AutoStartSilentSet = false, true
		case "--remove-user-data", "--remove-data":
			opts.RemoveUserData = true
		case "--wait-pid":
			v, err := next()
			if err != nil {
				return Options{}, true, err
			}
			pid, err := strconv.Atoi(v)
			if err != nil || pid <= 0 {
				return Options{}, true, fmt.Errorf("invalid --wait-pid %q", v)
			}
			opts.WaitPID = pid
		default:
			// Leave unrecognized arguments for the host application.
		}
	}
	if !ok {
		return Options{}, false, nil
	}
	if opts.Mode == ModeInstall {
		if !opts.StartMenuSet {
			opts.StartMenu = true
		}
		if !opts.DesktopSet {
			opts.Desktop = !opts.Silent
		}
	}
	return opts, true, nil
}

// IsUninstallerName reports whether executable name is the installed Uninstall.exe copy.
func IsUninstallerName(name string) bool {
	return IsUninstallerNameFor(name, DefaultUninstallExeName)
}

// IsUninstallerNameFor checks against a custom uninstaller executable filename.
func IsUninstallerNameFor(name, uninstallExeName string) bool {
	if strings.TrimSpace(uninstallExeName) == "" {
		uninstallExeName = DefaultUninstallExeName
	}
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	return strings.EqualFold(filepath.Base(name), uninstallExeName)
}
