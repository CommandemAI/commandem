package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// cacheSchemaVersion is the codex_activity_cache.json schema this binary
// writes. A file stamped higher was written by a newer commandem;
// mutateCache refuses to rewrite it (the same RMW ceiling as
// links.json/monitor.json/state.json -- see "Contract resilience" in
// CLAUDE.md).
const cacheSchemaVersion = 1

// cacheEntry is one persisted path->cwd mapping. See CwdActivity's doc
// comment (activity.go) for why Size is an identity check, not a
// freshness check.
type cacheEntry struct {
	Cwd     string    `json:"cwd"`
	Size    int64     `json:"size"`
	Touched time.Time `json:"touched"`
}

type cacheState struct {
	SchemaVersion int                   `json:"schema_version"`
	Entries       map[string]cacheEntry `json:"entries"`
}

func cachePath() string { return support.Path("codex_activity_cache.json") }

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
			log.Errorf("codex activity cache: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("codex activity cache: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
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
// (store.WithLock), mirroring links.MutateState: a long-lived `commandem
// stream`/daemon and an ad-hoc `commandem status` can each learn new
// paths without a last-writer-wins save clobbering the other's
// additions, because update always runs against a FRESHLY loaded state.
// Refuses to rewrite a newer-schema file (the RMW ceiling): update is
// never called in that case.
func mutateCache(update func(*cacheState)) error {
	return store.WithLock(cachePath(), func() error {
		s := loadCacheState()
		if s.SchemaVersion > cacheSchemaVersion {
			return fmt.Errorf("codex_activity_cache.json written by a newer commandem (v%d > v%d); refusing to rewrite",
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

// pruneDeleted drops entries whose path no longer exists on disk -- one
// os.Stat per entry, paid only when LOADING the persisted cache (process
// startup / LoadCwdActivity), never on every scan tick. Bounded by
// cwdCacheLimit, so this is at most a few thousand cheap stat() calls,
// once.
func pruneDeleted(entries map[string]cacheEntry) map[string]cacheEntry {
	out := make(map[string]cacheEntry, len(entries))
	for path, e := range entries {
		if _, err := os.Stat(path); err == nil {
			out[path] = e
		}
	}
	return out
}

// LoadCwdActivity returns a CwdActivity seeded from the persisted disk
// cache (codex_activity_cache.json), with deleted paths pruned. This is
// the production entry point (internal/snapshot keeps one package-level
// instance, loaded once at first use): a cold `commandem status`
// invocation that follows a prior `commandem stream` run (or a prior
// `commandem status`) inherits everything that process already learned,
// instead of re-reading every rollout from scratch.
func LoadCwdActivity() *CwdActivity {
	s := loadCacheState()
	return &CwdActivity{entries: pruneDeleted(s.Entries)}
}

// SaveIfDirty persists newly-learned entries to disk, but ONLY when
// something new was actually learned since the last successful save (or
// since LoadCwdActivity) -- so a steady state (no new session files since
// the last tick) never writes a file on every snapshot tick, matching the
// "steady state costs stat() calls only" design goal all the way through
// to disk I/O. The write merges into the CURRENT on-disk state under
// mutateCache's lock (never a wholesale overwrite), so a concurrent
// writer's own newly-learned entries survive.
func (c *CwdActivity) SaveIfDirty() error {
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return nil
	}
	revision := c.revision
	mine := make(map[string]cacheEntry, len(c.entries))
	for k, v := range c.entries {
		mine[k] = v
	}
	c.mu.Unlock()

	err := mutateCache(func(s *cacheState) {
		for path, e := range mine {
			if cur, ok := s.Entries[path]; !ok || e.Touched.After(cur.Touched) {
				s.Entries[path] = e
			}
		}
		s.Entries = evictOldest(s.Entries, cwdCacheLimit)
	})
	if err != nil {
		return err
	}

	c.mu.Lock()
	if c.revision == revision {
		c.dirty = false
	}
	c.mu.Unlock()
	return nil
}
