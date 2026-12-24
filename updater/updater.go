// Package updater provides a framework-agnostic, generation-isolated auto-update
// state machine suitable for retained-mode desktop UIs.
package updater

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	DefaultFirstCheckDelay  = 15 * time.Second
	DefaultCheckInterval    = 6 * time.Hour
	DefaultCheckTimeout     = 90 * time.Second
	DefaultInstallTimeout   = 30 * time.Minute
	DefaultProgressThrottle = 100 * time.Millisecond
)

// Candidate represents an available signed update returned by Provider.Check.
type Candidate struct {
	Version string
	Notes   string
	PageURL string
	Install func(ctx context.Context, progress func(downloaded, total int64)) error
}

// Provider abstracts mygo.Updater so the state machine stays zero-dependency
// and fully deterministic under unit tests.
type Provider interface {
	Enabled() bool
	Check(ctx context.Context) (*Candidate, error)
	RolledBack() string
}

// State is the lifecycle stage of an update cycle.
type State int

const (
	StateIdle State = iota
	StateUnsupported
	StateChecking
	StateUpToDate
	StateAvailable
	StateDownloading
	StateReady
	StateWaiting
	StateError
)

// Snapshot is an immutable view of the updater state delivered to UI listeners.
type Snapshot struct {
	State      State
	Version    string
	Notes      string
	PageURL    string
	Progress   float64 // -1 when total is unknown, otherwise [0, 1]
	Downloaded int64
	Total      int64
	Manual     bool
	Auto       bool
	RolledBack string
	CheckedAt  time.Time
	Err        error
}

// Options configures a Controller.
type Options struct {
	Provider         Provider
	AutoCheck        bool
	AutoInstall      bool
	FirstCheckDelay  time.Duration
	CheckInterval    time.Duration // <= 0 disables periodic re-checks after the first check
	CheckTimeout     time.Duration
	InstallTimeout   time.Duration
	ProgressThrottle time.Duration

	// Dispatch marshals state mutations and callbacks onto the UI thread.
	// When nil, callbacks run inline (convenient for synchronous tests).
	Dispatch func(func())
	// RunAsync launches background network operations. Defaults to `go fn()`.
	RunAsync func(func())
	// IsBusy reports whether the app has active work (audio playback, WSL task, etc.)
	// that should defer an automatic restart until ResumeAuto is called.
	IsBusy func() bool
	// DeferDownloadWhenBusy also defers automatic downloads (not just relaunch)
	// while IsBusy() returns true, useful for disk/IO-intensive background tasks.
	DeferDownloadWhenBusy bool

	// UI / integration hooks (all invoked via Dispatch).
	OnChange    func(Snapshot)
	OnFound     func(Snapshot)
	OnError     func(Snapshot)
	OnInstalled func(Snapshot)
	OnRelaunch  func()
}

// Controller drives background and manual update checks, signed downloads,
// and busy-safe restarts with strict generation isolation.
type Controller struct {
	opts Options

	mu          sync.Mutex
	snap        Snapshot
	pending     *Candidate
	op          string
	gen         uint64
	active      bool
	relaunching bool
	autoCheck   bool
	autoInstall bool
	loopCancel  context.CancelFunc
}

// New constructs an active Controller. Call Start(ctx) when the app is ready.
func New(opts Options) *Controller {
	if opts.FirstCheckDelay == 0 {
		opts.FirstCheckDelay = DefaultFirstCheckDelay
	}
	if opts.CheckTimeout <= 0 {
		opts.CheckTimeout = DefaultCheckTimeout
	}
	if opts.InstallTimeout <= 0 {
		opts.InstallTimeout = DefaultInstallTimeout
	}
	if opts.ProgressThrottle == 0 {
		opts.ProgressThrottle = DefaultProgressThrottle
	}
	if opts.RunAsync == nil {
		opts.RunAsync = func(fn func()) { go fn() }
	}
	c := &Controller{
		opts:        opts,
		active:      true,
		autoCheck:   opts.AutoCheck,
		autoInstall: opts.AutoInstall,
	}
	if opts.Provider != nil {
		c.snap.RolledBack = strings.TrimSpace(opts.Provider.RolledBack())
	}
	if opts.Provider == nil || !opts.Provider.Enabled() {
		c.snap.State = StateUnsupported
	}
	return c
}

// Snapshot returns the latest immutable updater state.
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

// AutoCheck reports whether background update checking is enabled.
func (c *Controller) AutoCheck() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autoCheck
}

// AutoInstall reports whether discovered updates download and apply automatically.
func (c *Controller) AutoInstall() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autoInstall
}

// SetAutoCheck toggles background update checks.
func (c *Controller) SetAutoCheck(enabled bool) {
	c.mu.Lock()
	c.autoCheck = enabled
	c.mu.Unlock()
}

