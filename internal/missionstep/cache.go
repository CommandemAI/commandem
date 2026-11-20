package missionstep

// Land cache: the fix for the 2026-10-21 coordinator-measured regression.
//
// Trigger: `roadmap --board --json` (all ~116 registered projects with
// Missions) went from ~14s on main to ~26-44s with Slices 1+3's Land
// evidence join wired in, measured on the same machine back-to-back.
//
// Evidence (profiled, not assumed): the fan-out (cmd/commandem's
// attachCardSteps) ran LandEvidenceSet -- ONE full-history `git log
// --reverse` subprocess -- SEQUENTIALLY, once per project, PLUS a
// separate `git rev-parse --abbrev-ref HEAD` for branch resolution. Over
// half the projects with Missions (68 of 116 measured) are agent
// workbench lanes: full worktree clones of a repo they inherit the ENTIRE
// multi-thousand-commit history of, so each one's `git log` cost as much
// as the primary checkout's. Workbenches are already hidden from
// `status`/`stream`/`projects`/`/api/status` by default (Mission 800);
// the board's own existing registry/manifest walk (internal/roadmap.
// BoardData, unrelated to this Mission) never excluded them, so this is
// the first code path to pay a PER-PROJECT SUBPROCESS cost over that set.
//
// Mechanism + fix, three parts:
//   1. Workbench lanes are excluded from the board's missionstep fan-out
//      (cmd/commandem's workbenchLaneWorkingDirs + attachCardSteps),
//      matching the existing Mission-800 precedent for aggregate views --
//      by far the largest single lever, since it removes the majority of
//      the full-history git-log calls outright.
//   2. The remaining per-project git probes run with BOUNDED PARALLELISM
//      (sources.FanoutLimit, the same cap internal/snapshot's own
//      per-project subprocess fan-out already uses) instead of
//      sequentially.
//   3. This file: LandCache persists each project's last-resolved Land
//      set keyed by that project's branch HEAD sha, in the support dir,
//      shared across invocations. A project whose HEAD hasn't moved since
//      the last `roadmap`/board read skips the expensive `git log`
//      entirely -- the ONLY git work is headInfo's single cheap
//      `rev-parse` call (no history walk) to check whether the cache is
//      still valid. Per docs/design-mission-phase-trust.md's "Land
//      evidence cost" owner decision ("ship uncached first, measure,
//      cache only if measured latency warrants it"), the FIRST measured
//      latency (this Mission's own Slice 3 landing) did not warrant a
//      cache; this SECOND, much larger measurement (a 2-3x regression on
//      a fleet-wide view) does.
//
// Corrupt-cache handling follows the same quarantine-and-continue-empty
// discipline every other state file in this codebase uses (CLAUDE.md
// "Contract resilience"): a cache that fails to parse is renamed to
// `<name>.corrupt` and LoadLandCache starts empty, never crashes and
// never silently treats a corrupt file as if it were a valid cache miss
// written over it.

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// LandCacheSchemaVersion is the mission_land_cache.json schema this
// binary writes. Deliberately NOT given the schema-version-ceiling /
// refuse-to-downgrade treatment state.json/health.json/monitor.json get:
// this is a pure PERFORMANCE cache (every entry is exactly what
// LandEvidenceSet would recompute from the project's own git history), so
// losing or discarding it costs one re-scan, never data. A future schema
// change can simply bump this and let an old cache miss once per project.
const LandCacheSchemaVersion = 1

// LandCacheEntry is one project's last-resolved Land evidence.
type LandCacheEntry struct {
	HeadSHA string            `json:"head_sha"`
	Branch  string            `json:"branch"`
	Land    map[string]string `json:"land"` // Mission ID -> landing commit sha
	// EarliestTrailerAt is the earliest commit (anywhere in the scanned
	// history) carrying a valid `Mission: m-xxxxxxxx` trailer, RFC3339,
	// or "" if none were found. The repo-wide cutoff missionstep.go's
	// declared-done override uses to distinguish a Mission that predates
	// the trailer convention entirely (quiet "legacy" trust) from one
	// recently declared done with no evidence at all (the alarming
	// "unverified" mismatch) -- see Derive's doc comment.
	EarliestTrailerAt string `json:"earliest_trailer_at,omitempty"`
	// LandAt is each landed Mission's landing commit time, RFC3339 (Mission
	// m-3dcd3ddc). Additive: an entry written before this field has a Land
	// set and no LandAt, and ResolveScan re-scans it once instead of
	// reporting landings with no time.
	LandAt map[string]string `json:"land_at,omitempty"`
}

type landCacheFile struct {
	SchemaVersion int                       `json:"schema_version"`
	Projects      map[string]LandCacheEntry `json:"projects"`
}

