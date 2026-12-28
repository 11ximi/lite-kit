package platform

import (
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"
)

func TestFormatAndParseAutoStart(t *testing.T) {
	cmd, err := FormatAutoStartCommand(`C:\Users\me\AppData\Local\Programs\LiteWsl\LiteWsl.exe`, DefaultSilentFlag)
	if err != nil {
		t.Fatal(err)
	}
	want := `"C:\Users\me\AppData\Local\Programs\LiteWsl\LiteWsl.exe" --minimized`
	if cmd != want {
		t.Fatalf("got %q, want %q", cmd, want)
	}
	if !ParseAutoStartSilent(cmd, "") {
		t.Fatal("expected silent flag to be detected")
	}
	if ParseAutoStartSilent(`"C:\App\LiteMusic.exe"`, "") {
		t.Fatal("expected silent flag to be false without --minimized")
	}
	if _, err := FormatAutoStartCommand("   "); err == nil {
		t.Fatal("expected error for empty exe path")
	}
}

func TestIdleTrimmerDebounceAndClose(t *testing.T) {
	var runs atomic.Int32
	done := make(chan struct{}, 2)
	trimmer := NewIdleTrimmer(20*time.Millisecond, func() bool { return true })
	trimmer.trim = func() {
		runs.Add(1)
		done <- struct{}{}
	}
	trimmer.Schedule()
	trimmer.Cancel()
	time.Sleep(35 * time.Millisecond)
	if runs.Load() != 0 {
		t.Fatalf("canceled trimmer fired %d times", runs.Load())
	}

	trimmer.Schedule()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected trimmer to fire")
	}
	if runs.Load() != 1 {
		t.Fatalf("expected 1 run, got %d", runs.Load())
	}

	trimmer.Close()
	trimmer.Schedule()
	time.Sleep(35 * time.Millisecond)
	if runs.Load() != 1 {
		t.Fatalf("closed trimmer fired again: %d", runs.Load())
	}
}

func TestSupportsSystemMaterialFor(t *testing.T) {
	if !SupportsSystemMaterialFor("darwin", 0) {
		t.Fatal("macOS should support system material")
	}
	if SupportsSystemMaterialFor("linux", 0) {
		t.Fatal("Linux should not report system material")
	}
	if SupportsSystemMaterialFor("windows", 19045) || SupportsSystemMaterialFor("windows", 22000) {
		t.Fatal("Win10 and Win11 21H2 should not report system material")
	}
	if !SupportsSystemMaterialFor("windows", 22621) || !SupportsSystemMaterialFor("windows", 26100) {
		t.Fatal("Win11 22H2+ should support system material")
	}
}

func TestHasSilentAndMinimizedFlag(t *testing.T) {
	if !HasMinimizedFlag([]string{"--demo", "--minimized"}) {
		t.Fatal("expected --minimized to match")
	}
	if !HasMinimizedFlag([]string{"  --MINIMIZED  "}) {
		t.Fatal("expected case-insensitive trimmed match")
	}
	if HasMinimizedFlag([]string{"--minimized=true", "--other"}) {
		t.Fatal("unexpected match for non-exact token")
	}
	if !HasSilentFlag([]string{"--tray"}, "--tray") {
		t.Fatal("expected custom silent flag to match")
	}
}

func TestConfigureTrayMemory(t *testing.T) {
	prevGC, prevLimit := ConfigureTrayMemory(0, 0)
	defer func() {
		debug.SetGCPercent(prevGC)
		debug.SetMemoryLimit(prevLimit)
	}()
	nextGC, nextLimit := ConfigureTrayMemory(50, 64<<20)
	if nextGC != DefaultTrayGCPercent {
		t.Fatalf("expected GC percent %d, got %d", DefaultTrayGCPercent, nextGC)
	}
	if nextLimit != DefaultTrayMemoryLimit {
		t.Fatalf("expected memory limit %d, got %d", DefaultTrayMemoryLimit, nextLimit)
	}
}
