//go:build windows

package platform

import (
	"syscall"

	"golang.org/x/sys/windows"
)

var (
	kernel32Memory               = windows.NewLazySystemDLL("kernel32.dll")
	procSetProcessWorkingSetEx   = kernel32Memory.NewProc("SetProcessWorkingSetSizeEx")
	procSetProcessWorkingSetSize = kernel32Memory.NewProc("SetProcessWorkingSetSize")
)

// trimWorkingSet asks Windows to trim unused pages from the current process
// working set using -1/-1, falling back to SetProcessWorkingSetSize on older builds.
func trimWorkingSet() {
	handle := windows.CurrentProcess()
	allOnes := ^uintptr(0)
	if err := procSetProcessWorkingSetEx.Find(); err == nil {
		_, _, _ = procSetProcessWorkingSetEx.Call(uintptr(handle), allOnes, allOnes, 0)
		return
	}
	if err := procSetProcessWorkingSetSize.Find(); err == nil {
		_, _, _ = procSetProcessWorkingSetSize.Call(uintptr(handle), allOnes, allOnes)
	}
	_ = syscall.Errno(0)
}