// LandCache is a process-local handle on the durable, shared
// mission_land_cache.json. Safe for concurrent use: Resolve is called
// from a bounded worker pool (cmd/commandem's attachCardSteps), so every
// read/write of the in-memory map is mutex-guarded. Load once per
// invocation, call Resolve once per project, Save once at the end --
// never load/save per project, which would reintroduce a per-project
// disk round-trip on top of the git calls this exists to avoid.
type LandCache struct {
	mu    sync.Mutex
	path  string
	data  landCacheFile
	dirty bool
}

func landCachePath() string { return support.Path("mission_land_cache.json") }

// LoadLandCache reads the persisted cache. Missing file, empty path (no
// resolvable home dir), or a corrupt file (quarantined to
// mission_land_cache.json.corrupt, logged, never silently overwritten)
// all return a usable empty cache rather than an error -- every caller of
// Resolve must keep working even when the cache can't be read.
func LoadLandCache() *LandCache {
	c := &LandCache{path: landCachePath(), data: landCacheFile{
		SchemaVersion: LandCacheSchemaVersion,
		Projects:      map[string]LandCacheEntry{},
	}}
	if c.path == "" {
		return c
	}
	b, err := os.ReadFile(c.path)
	if err != nil {
		return c
	}
	var parsed landCacheFile
	if err := json.Unmarshal(b, &parsed); err != nil {
		if q, qerr := store.QuarantineCorrupt(c.path); qerr == nil {
			log.Errorf("missionstep: corrupt %s quarantined to %s: %v", c.path, q, err)
		} else {
			log.Errorf("missionstep: corrupt %s (quarantine failed: %v): %v", c.path, qerr, err)
		}
		return c
	}
	if parsed.Projects == nil {
		parsed.Projects = map[string]LandCacheEntry{}
	}
	c.data = parsed
	return c
}

// Resolve returns workingDir's Land evidence set, resolved branch, and the
// repo-wide earliest-mission-trailer timestamp, using the cache when the
// project's HEAD sha matches what was cached for project last time, else
// running (and recording) a fresh scanLand. Thread-safe. A git failure
// (not a repo, no commits yet, ...) degrades to an empty Land set / zero
// branch / zero time rather than propagating an error -- callers already
// treat "no Land evidence" as the honest, expected state for most
// Missions today (see missionstep.go's "Honest gaps"), not a fault.
func (c *LandCache) Resolve(project, workingDir string) (land map[string]string, branch string, earliestTrailerAt time.Time) {
	scan, branch := c.ResolveScan(project, workingDir)
	return scan.Land, branch, scan.EarliestTrailerAt
}

// ResolveScan is Resolve returning the full LandScan, including each
// landed Mission's commit time (LandAt). A cached entry written before
// land_at existed (Land set, LandAt nil) is treated as a miss and re-scanned
// once, so a warm cache never reports landings with no time.
func (c *LandCache) ResolveScan(project, workingDir string) (LandScan, string) {
	sha, branch, err := headInfo(workingDir)
	if err != nil {
		return LandScan{}, ""
	}

	c.mu.Lock()
	entry, ok := c.data.Projects[project]
	c.mu.Unlock()
	staleShape := len(entry.Land) > 0 && entry.LandAt == nil
	if ok && entry.HeadSHA == sha && entry.Branch == branch && !staleShape {
		t, _ := time.Parse(time.RFC3339, entry.EarliestTrailerAt)
		landAt := make(map[string]time.Time, len(entry.LandAt))
		for id, raw := range entry.LandAt {
			if at, err := time.Parse(time.RFC3339, raw); err == nil {
				landAt[id] = at
			}
		}
		return LandScan{Land: entry.Land, LandAt: landAt, EarliestTrailerAt: t}, branch
	}

	scan, err := scanLand(workingDir, branch)
	if err != nil {
		return LandScan{}, branch
	}
	entryEarliest := ""
	if !scan.EarliestTrailerAt.IsZero() {
		entryEarliest = scan.EarliestTrailerAt.Format(time.RFC3339)
	}
	landAt := make(map[string]string, len(scan.LandAt))
	for id, at := range scan.LandAt {
		landAt[id] = at.Format(time.RFC3339)
	}
	c.mu.Lock()
	c.data.Projects[project] = LandCacheEntry{HeadSHA: sha, Branch: branch, Land: scan.Land, EarliestTrailerAt: entryEarliest, LandAt: landAt}
	c.dirty = true
	c.mu.Unlock()
	return scan, branch
}

// Save persists the cache, but only if Resolve actually recorded a new
// or changed entry (an all-cache-hit run costs zero disk writes, not
// just zero git calls) and only if the path resolved at all.
func (c *LandCache) Save() error {
	c.mu.Lock()
	dirty := c.dirty
	data := c.data
	path := c.path
	c.mu.Unlock()
	if !dirty || path == "" {
		return nil
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, b, 0o644)
}
