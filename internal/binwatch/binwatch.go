// Package binwatch detects that the executable a long-lived process was
// started from has been REPLACED on disk -- an atomic install/rename to the
// same path -- since the process launched. It is the Go-core analog of the
// menubar's Swift-side AppUpdateWatch (see CLAUDE.md's "Stale-build
// detection"), sized for a subprocess the app keeps alive across an install
// (`commandem stream`'s long-lived child).
//
// Trigger (2026-10-20, roadmap Mission m-95821360): a Go change landed and
// the post-commit hook ran `make install-native`, replacing ~/go/bin/commandem
// in place. The menubar's already-running `commandem stream --interval 3s
// --monitor` child kept executing the OLD code and kept rewriting the
// shared 5s snapshot cache, so even a freshly invoked `commandem status`
// (new binary, cache-first) rendered stale attention state until the old
// stream child was killed by hand.
//
// It never holds the executable open: like AppUpdateWatch, it re-stats the
// PATH (not a file descriptor), so it sees through an atomic rename-into-
// place the way `go build`/`go install` perform one.
package binwatch

import (
	"os"
	"time"
)

// DefaultMinGap is the floor between real stat() calls Changed() will
// perform when polled more often than that -- cheap enough for a caller to
// invoke on an existing fast ticker (e.g. every 2s) without a dedicated
// timer of its own; sits in the ~10-30s band deliberately asked for, and
// matches the stream's existing fleetPullInterval/reviewPullInterval
// throttle convention.
const DefaultMinGap = 20 * time.Second

// Watcher periodically (at most once per minGap) re-stats the path the
// process was started from and reports whether it now identifies a
// DIFFERENT file than it did at construction time.
type Watcher struct {
	path    string
	initial os.FileInfo
	statFn  func(string) (os.FileInfo, error)
	nowFn   func() time.Time
	minGap  time.Duration

	lastCheck time.Time
	changed   bool // sticky once true
}

// New resolves the running process's own executable (os.Executable) and
// captures its current on-disk identity. ok is false when the executable's
// path can't be resolved or stat'd (a test binary already removed, a
// sandbox that hides it, ...); the caller should skip watching rather than
// treat that as a swap.
func New(minGap time.Duration) (*Watcher, bool) {
	path, err := os.Executable()
	if err != nil {
		return nil, false
	}
	return newWatcher(path, os.Stat, time.Now, minGap)
}

func newWatcher(path string, statFn func(string) (os.FileInfo, error), nowFn func() time.Time, minGap time.Duration) (*Watcher, bool) {
	fi, err := statFn(path)
	if err != nil {
		return nil, false
	}
	return &Watcher{
		path:      path,
		initial:   fi,
		statFn:    statFn,
		nowFn:     nowFn,
		minGap:    minGap,
		lastCheck: nowFn(),
	}, true
}

// Changed reports whether the executable at the watched path has been
// replaced since New/newWatcher. Once it reports true it keeps reporting
// true -- a transient stat failure immediately after a real install must
// never un-flag it. A call before minGap has elapsed since the last real
// stat is a cheap no-op (returns the cached verdict) so a caller may poll
// this on a fast, pre-existing ticker without adding stat-call pressure.
func (w *Watcher) Changed() bool {
	if w == nil || w.changed {
		return w != nil && w.changed
	}
	now := w.nowFn()
	if now.Sub(w.lastCheck) < w.minGap {
		return false
	}
	w.lastCheck = now
	fi, err := w.statFn(w.path)
	if err != nil {
		// Stat failing (path momentarily missing mid-rename, a permission
		// hiccup) is not itself evidence of a swap; the next successful
		// stat still compares against the ORIGINAL identity.
		return false
	}
	if !os.SameFile(w.initial, fi) {
		w.changed = true
	}
	return w.changed
}
