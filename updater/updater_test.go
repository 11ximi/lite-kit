package updater

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProvider struct {
	enabled    bool
	rolledBack string
	checkFn    func(context.Context) (*Candidate, error)
}

func (f *fakeProvider) Enabled() bool                                 { return f.enabled }
func (f *fakeProvider) RolledBack() string                            { return f.rolledBack }
func (f *fakeProvider) Check(ctx context.Context) (*Candidate, error) { return f.checkFn(ctx) }

func TestControllerCheckDownloadBusyDeferAndResume(t *testing.T) {
	busy := true
	relaunched := false
	foundCh := make(chan Snapshot, 1)

	prov := &fakeProvider{
		enabled:    true,
		rolledBack: "0.4.9",
		checkFn: func(ctx context.Context) (*Candidate, error) {
			return &Candidate{
				Version: "v0.5.0",
				Notes:   "release notes",
				Install: func(ctx context.Context, progress func(done, total int64)) error {
					progress(50, 100)
					progress(100, 100)
					return nil
				},
			}, nil
		},
	}

	ctrl := New(Options{
		Provider:         prov,
		AutoCheck:        true,
		AutoInstall:      true,
		ProgressThrottle: -1, // deliver all progress in test
		RunAsync:         func(fn func()) { fn() },
		IsBusy:           func() bool { return busy },
		OnFound:          func(s Snapshot) { foundCh <- s },
		OnRelaunch:       func() { relaunched = true },
	})

	if ctrl.Snapshot().RolledBack != "0.4.9" {
		t.Fatalf("expected RolledBack 0.4.9, got %q", ctrl.Snapshot().RolledBack)
	}

	ctrl.Check(true)
	select {
	case s := <-foundCh:
		if s.Version != "0.5.0" {
			t.Fatalf("expected stripped version 0.5.0, got %q", s.Version)
		}
	default:
		t.Fatal("expected OnFound callback")
	}

	// AutoInstall downloaded and deferred relaunch because busy == true.
	if got := ctrl.Snapshot().State; got != StateWaiting {
		t.Fatalf("expected StateWaiting while busy, got %v", got)
	}
	if relaunched {
		t.Fatal("must not relaunch while busy")
	}

	busy = false
	ctrl.ResumeAuto()
	if !relaunched {
		t.Fatal("expected relaunch after ResumeAuto when idle")
	}
}

func TestControllerGenerationIsolationAfterClose(t *testing.T) {
	gate := make(chan struct{})
	var errCount atomic.Int32
	prov := &fakeProvider{
		enabled: true,
		checkFn: func(ctx context.Context) (*Candidate, error) {
			<-gate
			return nil, errors.New("late failure")
		},
	}
	ctrl := New(Options{
		Provider: prov,
		OnError:  func(Snapshot) { errCount.Add(1) },
	})
	ctrl.Check(true)
	ctrl.Close()
	close(gate)
	time.Sleep(20 * time.Millisecond)
	if errCount.Load() != 0 {
		t.Fatal("late result after Close must be ignored")
	}
}

func TestControllerStartLoopExitsOnCancel(t *testing.T) {
	var checks atomic.Int32
	checked := make(chan struct{}, 2)
	prov := &fakeProvider{
		enabled: true,
		checkFn: func(ctx context.Context) (*Candidate, error) {
			checks.Add(1)
			select {
			case checked <- struct{}{}:
			default:
			}
			return nil, nil
		},
	}
	ctrl := New(Options{
		Provider:        prov,
		AutoCheck:       true,
		FirstCheckDelay: 5 * time.Millisecond,
		CheckInterval:   10 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	ctrl.Start(ctx)
	select {
	case <-checked:
	case <-time.After(time.Second):
		t.Fatal("expected first periodic check")
	}
	cancel()
	ctrl.Close()
	after := checks.Load()
	time.Sleep(30 * time.Millisecond)
	if checks.Load() != after {
		t.Fatal("periodic loop continued after cancel/close")
	}
}
