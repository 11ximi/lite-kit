//go:build !windows

package platform

// ReadAutoStart reports false on non-Windows platforms.
func ReadAutoStart(valueName, silentFlag string) (enabled, silent bool) {
	return false, false
}

// SetAutoStart returns ErrUnsupportedPlatform on non-Windows platforms.
func SetAutoStart(valueName, exePath string, enabled bool, extraArgs ...string) error {
	return ErrUnsupportedPlatform
}
