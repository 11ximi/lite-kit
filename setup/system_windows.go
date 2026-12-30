//go:build windows

package setup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/11ximi/lite-kit/platform"
)

type windowsSystem struct {
	cfg Config
}

func defaultSystem(cfg Config) System { return windowsSystem{cfg: cfg} }

func (s windowsSystem) DefaultInstallDir() string {
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, windows.KF_FLAG_DEFAULT)
	if err != nil || base == "" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "Programs", s.cfg.InstallDirName)
}

func (s windowsSystem) ExistingInstallDir() string {
	keys := make([]struct{ path, value string }, 0, 1+len(s.cfg.LegacyUninstallIDs)+len(s.cfg.LegacyRegistryKeys))
	keys = append(keys, struct{ path, value string }{s.cfg.UninstallKey(), "InstallLocation"})
	for _, k := range s.cfg.LegacyUninstallKeys() {
		keys = append(keys, struct{ path, value string }{k, "InstallLocation"})
	}
	for _, k := range s.cfg.LegacyRegistryKeys {
		keys = append(keys, struct{ path, value string }{k, "InstallDir"})
	}
	for _, spec := range keys {
		k, err := registry.OpenKey(registry.CURRENT_USER, spec.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		dir, _, err := k.GetStringValue(spec.value)
		_ = k.Close()
		if err == nil && strings.TrimSpace(dir) != "" {
			return strings.TrimSpace(dir)
		}
	}
	return ""
}

func (s windowsSystem) UserDataDirs() []string {
	return DefaultUserDataDirs(s.cfg.DisplayName)
}

func (s windowsSystem) ShortcutPath(kind ShortcutKind) (string, error) {
	folder := windows.FOLDERID_Desktop
	if kind == ShortcutStartMenu {
		folder = windows.FOLDERID_Programs
	}
	dir, err := windows.KnownFolderPath(folder, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, s.cfg.DisplayName+".lnk"), nil
}

func (s windowsSystem) LegacyShortcutPaths() []string {
	var paths []string
	for _, folder := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_Programs} {
		dir, err := windows.KnownFolderPath(folder, windows.KF_FLAG_DEFAULT)
		if err != nil {
			continue
		}
		for _, name := range s.cfg.LegacyShortcutNames {
			if name != "" {
				paths = append(paths, filepath.Join(dir, name))
			}
		}
	}
	if s.cfg.StartMenuSubdir {
		if programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_DEFAULT); err == nil {
			sub := filepath.Join(programs, s.cfg.DisplayName)
			paths = append(paths,
				filepath.Join(sub, s.cfg.DisplayName+".lnk"),
				filepath.Join(sub, "卸载 "+s.cfg.DisplayName+".lnk"),
				filepath.Join(sub, "Uninstall "+s.cfg.DisplayName+".lnk"),
			)
		}
	}
	return paths
}

func (s windowsSystem) RunningProcesses(paths []string) ([]RunningProcess, error) {
	want := make(map[string]bool, len(paths))
	names := make(map[string]bool, len(paths))
	for _, p := range paths {
		clean := strings.ToLower(filepath.Clean(p))
		want[clean] = true
		names[strings.ToLower(filepath.Base(clean))] = true
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	self := windows.GetCurrentProcessId()
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var found []RunningProcess
	err = windows.Process32First(snap, &entry)
	for err == nil {
		pid := entry.ProcessID
		name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
		if pid != self && names[name] {
			if full, ok := processImagePath(pid); ok && want[strings.ToLower(filepath.Clean(full))] {
				found = append(found, RunningProcess{PID: pid, Path: full})
			}
		}
		err = windows.Process32Next(snap, &entry)
	}
	if err != nil && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return found, nil
	}
	return found, nil
}

func processImagePath(pid uint32) (string, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", false
	}
	return windows.UTF16ToString(buf[:size]), true
}

func (s windowsSystem) InstallRegistry(info RegistryInfo) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, s.cfg.UninstallKey(), registry.WRITE)
	if err != nil {
		return err
	}
	defer k.Close()
	icon := info.Icon
	if icon == "" {
		icon = info.Exe
	}
	uninstExe := filepath.Join(info.Dir, s.cfg.UninstallExeName)
	values := map[string]string{
		"DisplayName":          s.cfg.DisplayName,
		"DisplayVersion":       info.Version,
		"Publisher":            s.cfg.Publisher,
		"InstallLocation":      info.Dir,
		"DisplayIcon":          icon,
		"UninstallString":      `"` + uninstExe + `"`,
		"QuietUninstallString": `"` + uninstExe + `" --silent`,
	}
	for name, value := range values {
		if err := k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	size := info.SizeKB
	if size > uint64(^uint32(0)) {
		size = uint64(^uint32(0))
	}
	_ = k.SetDWordValue("EstimatedSize", uint32(size))
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	for _, legacy := range append(s.cfg.LegacyUninstallKeys(), s.cfg.LegacyRegistryKeys...) {
		_ = registry.DeleteKey(registry.CURRENT_USER, legacy)
	}
	return nil
}

