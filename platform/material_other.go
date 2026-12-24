//go:build !windows

package platform

import "runtime"

func currentGOOS() string { return runtime.GOOS }

// WindowsBuildNumber returns 0 on non-Windows platforms.
func WindowsBuildNumber() uint32 { return 0 }
