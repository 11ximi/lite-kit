package platform

import (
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
