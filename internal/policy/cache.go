package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/manifestfix"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// LAST-KNOWN-GOOD PROJECT POLICY (Mission m-b84cffa0).
//
// Trigger: on 2026-11-18 and 2026-11-19 git conflict markers in a project's
// commandem.toml made the policy loader refuse every tool call, stalling every
// lane in the project. The file holds the roadmap, which conflicts often.
//
// Change: whenever the project [policy] parses, snapshot its RESTRICTIONS
// (Deny and Ask) under <support>/policy_cache/<hash of manifest path>.json.
// When the file later fails to parse, enforce that snapshot and say so. With no
// snapshot the refusal stands, and shipped defaults are never substituted, so a
// broken file can only keep the owner's rules, never loosen them.
//
// What is cached, and why only that: Allow needs owner admission and
// UnsafeAllow from a repository is refused outright, so neither is carried
// over. Dropping them can only make the fallback stricter, never looser.
//
// Tampering: the cache lives in the support directory, which an agent with
// ordinary write tools can already write; the same agent can already edit the
// project [policy] directly. The cache adds no new capability, because a
// fallback only ever enforces Deny and Ask entries. The file is written 0600
// like other state, and a cache that is group or world writable, or not owned
// by this user, is ignored (treated as absent, so the refusal stands).

const cacheSchema = 1

type cacheRecord struct {
	Schema       int      `json:"schema"`
	ManifestPath string   `json:"manifest_path"`
	SourceSHA256 string   `json:"source_sha256"` // the manifest at snapshot time
	SourceMtime  string   `json:"source_mtime"`
	SavedAt      string   `json:"saved_at"`
	Deny         []string `json:"deny"`
	Ask          []string `json:"ask"`
}

func cacheKey(manifestPath string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(manifestPath)))
	return hex.EncodeToString(sum[:8])
}

func cacheFile(manifestPath string) string {
	return support.Path("policy_cache", cacheKey(manifestPath)+".json")
}

var cacheMemo sync.Map // manifest path -> last snapshot already on disk (cacheRecord restrictions)

// saveGoodPolicy snapshots a policy that just parsed. It is best effort: a
// failed write never blocks the load.
func saveGoodPolicy(manifestPath string, raw []byte, p Policy) {
	if p.readErr != nil {
		return
	}
	sig := strings.Join(p.Deny, "\x00") + "\x01" + strings.Join(p.Ask, "\x00")
	if v, ok := cacheMemo.Load(manifestPath); ok && v.(string) == sig {
		return
	}
	if rec, ok := readCache(manifestPath); ok && reflect.DeepEqual(nz(rec.Deny), nz(p.Deny)) && reflect.DeepEqual(nz(rec.Ask), nz(p.Ask)) {
		cacheMemo.Store(manifestPath, sig)
		return
	}
	sum := sha256.Sum256(raw)
	rec := cacheRecord{
		Schema:       cacheSchema,
		ManifestPath: manifestPath,
		SourceSHA256: hex.EncodeToString(sum[:]),
		SavedAt:      time.Now().UTC().Format(time.RFC3339Nano),
		Deny:         nz(p.Deny),
		Ask:          nz(p.Ask),
	}
	if fi, err := os.Stat(manifestPath); err == nil {
		rec.SourceMtime = fi.ModTime().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return
	}
	if store.WriteAtomic(cacheFile(manifestPath), append(b, '\n'), 0o600) == nil {
		cacheMemo.Store(manifestPath, sig)
	}
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// readCache returns the snapshot, refusing a file that is not private to this user.
func readCache(manifestPath string) (cacheRecord, bool) {
	var rec cacheRecord
	path := cacheFile(manifestPath)
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o022 != 0 || !ownedByUs(fi) {
		return rec, false
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &rec) != nil || rec.Schema != cacheSchema {
		return rec, false
	}
	if filepath.Clean(rec.ManifestPath) != filepath.Clean(manifestPath) {
		return rec, false
	}
	return rec, true
}

// FallbackNote is one visible record that a project is running on its
// last-known-good policy.
type FallbackNote struct {
	ManifestPath string `json:"manifest_path"`
	Cause        string `json:"cause"`
	SnapshotFrom string `json:"snapshot_from"` // when the snapshot was taken
	sourceError  error
}

func (n FallbackNote) Line() string {
	return fmt.Sprintf("policy: %s; enforcing the last-known-good project policy saved %s (Deny and Ask only; shipped defaults are not substituted). Fix: %s",
		n.Cause, n.SnapshotFrom, "repair the file, then the snapshot refreshes itself")
}

var noteGate struct {
	sync.Mutex
	last map[string]time.Time
}

const noteEvery = 60 * time.Second

// announceFallback prints one stderr line per manifest per minute, across
// processes (a stamp file) as well as within one, so a hook called per tool
// use is visible without flooding.
func announceFallback(n FallbackNote) {
	noteGate.Lock()
	defer noteGate.Unlock()
	if noteGate.last == nil {
		noteGate.last = map[string]time.Time{}
	}
	now := time.Now()
	if t, ok := noteGate.last[n.ManifestPath]; ok && now.Sub(t) < noteEvery {
		return
	}
	noteGate.last[n.ManifestPath] = now
	stamp := support.Path("policy_cache", cacheKey(n.ManifestPath)+".noted")
	if fi, err := os.Stat(stamp); err == nil && now.Sub(fi.ModTime()) < noteEvery {
		return
	}
	_ = store.WriteAtomic(stamp, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600)
	fmt.Fprintln(os.Stderr, "commandem: "+n.Line())
}

// brokenManifestError builds the refusal text for an unparseable manifest,
// naming the cause (conflict markers with line spans, or a TOML line/column).
func brokenManifestError(path string, raw []byte) error {
	d := manifestfix.Diagnose(raw)
	if d.Kind == manifestfix.KindOK {
		// Parses as TOML but the [policy] table has the wrong shape.
		return fmt.Errorf("project policy %s has an invalid [policy] table; repair it before dispatch", path)
	}
	msg := d.Message(filepath.Base(path))
	fix := d.Fix("<project>", manifestfix.MergeInProgress(filepath.Dir(path)))
	return fmt.Errorf("project policy %s is invalid TOML: %s; repair it before dispatch (%s)", path, msg, fix)
}

// ProjectFallback reports the fallback in force for a project, if any, without
// announcing it (health and doctor call this; the loader announces).
func ProjectFallback(workingDir string) (FallbackNote, bool) {
	p := loadProject(workingDir, false)
	if p.fallback == nil {
		return FallbackNote{}, false
	}
	return *p.fallback, true
}
