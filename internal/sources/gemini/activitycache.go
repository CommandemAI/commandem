package gemini

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// cacheSchemaVersion is the gemini_activity_cache.json schema this binary
// writes. A file stamped higher was written by a newer commandem;
// mutateCache refuses to rewrite it (the same RMW ceiling as
// links.json/monitor.json/state.json -- see "Contract resilience" in
// CLAUDE.md).
const cacheSchemaVersion = 1

// cacheEntry is one persisted project-name->cwd mapping. See CwdActivity's
// doc comment (activity.go) for why Size is an EXACT-match identity check
// here (unlike codex's low-water-mark).
type cacheEntry struct {
	Cwd     string    `json:"cwd"`
	Size    int64     `json:"size"`
	Touched time.Time `json:"touched"`
}

type cacheState struct {
	SchemaVersion int                   `json:"schema_version"`
	Entries       map[string]cacheEntry `json:"entries"`
}

func cachePath() string { return support.Path("gemini_activity_cache.json") }

func emptyCacheState() cacheState {
	return cacheState{SchemaVersion: cacheSchemaVersion, Entries: map[string]cacheEntry{}}
}

// loadCacheState reads the persisted cache. A missing/unreadable file
// yields an empty state; a CORRUPT file is quarantined (store.
// QuarantineCorrupt) -- not silently discarded -- so a later save under
// this (now-empty) state can't destroy recoverable bytes.
func loadCacheState() cacheState {
	p := cachePath()
	if p == "" {
		return emptyCacheState()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return emptyCacheState()
	}
	var s cacheState
	if err := json.Unmarshal(data, &s); err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("gemini activity cache: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("gemini activity cache: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return emptyCacheState()
	}
	if s.Entries == nil {
		s.Entries = map[string]cacheEntry{}
	}
	return s
}

func saveCacheState(s cacheState) error {
	p := cachePath()
	if p == "" {
		return nil
	}
	s.SchemaVersion = cacheSchemaVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// mutateCache runs load -> update -> save under a cross-process lock
// (store.WithLock), mirroring links.MutateState / codex's own
// mutateCache. Refuses to rewrite a newer-schema file (the RMW ceiling):
// update is never called in that case.
func mutateCache(update func(*cacheState)) error {
	return store.WithLock(cachePath(), func() error {
		s := loadCacheState()
		if s.SchemaVersion > cacheSchemaVersion {
			return fmt.Errorf("gemini_activity_cache.json written by a newer commandem (v%d > v%d); refusing to rewrite",
				s.SchemaVersion, cacheSchemaVersion)
		}
		update(&s)
		return saveCacheState(s)
	})
}

// evictOldest keeps at most limit entries, dropping the least-recently-
// touched first (mirrors sessiongraph.FeatureCache.Save's eviction).
func evictOldest(entries map[string]cacheEntry, limit int) map[string]cacheEntry {
	if len(entries) <= limit {
		return entries
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return entries[keys[i]].Touched.After(entries[keys[j]].Touched) })
	out := make(map[string]cacheEntry, limit)
	for _, k := range keys[:limit] {
		out[k] = entries[k]
	}
	return out
}

// pruneDeleted drops entries for a project name no longer present in
// EITHER account root resolved from the given homes -- an os.Stat per
// entry per home, paid only when LOADING the persisted cache (process
// startup), never on every scan tick. A project is kept if it exists
// under ANY home (the common single-account case needs no homes list at
// all callers that don't care can pass nil, which keeps everything --
// see LoadCwdActivity).
func pruneDeleted(entries map[string]cacheEntry, roots []string) map[string]cacheEntry {
	if len(roots) == 0 {
		return entries
	}
	out := make(map[string]cacheEntry, len(entries))
	for project, e := range entries {
		for _, root := range roots {
			if _, err := os.Stat(filepath.Join(root, "history", project)); err == nil {
				out[project] = e
				break
			}
			if _, err := os.Stat(filepath.Join(root, "tmp", project)); err == nil {
				out[project] = e
				break
			}
		}
	}
	return out
}

// LoadCwdActivity returns a CwdActivity seeded from the persisted disk
// cache (gemini_activity_cache.json). roots, when given, are the Gemini
// account roots (see MatrixRoot) to prune against -- a project name no
// longer present under ANY of them is dropped. Pass nil to skip pruning
// (e.g. in a test that doesn't care about disk hygiene).
func LoadCwdActivity(roots ...string) *CwdActivity {
	s := loadCacheState()
	return &CwdActivity{entries: pruneDeleted(s.Entries, roots)}
}

// SaveIfDirty persists newly-learned entries to disk, but ONLY when
// something new was actually learned since the last successful save (or
// since LoadCwdActivity) -- matching codex's SaveIfDirty exactly. The
// write merges into the CURRENT on-disk state under mutateCache's lock
// (never a wholesale overwrite), so a concurrent writer's own
// newly-learned entries survive.
func (c *CwdActivity) SaveIfDirty() error {
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return nil
	}
	mine := make(map[string]cacheEntry, len(c.entries))
	for k, v := range c.entries {
		mine[k] = v
	}
	c.mu.Unlock()

	err := mutateCache(func(s *cacheState) {
		for project, e := range mine {
			if cur, ok := s.Entries[project]; !ok || e.Touched.After(cur.Touched) {
				s.Entries[project] = e
			}
		}
		s.Entries = evictOldest(s.Entries, projectCacheLimit)
	})
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.dirty = false
	c.mu.Unlock()
	return nil
}
