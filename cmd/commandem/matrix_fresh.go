package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Origins a reader reports when it starts a background refresh. They are the
// closed Origin values of the refresh journal.
const (
	matrixOriginPlanner  = "reader_planner"
	matrixOriginBridge   = "reader_bridge"
	matrixOriginSessions = "reader_sessions"
)

// matrixFreshBudget bounds the stat-only pass a reader may spend before it
// serves what it has.
const matrixFreshBudget = 150 * time.Millisecond

// matrixSpawnDebounce stops a burst of readers from each starting a refresh.
const matrixSpawnDebounce = time.Minute

type matrixFreshness struct {
	Fresh bool
	// Why is "" when fresh; otherwise what the pass saw: source_changed,
	// source_removed, new_source or budget_exceeded.
	Why     string
	Checked int
	Started bool // a background refresh was started by this call
}

// ensureMatrixFresh is the reader-side freshness check. It only stats files
// (no hashing, no parsing) and never waits longer than budget. When the index
// may be out of date the reader keeps serving it, labeled stale with its age,
// and a detached refresh is started under the existing refresh lock.
//
// Limits: a new Codex or Gemini transcript is only noticed once the index is
// older than matrixIndexStaleAfter; a new Claude transcript in a registered
// project folder is noticed directly.
func ensureMatrixFresh(origin string, idx MatrixIndex, configs []registry.ProjectConfig, budget time.Duration) matrixFreshness {
	if !idx.present {
		return matrixFreshness{}
	}
	out := matrixStatPass(idx, configs, time.Now().Add(budget))
	if !out.Fresh && matrixIndexPath() != "" {
		out.Started = startMatrixRefresh(origin)
	}
	return out
}

func matrixStatPass(idx MatrixIndex, configs []registry.ProjectConfig, deadline time.Time) matrixFreshness {
	out := matrixFreshness{}
	known := make(map[string]bool, len(idx.Entries))
	paths := make([]string, 0, len(idx.Entries))
	sizes := map[string]matrixIndexEntry{}
	for _, e := range idx.Entries {
		known[e.Path] = true
		paths = append(paths, e.Path)
		sizes[e.Path] = e
	}
	sort.Strings(paths)
	for i, path := range paths {
		if i%32 == 0 && time.Now().After(deadline) {
			out.Why = "budget_exceeded"
			return out
		}
		info, err := os.Stat(path)
		e := sizes[path]
		switch {
		case err != nil:
			out.Why = "source_removed"
			return out
		case info.Size() != e.Size || info.ModTime().UnixNano() != e.ModNS:
			out.Why = "source_changed"
			return out
		}
		out.Checked++
	}
	candidates := matrixClaudeCandidateDirs(configs)
	for _, r := range idx.Roots {
		if r.Provider != "claude" || r.State != "ok" {
			continue
		}
		for dir := range candidates {
			if time.Now().After(deadline) {
				out.Why = "budget_exceeded"
				return out
			}
			files, err := os.ReadDir(filepath.Join(r.Root, dir))
			if err != nil {
				continue
			}
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
					continue
				}
				if !known[filepath.Join(r.Root, dir, f.Name())] {
					out.Why = "new_source"
					return out
				}
			}
		}
	}
	if !idx.UpdatedAt.IsZero() && time.Since(idx.UpdatedAt) > matrixIndexStaleAfter {
		out.Why = "index_age"
		return out
	}
	out.Fresh = true
	return out
}

// startMatrixRefresh launches one detached refresh unless one is running or
// one was started within matrixSpawnDebounce. It reports whether it started.
func startMatrixRefresh(origin string) bool {
	path := matrixIndexPath()
	if release, ok, err := store.TryLock(path); err != nil || !ok {
		return false // a refresh holds the lock already
	} else {
		release()
	}
	marker := support.Path("matrix_refresh_spawn")
	if info, err := os.Stat(marker); err == nil && time.Since(info.ModTime()) < matrixSpawnDebounce {
		return false
	}
	_ = os.MkdirAll(filepath.Dir(marker), 0o700)
	_ = os.WriteFile(marker, []byte(origin+"\n"), 0o600)
	return matrixSpawnRefresh(origin)
}
