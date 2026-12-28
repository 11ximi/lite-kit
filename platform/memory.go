// Package platform provides OS-level runtime utilities shared across lite-* desktop apps.
package platform

import (
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

// DefaultIdleTrimDelay waits past MyGo's internal idle GPU resource release window
// before trimming Go heap and OS working-set pages.
const DefaultIdleTrimDelay = 2500 * time.Millisecond

const (
	// DefaultTrayGCPercent is the tighter GC target used by tray-resident lite-* apps.
	DefaultTrayGCPercent = 40
	// DefaultTrayMemoryLimit is the default 32 MiB Go runtime soft memory limit for
	// lightweight tray-resident desktop utilities.
	DefaultTrayMemoryLimit int64 = 32 << 20
)

// ConfigureTrayMemory tunes the Go GC target and soft memory limit for
// tray-resident lite-* desktop shells. Non-positive values fall back to
// DefaultTrayGCPercent and DefaultTrayMemoryLimit. It returns the previous
// GC percent and memory limit so callers or tests can restore them.
func ConfigureTrayMemory(gcPercent int, softLimitBytes int64) (prevGC int, prevLimit int64) {
	if gcPercent <= 0 {
		gcPercent = DefaultTrayGCPercent
	}
	if softLimitBytes <= 0 {
		softLimitBytes = DefaultTrayMemoryLimit
	}
	prevGC = debug.SetGCPercent(gcPercent)
	prevLimit = debug.SetMemoryLimit(softLimitBytes)
	return prevGC, prevLimit
}

// TrimProcessMemory returns unused Go heap pages and requests OS working-set
// trimming where supported (Windows).
func TrimProcessMemory() {
	runtime.GC()
	debug.FreeOSMemory()
	trimWorkingSet()
}

// IdleTrimmer schedules a debounced memory trim when a window hides or blurs,
// and cancels it if the window becomes active again before the delay expires.
type IdleTrimmer struct {
	delay      time.Duration
	shouldTrim func() bool
	trim       func()

	mu     sync.Mutex
	timer  *time.Timer
	closed bool
}

// NewIdleTrimmer creates a debounced trimmer. If delay <= 0, DefaultIdleTrimDelay is used.
func NewIdleTrimmer(delay time.Duration, shouldTrim func() bool) *IdleTrimmer {
	if delay <= 0 {
		delay = DefaultIdleTrimDelay
	}
	return &IdleTrimmer{
		delay:      delay,
		shouldTrim: shouldTrim,
		trim:       TrimProcessMemory,
	}
}

// Schedule resets the countdown for the next trim. No-op after Close.
func (t *IdleTrimmer) Schedule() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if t.timer != nil {
		t.timer.Stop()
	}
	t.timer = time.AfterFunc(t.delay, func() {
		t.mu.Lock()
		closed := t.closed
		t.mu.Unlock()
		if closed {
			return
		}
		if t.shouldTrim != nil && !t.shouldTrim() {
			return
		}
		t.trim()
	})
}

// Cancel aborts any pending trim.
func (t *IdleTrimmer) Cancel() {
	t.mu.Lock()
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.mu.Unlock()
}

// Close cancels pending trims and prevents future schedules.
func (t *IdleTrimmer) Close() {
	t.mu.Lock()
	t.closed = true
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.mu.Unlock()
}
