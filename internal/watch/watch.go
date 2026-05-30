// Package watch monitors .git directories for filesystem changes
// across registered projects. When a change is detected (via mtime
// comparison of .git/index), it fires a callback so the polling loop
// can invalidate the snapshot cache and fetch fresh state immediately
// instead of waiting for the next tick.
//
// No external dependencies: uses os.Stat for mtime checking, not
// fsnotify. One stat per project per check (default 1s) is far
// cheaper than a full `git status` subprocess fan-out.
package watch

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/example-org/private-repo/internal/log"
)

// Watcher monitors .git/index files for mtime changes across
// registered projects. When any watched file changes, it sets a
// dirty flag and optionally fires a callback.
type Watcher struct {
	dirty  atomic.Bool
	cancel context.CancelFunc
	done   chan struct{}
}

// Dirty returns true if any watched directory has changed since the
// last check. Resets the flag on read (test-and-clear).
func (w *Watcher) Dirty() bool {
	return w.dirty.Swap(false)
}

// Close stops the watcher and waits for its goroutine to exit.
func (w *Watcher) Close() {
	w.cancel()
	<-w.done
}

// StartWatcher creates a Watcher and starts it. The watcher stats
// .git/index (or the resolved gitdir pointer path) for each working
// directory at the given interval. When any mtime changes, it sets
// the dirty flag and calls onDirty (if non-nil).
//
// Directories that are not git repos (no .git entry) are silently
// skipped. The gitdir pointer file pattern (.git is a regular file
// containing "gitdir: .git.nosync") is resolved so projects using
// the iCloud .nosync redirect are watched correctly.
func StartWatcher(ctx context.Context, workingDirs []string, interval time.Duration, onDirty func()) *Watcher {
	wctx, cancel := context.WithCancel(ctx)
	w := &Watcher{
		cancel: cancel,
		done:   make(chan struct{}),
	}

	// Resolve git index paths and seed initial mtimes.
	type watched struct {
		path  string
		mtime time.Time
	}
	var entries []watched
	for _, dir := range workingDirs {
		idx := resolveGitIndex(dir)
		if idx == "" {
			continue
		}
		info, err := os.Stat(idx)
		if err != nil {
			// Index missing (bare repo, empty init, etc.) -- still
			// register with zero mtime so creation is detected.
			entries = append(entries, watched{path: idx})
			continue
		}
		entries = append(entries, watched{path: idx, mtime: info.ModTime()})
	}

	if len(entries) == 0 {
		// Nothing to watch; close immediately.
		cancel()
		close(w.done)
		return w
	}

	log.Debugf("watch: monitoring %d git index files", len(entries))

	go func() {
		defer close(w.done)
		var mu sync.Mutex // guards entries slice mutations (currently single-goroutine, but defensive)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-wctx.Done():
				return
			case <-ticker.C:
				mu.Lock()
				changed := false
				for i := range entries {
					info, err := os.Stat(entries[i].path)
					if err != nil {
						// File disappeared (e.g. repo deleted). If we
						// previously had a valid mtime, that's a change.
						if !entries[i].mtime.IsZero() {
							entries[i].mtime = time.Time{}
							changed = true
						}
						continue
					}
					mt := info.ModTime()
					if mt != entries[i].mtime {
						entries[i].mtime = mt
						changed = true
					}
				}
				mu.Unlock()
				if changed {
					log.Debugf("watch: git index mtime changed")
					w.dirty.Store(true)
					if onDirty != nil {
						onDirty()
					}
				}
			}
		}
	}()

	return w
}

// resolveGitIndex returns the path to .git/index for the given
// working directory, handling the gitdir pointer file pattern:
//
//   - .git is a directory: returns <dir>/.git/index
//   - .git is a regular file (gitdir pointer): reads the pointer,
//     resolves the target, returns <target>/index
//   - .git doesn't exist: returns ""
//
// The gitdir pointer file format is "gitdir: <path>\n" (the same
// format git uses for worktrees and the iCloud .nosync redirect).
func resolveGitIndex(dir string) string {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}

	if info.IsDir() {
		return filepath.Join(dotGit, "index")
	}

	// .git is a regular file -- read the gitdir pointer.
	if !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(dotGit)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "gitdir: ") {
			target := strings.TrimPrefix(line, "gitdir: ")
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			return filepath.Join(target, "index")
		}
	}
	return ""
}