func (s windowsSystem) UpdateRegistryIcon(iconPath string) error {
	if strings.TrimSpace(iconPath) == "" {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, s.cfg.UninstallKey(), registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	defer k.Close()
	return k.SetStringValue("DisplayIcon", iconPath)
}

func (s windowsSystem) RemoveRegistry() error {
	keys := []string{s.cfg.UninstallKey()}
	keys = append(keys, s.cfg.LegacyUninstallKeys()...)
	keys = append(keys, s.cfg.LegacyRegistryKeys...)
	var firstErr error
	for _, key := range keys {
		if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s windowsSystem) ReadAutoStart() (bool, bool) {
	return platform.ReadAutoStart(s.cfg.DisplayName, s.cfg.AutoStartSilentFlag)
}

func (s windowsSystem) SetAutoStart(exe string, enabled, silent bool) error {
	var args []string
	if silent && s.cfg.AutoStartSilentFlag != "" {
		args = append(args, s.cfg.AutoStartSilentFlag)
	}
	return platform.SetAutoStart(s.cfg.DisplayName, exe, enabled, args...)
}

var (
	ole32              = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInst   = ole32.NewProc("CoCreateInstance")
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify = shell32.NewProc("SHChangeNotify")
)

const (
	shcneUpdateItem   = 0x00002000
	shcneAssocChanged = 0x08000000
	shcnfIDList       = 0x0000
	shcnfPathW        = 0x0005
	shcnfFlushNoWait  = 0x2000
)

func (s windowsSystem) NotifyIconChange(paths ...string) {
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if ptr, err := windows.UTF16PtrFromString(p); err == nil {
			_, _, _ = procSHChangeNotify.Call(
				shcneUpdateItem,
				shcnfPathW|shcnfFlushNoWait,
				uintptr(unsafe.Pointer(ptr)),
				0,
			)
		}
	}
	_, _, _ = procSHChangeNotify.Call(
		shcneAssocChanged,
		shcnfIDList|shcnfFlushNoWait,
		0,
		0,
	)
}

var (
	clsidShellLink = windows.GUID{Data1: 0x00021401, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW  = windows.GUID{Data1: 0x000214F9, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile = windows.GUID{Data1: 0x0000010b, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

func comVtable(obj unsafe.Pointer, index int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(index)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

func (s windowsSystem) CreateShortcut(lnk, target, workDir, iconPath, description string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initErr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	if initErr == nil || initErr == syscall.Errno(1) {
		defer windows.CoUninitialize()
	} else if initErr != syscall.Errno(0x80010106) {
		return initErr
	}
	var link unsafe.Pointer
	hr, _, _ := procCoCreateInst.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)),
	)
	if int32(hr) < 0 || link == nil {
		return fmt.Errorf("CoCreateInstance(ShellLink): 0x%08x", uint32(hr))
	}
	release := func(obj unsafe.Pointer) {
		if obj != nil {
			comVtable(obj, 2)
		}
	}
	defer release(link)
	str := func(v string) (*uint16, error) { return windows.UTF16PtrFromString(v) }
	targetPtr, err := str(target)
	if err != nil {
		return err
	}
	if hr := comVtable(link, 20, uintptr(unsafe.Pointer(targetPtr))); int32(hr) < 0 {
		return fmt.Errorf("IShellLink.SetPath: 0x%08x", uint32(hr))
	}
	if workPtr, err := str(workDir); err == nil {
		_ = comVtable(link, 9, uintptr(unsafe.Pointer(workPtr)))
	}
	if descPtr, err := str(description); err == nil {
		_ = comVtable(link, 7, uintptr(unsafe.Pointer(descPtr)))
	}
	if iconPath == "" {
		iconPath = target
	}
	if iconPtr, err := str(iconPath); err == nil {
		_ = comVtable(link, 17, uintptr(unsafe.Pointer(iconPtr)), 0)
	}
	var persist unsafe.Pointer
	hr = comVtable(link, 0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&persist)))
	if int32(hr) < 0 || persist == nil {
		return fmt.Errorf("QueryInterface(IPersistFile): 0x%08x", uint32(hr))
	}
	defer release(persist)
	lnkPtr, err := str(lnk)
	if err != nil {
		return err
	}
	if hr := comVtable(persist, 6, uintptr(unsafe.Pointer(lnkPtr)), 1); int32(hr) < 0 {
		return fmt.Errorf("IPersistFile.Save: 0x%08x", uint32(hr))
	}
	return nil
}

func (s windowsSystem) Launch(exe, dir string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	return cmd.Start()
}

func (s windowsSystem) CopySelfToTemp(tag string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	in, err := os.Open(self)
	if err != nil {
		return "", err
	}
	defer in.Close()
	prefix := s.cfg.InstallDirName
	if prefix == "" {
		prefix = "lite-app"
	}
	f, err := os.CreateTemp(os.TempDir(), prefix+"-"+tag+"-*.exe")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := io.Copy(f, in); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}

func (s windowsSystem) StartWorker(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func (s windowsSystem) WaitProcessExit(pid int, timeout time.Duration) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_, _ = windows.WaitForSingleObject(h, uint32(timeout/time.Millisecond))
}

func (s windowsSystem) ScheduleDelete(path string) error {
	if p, err := windows.UTF16PtrFromString(path); err == nil {
		_ = windows.MoveFileEx(p, nil, 4) // MOVEFILE_DELAY_UNTIL_REBOOT
	}
	clean := strings.ReplaceAll(path, `"`, "")
	script := `ping -n 3 127.0.0.1 >nul & del /f /q "` + clean + `"`
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
		CmdLine:       `cmd.exe /d /s /c "` + script + `"`,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
