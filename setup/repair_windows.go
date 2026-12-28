package setup

import "golang.org/x/sys/windows"

func publishUninstaller(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	// Without MOVEFILE_REPLACE_EXISTING, a concurrent creator wins unchanged.
	return windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH)
}
