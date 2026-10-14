package codescan

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// CurrentSchemaVersion is the codescan.json schema this binary writes. A
// loaded file stamped higher was written by a newer commandem; MutateState
// refuses to rewrite it (the additive-only + schema-ceiling contract in
// CLAUDE.md, same as vulnscan/monitor/health).
const CurrentSchemaVersion = 1

// maxStoredFindings bounds how many findings persist per project, so one
// large/legacy repo's first scan can't blow up codescan.json. Counts
// (ProjectScan.Counts) are computed over the FULL finding set before
// truncation, so the severity rollup (and attention) stays accurate even
// when the detail list is capped; Truncated discloses the cap was hit.
const maxStoredFindings = 300

// State is the persisted code-content-scan state, written to
// ~/Library/Application Support/commandem/codescan.json via
// store.WriteAtomic.
type State struct {
	SchemaVersion int                    `json:"schema_version"`
	Projects      map[string]ProjectScan `json:"projects"`
}

// ProjectScan is one project's last recorded scan. Skipped distinguishes
// "ran, nothing to scan" (not a git repo) from "ran, scanned, zero findings"
// -- so a status read never silently reads a skip as a clean result (the
// same honesty mergeVulnState's ProjectVulns.Skipped already carries).
type ProjectScan struct {
	ScannedAt    time.Time `json:"scanned_at"`
	FilesScanned int       `json:"files_scanned,omitempty"`
	Truncated    bool      `json:"truncated,omitempty"`
	Skipped      bool      `json:"skipped,omitempty"`
	SkipReason   string    `json:"skip_reason,omitempty"`
	Counts       Counts    `json:"counts"`
	Findings     []Finding `json:"findings"`
}

func statePath() string { return support.Path("codescan.json") }

func emptyState() State {
	return State{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectScan{}}
}

// LoadState reads codescan.json. Returns an empty state if the file is
// missing or unreadable. A corrupt file is QUARANTINED (renamed to
// codescan.json.corrupt) rather than silently returned empty and then
// overwritten -- the state-file resilience doctrine in CLAUDE.md.
func LoadState() State {
	p := statePath()
	if p == "" {
		return emptyState()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return emptyState()
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("codescan: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("codescan: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return emptyState()
	}
	if s.Projects == nil {
		s.Projects = map[string]ProjectScan{}
	}
	return s
}

// SaveState persists the state atomically (fsync + tmp+rename).
func SaveState(s State) error {
	p := statePath()
	if p == "" {
		return nil
	}
	s.SchemaVersion = CurrentSchemaVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// MutateState runs load -> update -> save under a cross-process lock, so
// concurrent `commandem codescan` invocations (fleet-wide fanout writing per
// project) can't lose each other's writes. The schema-version ceiling
// refuses to rewrite a file a newer commandem wrote.
func MutateState(update func(*State)) error {
	return store.WithLock(statePath(), func() error {
		s := LoadState()
		if s.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("codescan.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				s.SchemaVersion, CurrentSchemaVersion)
		}
		update(&s)
		return SaveState(s)
	})
}

// BuildProjectScan turns a raw scan (all findings, uncapped) into the
// persisted shape: counts over the full set, findings capped at
// maxStoredFindings with Truncated disclosed.
func BuildProjectScan(now time.Time, filesScanned int, findings []Finding) ProjectScan {
	ps := ProjectScan{
		ScannedAt:    now,
		FilesScanned: filesScanned,
		Counts:       CountBy(findings),
		Findings:     findings,
	}
	if len(findings) > maxStoredFindings {
		ps.Findings = findings[:maxStoredFindings]
		ps.Truncated = true
	}
	return ps
}
