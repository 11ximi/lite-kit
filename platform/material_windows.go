//go:build windows

package platform

import (
	"runtime"

	"golang.org/x/sys/windows"
)

func currentGOOS() string { return runtime.GOOS }

// WindowsBuildNumber returns the true Windows build number via RtlGetVersion,
// bypassing legacy manifest version lies. Returns 0 for Windows < 10.
func WindowsBuildNumber() uint32 {
	v := windows.RtlGetVersion()
	if v == nil || v.MajorVersion < 10 {
		return 0
	}
	return v.BuildNumber
}