// SetAutoInstall toggles automatic download/install/relaunch.
// Enabling it while an update is already available or ready continues immediately.
func (c *Controller) SetAutoInstall(enabled bool) {
	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return
	}
	c.autoInstall = enabled
	state := c.snap.State
	if !enabled {
		if state == StateWaiting {
			c.snap.State = StateReady
			c.snap.Auto = false
		} else if c.snap.Auto {
			c.snap.Auto = false
		}
		snap := c.snap
		c.mu.Unlock()
		c.emitChange(snap)
		return
	}
	c.mu.Unlock()
	c.continueAutomatic()
}

// Start begins the background check timer (canceled when ctx is done or Close is called).
func (c *Controller) Start(ctx context.Context) {
	c.mu.Lock()
	if !c.active || c.snap.State == StateUnsupported {
		snap := c.snap
		c.mu.Unlock()
		c.dispatch(func() { c.emitChange(snap) })
		return
	}
	if c.loopCancel != nil {
		c.mu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	c.loopCancel = cancel
	delay := c.opts.FirstCheckDelay
	interval := c.opts.CheckInterval
	c.mu.Unlock()

	c.opts.RunAsync(func() {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-loopCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		c.backgroundTick()
		if interval <= 0 {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				c.backgroundTick()
			}
		}
	})
}

func (c *Controller) backgroundTick() {
	c.dispatch(func() {
		c.mu.Lock()
		run := c.active && c.autoCheck
		c.mu.Unlock()
		if run {
			c.Check(false)
		}
	})
}

// Close stops background loops and invalidates any in-flight check or download.
func (c *Controller) Close() {
	c.mu.Lock()
	c.active = false
	c.gen++
	c.pending = nil
	c.op = ""
	cancel := c.loopCancel
	c.loopCancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Check queries the provider for a newer release.
// Manual checks report errors and up-to-date status; background checks stay silent on failure.
func (c *Controller) Check(manual bool) {
	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return
	}
	if c.opts.Provider == nil || !c.opts.Provider.Enabled() {
		c.snap.State = StateUnsupported
		snap := c.snap
		c.mu.Unlock()
		if manual {
			c.emitChange(snap)
		}
		return
	}
	if c.op != "" || c.snap.State == StateReady || c.snap.State == StateWaiting || c.snap.State == StateAvailable {
		c.mu.Unlock()
		return
	}
	c.op = "check"
	c.gen++
	gen := c.gen
	c.pending = nil
	c.snap.State = StateChecking
	c.snap.Manual = manual
	c.snap.Err = nil
	c.snap.Progress = 0
	c.snap.Downloaded = 0
	c.snap.Total = 0
	snap := c.snap
	provider := c.opts.Provider
	timeout := c.opts.CheckTimeout
	c.mu.Unlock()

	c.emitChange(snap)

	c.opts.RunAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cand, err := provider.Check(ctx)

		c.dispatch(func() {
			c.mu.Lock()
			if !c.active || c.gen != gen {
				c.mu.Unlock()
				return
			}
			c.op = ""
			if err != nil {
				if manual {
					c.snap.State = StateError
					c.snap.Err = err
				} else {
					c.snap.State = StateIdle
					c.snap.Err = nil
				}
				snap := c.snap
				c.mu.Unlock()
				c.emitChange(snap)
				if manual && c.opts.OnError != nil {
					c.opts.OnError(snap)
				}
				return
			}
			c.snap.CheckedAt = time.Now()
			if cand == nil {
				if manual {
					c.snap.State = StateUpToDate
				} else {
					c.snap.State = StateIdle
				}
				c.snap.Err = nil
				snap := c.snap
				c.mu.Unlock()
				c.emitChange(snap)
				return
			}
			cand.Version = strings.TrimPrefix(strings.TrimSpace(cand.Version), "v")
			c.pending = cand
			c.snap.State = StateAvailable
			c.snap.Version = cand.Version
			c.snap.Notes = cand.Notes
			c.snap.PageURL = cand.PageURL
			c.snap.Err = nil
			snap := c.snap
			autoInstall := c.autoInstall
			c.mu.Unlock()

			c.emitChange(snap)
			if c.opts.OnFound != nil {
				c.opts.OnFound(snap)
			}
			if autoInstall {
				if c.opts.DeferDownloadWhenBusy && c.opts.IsBusy != nil && c.opts.IsBusy() {
					c.mu.Lock()
					c.snap.Auto = true
					snap := c.snap
					c.mu.Unlock()
					c.emitChange(snap)
					return
				}
				c.startDownload(manual, true)
			}
		})
	})
}

// Download starts downloading and installing the pending update candidate.
func (c *Controller) Download() {
	c.startDownload(true, false)
}

