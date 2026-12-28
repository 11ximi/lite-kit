//go:build !windows

package setup

import "os"

func publishUninstaller(src, dst string) error {
	return os.Link(src, dst)
}
