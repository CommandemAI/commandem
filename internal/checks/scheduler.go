package checks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

var errCheckInterrupted = errors.New("check interrupted")

// Scheduler runs each project's check_command on its
// check_interval_minutes cadence. The tick loop fires every TickEvery
// (default 30s) and starts any project whose last-run + interval has
// elapsed; concurrent runs across projects are bounded by Concurrency
// (default 4). One scheduler instance owns the CheckStore.
//
// Foreground loop only: this is the body of `commandem daemon`. Commandem
// is not (yet) a long-lived daemon by default — launchd or `commandem
// daemon &` is the way to keep it alive across sessions.
type Scheduler struct {
	Store       *CheckStore
	History     *History // optional; nil disables history append
	TickEvery   time.Duration
	Concurrency int
	// LogFn is called on per-tick activity; defaults to stderr-fmt.
	LogFn func(format string, args ...any)
}

// Run blocks until ctx is cancelled, running ticks at TickEvery.
func (s *Scheduler) Run(ctx context.Context, lister func() ([]registry.ProjectConfig, error)) error {
	if s.TickEvery == 0 {
		s.TickEvery = 30 * time.Second
	}
	if s.Concurrency == 0 {
		s.Concurrency = 4
	}
	if s.LogFn == nil {
		s.LogFn = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", args...)
		}
	}

	s.LogFn("started, tick=%s concurrency=%d", s.TickEvery, s.Concurrency)
	s.tick(ctx, lister)

	ticker := time.NewTicker(s.TickEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.LogFn("shutdown")
			return nil
		case <-ticker.C:
			s.tick(ctx, lister)
		}
	}
}

// tick re-reads the registry (so live edits to TOMLs take effect on
// the next tick without restart) and runs any due checks in parallel
// up to Concurrency.
func (s *Scheduler) tick(ctx context.Context, lister func() ([]registry.ProjectConfig, error)) {
	configs, err := lister()
	if err != nil {
		s.LogFn("registry load failed: %v", err)
		return
	}

	now := time.Now()
	due := make([]registry.ProjectConfig, 0)
	for _, cfg := range configs {
		if !cfg.IsPeriodic() {
			continue
		}
		interval := time.Duration(cfg.CheckIntervalMinutes) * time.Minute
		if interval == 0 {
			interval = 15 * time.Minute
		}
		prev := s.Store.Get(cfg.Name)
		if prev != nil && now.Sub(prev.StartedAt) < interval {
			continue
		}
		due = append(due, cfg)
	}

	if len(due) == 0 {
		return
	}
	s.LogFn("tick: %d project(s) due", len(due))

	sem := make(chan struct{}, s.Concurrency)
	var wg sync.WaitGroup
	for _, cfg := range due {
		cfg := cfg
		// Acquire a slot, but bail promptly if shutdown started. Blocking
		// on a full sem during ctx-cancel would stall the whole tick (and
		// the daemon's SIGTERM path) until a running check frees a slot,
		// then spawn every remaining due check only for each to fail with
		// "context canceled". Acquire BEFORE wg.Add so the bail path's
		// wg.Wait doesn't count a goroutine we never started.
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			s.runOne(ctx, cfg)
		}()
	}
	wg.Wait()
}

func (s *Scheduler) runOne(ctx context.Context, cfg registry.ProjectConfig) {
	// Backstop: a panic in one check (e.g. an unforeseen parse of subprocess
	// output) must degrade that check, not crash the whole long-lived daemon.
	defer func() {
		if r := recover(); r != nil {
			s.LogFn("%s: check panicked, recovered: %v", cfg.Name, r)
		}
	}()
	prev := s.Store.Get(cfg.Name)
	report, err := Run(ctx, cfg)
	if errors.Is(err, errCheckInterrupted) {
		s.LogFn("%s: %v", cfg.Name, err)
		return
	}
	if err != nil {
		s.LogFn("%s: run failed: %v", cfg.Name, err)
		return
	}
	if err := s.Store.Set(cfg.Name, report); err != nil {
		s.LogFn("%s: store save failed: %v", cfg.Name, err)
		return
	}
	curOK := report.AllOK()
	s.LogFn("%s: %s in %dms", cfg.Name, okGlyph(curOK), report.DurationMS)

	if s.History == nil {
		return
	}
	// Emit transitions (check_failed / check_recovered) so the history
	// stream and consumers (menubar, etc.) only see edges, not every tick.
	if prev == nil {
		s.History.Append(HistoryEntry{
			TS:      time.Now().UTC(),
			Project: cfg.Name,
			Event:   "first_check",
			Detail:  map[string]any{"ok": curOK, "exit_code": report.ExitCode},
		})
		return
	}
	prevOK := prev.AllOK()
	switch {
	case prevOK && !curOK:
		s.History.Append(HistoryEntry{
			TS:      time.Now().UTC(),
			Project: cfg.Name,
			Event:   "check_failed",
			Detail:  map[string]any{"results": report.Results},
		})
	case !prevOK && curOK:
		s.History.Append(HistoryEntry{
			TS:      time.Now().UTC(),
			Project: cfg.Name,
			Event:   "check_recovered",
		})
	}
}

func okGlyph(ok bool) string {
	if ok {
		return "ok"
	}
	return "FAIL"
}