func (c *Controller) startDownload(manual, auto bool) {
	c.mu.Lock()
	canStart := c.snap.State == StateAvailable || (c.snap.State == StateError && c.pending != nil)
	if !c.active || c.op != "" || !canStart || c.pending == nil || c.pending.Install == nil {
		c.mu.Unlock()
		return
	}
	cand := c.pending
	c.op = "download"
	c.gen++
	gen := c.gen
	c.snap.State = StateDownloading
	c.snap.Manual = manual
	c.snap.Auto = auto
	c.snap.Err = nil
	c.snap.Progress = -1
	c.snap.Downloaded = 0
	c.snap.Total = 0
	snap := c.snap
	timeout := c.opts.InstallTimeout
	throttle := c.opts.ProgressThrottle
	c.mu.Unlock()

	c.emitChange(snap)

	c.opts.RunAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		var lastEmit time.Time
		err := cand.Install(ctx, func(done, total int64) {
			ratio := progressRatio(done, total)
			now := time.Now()
			if throttle > 0 && !lastEmit.IsZero() && now.Sub(lastEmit) < throttle && ratio < 1 {
				return
			}
			lastEmit = now
			c.dispatch(func() {
				c.mu.Lock()
				if !c.active || c.gen != gen || c.op != "download" {
					c.mu.Unlock()
					return
				}
				c.snap.Downloaded = done
				c.snap.Total = total
				c.snap.Progress = ratio
				snap := c.snap
				c.mu.Unlock()
				c.emitChange(snap)
			})
		})

		c.dispatch(func() {
			c.mu.Lock()
			if !c.active || c.gen != gen {
				c.mu.Unlock()
				return
			}
			c.op = ""
			if err != nil {
				c.snap.State = StateError
				c.snap.Auto = false
				c.snap.Progress = 0
				c.snap.Downloaded = 0
				c.snap.Total = 0
				c.snap.Err = err
				snap := c.snap
				c.mu.Unlock()
				c.emitChange(snap)
				if manual && c.opts.OnError != nil {
					c.opts.OnError(snap)
				}
				return
			}
			c.pending = nil
			c.snap.State = StateReady
			c.snap.Progress = 1
			c.snap.Downloaded = 0
			c.snap.Total = 0
			c.snap.Err = nil
			snap := c.snap
			autoInstall := c.autoInstall
			c.mu.Unlock()

			c.emitChange(snap)
			if manual && c.opts.OnInstalled != nil {
				c.opts.OnInstalled(snap)
			}
			if autoInstall {
				c.Install(true)
			}
		})
	})
}

// Install relaunches into the already verified update.
// When automatic is true and IsBusy() reports active work, state transitions to
// StateWaiting until ResumeAuto is invoked.
func (c *Controller) Install(automatic bool) {
	c.mu.Lock()
	if !c.active || c.relaunching {
		c.mu.Unlock()
		return
	}
	if c.snap.State != StateReady && c.snap.State != StateWaiting {
		c.mu.Unlock()
		return
	}
	busy := c.opts.IsBusy != nil && c.opts.IsBusy()
	if busy {
		if automatic {
			c.snap.Auto = true
			c.snap.State = StateWaiting
			snap := c.snap
			c.mu.Unlock()
			c.emitChange(snap)
			return
		}
		c.mu.Unlock()
		return
	}
	c.relaunching = true
	c.snap.Auto = automatic
	c.snap.State = StateReady
	snap := c.snap
	relaunch := c.opts.OnRelaunch
	c.mu.Unlock()

	c.emitChange(snap)
	if relaunch != nil {
		relaunch()
	}
}

// ResumeAuto retries deferred automatic download/relaunch after busy work finishes.
func (c *Controller) ResumeAuto() {
	c.dispatch(func() {
		c.continueAutomatic()
	})
}

func (c *Controller) continueAutomatic() {
	c.mu.Lock()
	if !c.active || !c.autoInstall {
		c.mu.Unlock()
		return
	}
	state := c.snap.State
	c.mu.Unlock()

	switch state {
	case StateAvailable:
		if c.opts.IsBusy != nil && c.opts.IsBusy() {
			return
		}
		c.startDownload(false, true)
	case StateReady, StateWaiting:
		c.Install(true)
	}
}

func (c *Controller) dispatch(fn func()) {
	if c.opts.Dispatch != nil {
		c.opts.Dispatch(fn)
		return
	}
	fn()
}

func (c *Controller) emitChange(snap Snapshot) {
	if c.opts.OnChange != nil {
		c.opts.OnChange(snap)
	}
}

func progressRatio(done, total int64) float64 {
	if total <= 0 {
		return -1
	}
	r := float64(done) / float64(total)
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}
