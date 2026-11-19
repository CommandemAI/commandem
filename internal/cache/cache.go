// Package cache provides a file-backed snapshot cache so CLI commands,
// the web server, and MCP can read recently-fetched state instead of
// each doing their own full source fan-out. The filesystem is the
// lock: atomic writes (via internal/store) ensure no torn reads; a
// TTL check on read keeps the data fresh.
package cache

import (
	"encoding/json"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const filename = "snapshot-cache.json"

// CurrentSchemaVersion is the snapshot-cache.json schema this binary
// writes. Unlike monitor.json/health.json, every write here is a BLIND
// WHOLE-SNAPSHOT OVERWRITE (never a partial read-modify-write of existing
// fields), so there is no schema-version ceiling to enforce on write-back:
// an older binary overwriting a file a newer one wrote simply replaces it
// with its own equally-valid current snapshot -- there is no partial state
// to lose the way a merge would lose one. The field exists so a future
// reader CAN detect drift if that assumption ever stops holding.
const CurrentSchemaVersion = 1

// maxEntryBytes bounds a read defensively: this file is always a merged
// snapshot of the registered project list (naturally small -- KB-scale even
// at hundreds of projects), so a file anywhere near this size signals
// corruption or a future bug, not real data. A var (not const) so a test
// can lower it without writing a genuinely huge fixture.
var maxEntryBytes int64 = 50 * 1024 * 1024

// Entry holds a cached snapshot with its timestamp. It stores ONLY the
// merged Projects: the per-source maps (git/gh/claude/vscode) used to be
// stored alongside, but every project already carries its merged
// Git/GH/Claude/VSCodeOpen, so the maps were a second serialized copy of
// the same data -- doubling the cache file and its marshal/unmarshal cost
// on every read/write (every stream tick). Consumers that need the git/gh
// maps reconstruct them from Projects on read (see status.go). Old cache
// files carrying the extra fields still parse (unknown JSON fields are
// ignored).
type Entry struct {
	// SchemaVersion is additive (omitempty): a cache file written before
	// this field existed has no key at all, which unmarshals to 0 and is
	// treated the same as CurrentSchemaVersion (see CurrentSchemaVersion's
	// comment on why no ceiling check is needed).
	SchemaVersion int               `json:"schema_version,omitempty"`
	Projects      []project.Project `json:"projects"`
	Timestamp     time.Time         `json:"timestamp"`
}

// Path returns the cache file path.
func Path() string {
	return support.Path(filename)
}

// Write atomically writes the snapshot to the cache file.
func Write(e *Entry) error {
	p := Path()
	if p == "" {
		return nil // support dir unavailable; silently skip
	}
	e.Timestamp = time.Now()
	e.SchemaVersion = CurrentSchemaVersion
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// Invalidate removes the cache file so the next Read returns nil
// (forcing a full source fan-out). Errors are non-fatal: a missing
// file is fine; a permission error just means the next Read will
// see stale data and the TTL will expire it normally.
func Invalidate() {
	p := Path()
	if p == "" {
		return
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		log.Debugf("cache: invalidate failed: %v", err)
	} else if err == nil {
		log.Debugf("cache: invalidated")
	}
}

// Read loads the cached snapshot. Returns nil if the cache doesn't
// exist, can't be parsed, or is older than maxAge.
//
// Unlike ReadLast below, a corrupt file here is left IN PLACE, not
// quarantined (TestReadFileConditions in coverage_hardening_test.go pins
// this explicitly). This is the pre-existing, deliberate contract for the
// hot cache-first path -- every status/web/MCP call and every stream tick
// hits this -- so corruption handling for it is a separate decision from
// ReadLast's, which is new and has exactly one, much colder, caller.
func Read(maxAge time.Duration) *Entry {
	p := Path()
	if p == "" {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		log.Debugf("cache: miss (file unreadable: %v)", err)
		return nil
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil {
		log.Debugf("cache: miss (parse error: %v)", err)
		return nil
	}
	age := time.Since(e.Timestamp)
	if age > maxAge {
		log.Debugf("cache: miss (expired, age %v > maxAge %v)", age, maxAge)
		return nil
	}
	log.Debugf("cache: hit (age %v)", age)
	return &e
}

// ReadLast returns the most recently WRITTEN snapshot regardless of age --
// unlike Read, there is no maxAge floor. It exists for exactly one caller:
// `commandem stream`'s stale-first-paint on a cold connect (internal/
// snapshot.LastPersisted), where a snapshot from a prior session, possibly
// hours old, is a better first paint than a blank sidebar through an ~80+
// project source fan-out. ok is false when the file is missing, oversized,
// or fails to parse -- the latter two are QUARANTINED (renamed to
// "<name>.corrupt", bytes preserved for recovery) per the
// contract-resilience doctrine, unlike Read above: ReadLast is a cold,
// rarely-hit path (once per stream connect), so paying quarantine's rename
// there carries none of Read's hot-path risk, and a corrupt file sitting
// unflagged on disk is exactly the "silently discarded, never recovered"
// failure mode CLAUDE.md's contract-resilience section warns against.
func ReadLast() (*Entry, bool) {
	p := Path()
	if p == "" {
		return nil, false
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, false // missing is not corruption; nothing to quarantine
	}
	if info.Size() > maxEntryBytes {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("cache: ReadLast: %s is %d bytes (over the %d-byte sanity bound), quarantined to %s", p, info.Size(), maxEntryBytes, q)
		} else {
			log.Errorf("cache: ReadLast: %s is %d bytes (over the %d-byte sanity bound), quarantine failed: %v", p, info.Size(), maxEntryBytes, qerr)
		}
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		log.Debugf("cache: ReadLast miss (file unreadable: %v)", err)
		return nil, false
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("cache: ReadLast: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("cache: ReadLast: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return nil, false
	}
	return &e, true
}
