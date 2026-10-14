package vulnscan

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// CurrentSchemaVersion is the vulnscan.json schema this binary writes. A
// loaded file stamped higher was written by a newer commandem; MutateState
// refuses to rewrite it so a downgrade can't strip its fields (the additive-
// only + schema-ceiling contract in CLAUDE.md, same as monitor/health).
const CurrentSchemaVersion = 1

// resolvedRetention is how long a resolved finding lingers in state (so a
// "resolved since last scan" view is possible) before it is pruned. Resolved
// findings never count toward attention.
const resolvedRetention = 14 * 24 * time.Hour

// VulnState is the persisted vulnerability-scan state, written to
// ~/Library/Application Support/commandem/vulnscan.json via store.WriteAtomic.
type VulnState struct {
	SchemaVersion int                     `json:"schema_version"`
	Projects      map[string]ProjectVulns `json:"projects"`
}

// ProjectVulns is one project's recorded scan. Counts are the ACTIVE rollup
// (findings still present in the latest scan); the attention rule keys on
// Counts.Critical/High. Skipped records a scan that ran but had nothing to
// scan (no supported manifests), so `--json` staleness is visible rather
// than implied by a bare empty findings list.
type ProjectVulns struct {
	ScannedAt  time.Time       `json:"scanned_at"`
	Skipped    bool            `json:"skipped,omitempty"`
	SkipReason string          `json:"skip_reason,omitempty"`
	Counts     Counts          `json:"counts"`
	Findings   []StoredFinding `json:"findings"`
}

// StoredFinding is a Finding plus its lifecycle timestamps. FirstSeen carries
// forward across scans while the finding persists; ResolvedAt is stamped when
// a finding disappears from a scan (and it is pruned after resolvedRetention).
type StoredFinding struct {
	Finding
	FirstSeen  time.Time `json:"first_seen"`
	ResolvedAt time.Time `json:"resolved_at,omitempty"`
}

// MarshalJSON omits ResolvedAt when zero (the common, meaningful case: an
// ACTIVE finding, see Active() below) -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (s StoredFinding) MarshalJSON() ([]byte, error) {
	type wire StoredFinding
	return json.Marshal(struct {
		wire
		ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	}{
		wire:       wire(s),
		ResolvedAt: wiretime.Ptr(s.ResolvedAt),
	})
}

// Active reports whether the finding is currently present (not resolved).
func (s StoredFinding) Active() bool { return s.ResolvedAt.IsZero() }

// ActiveFindings returns only the currently-present findings.
func (pv ProjectVulns) ActiveFindings() []Finding {
	var out []Finding
	for _, sf := range pv.Findings {
		if sf.Active() {
			out = append(out, sf.Finding)
		}
	}
	return out
}

func statePath() string { return support.Path("vulnscan.json") }

func emptyState() VulnState {
	return VulnState{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectVulns{}}
}

// LoadState reads vulnscan.json. Returns an empty state if the file is
// missing or unreadable. A corrupt file is QUARANTINED (renamed to
// vulnscan.json.corrupt) rather than silently returned empty and then
// overwritten -- the state-file resilience doctrine in CLAUDE.md.
func LoadState() VulnState {
	p := statePath()
	if p == "" {
		return emptyState()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return emptyState()
	}
	var vs VulnState
	if err := json.Unmarshal(data, &vs); err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("vulnscan: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("vulnscan: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return emptyState()
	}
	if vs.Projects == nil {
		vs.Projects = map[string]ProjectVulns{}
	}
	return vs
}

// SaveState persists the state atomically (fsync + tmp+rename).
func SaveState(vs VulnState) error {
	p := statePath()
	if p == "" {
		return nil
	}
	vs.SchemaVersion = CurrentSchemaVersion
	data, err := json.MarshalIndent(vs, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// MutateState runs load -> update -> save under a cross-process lock, so a
// `commandem vulns` one-shot and the `--watch` loop can't lose each other's
// writes. The schema-version ceiling refuses to rewrite a file a newer
// commandem wrote (a future-schema file parses fine -- unknown keys ignored --
// so it never reaches the quarantine branch, only the ceiling).
func MutateState(update func(*VulnState)) error {
	return store.WithLock(statePath(), func() error {
		state := LoadState()
		if state.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("vulnscan.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				state.SchemaVersion, CurrentSchemaVersion)
		}
		update(&state)
		return SaveState(state)
	})
}

// MergeReport folds a fresh scan Report into a project's prior state,
// preserving FirstSeen for findings that persist, stamping ResolvedAt on
// findings that disappeared, and pruning resolved findings past the
// retention window. It is PURE (now is injected) so the lifecycle logic is
// unit-tested without a clock or the scanner.
//
// A NoManifests report (osv-scanner found nothing to scan) resolves every
// prior finding: the project genuinely has no declared deps to be vulnerable.
func MergeReport(prior ProjectVulns, r Report, now time.Time) ProjectVulns {
	priorByKey := make(map[string]StoredFinding, len(prior.Findings))
	for _, sf := range prior.Findings {
		priorByKey[sf.key()] = sf
	}

	seen := make(map[string]bool, len(r.Findings))
	var out []StoredFinding
	for _, f := range r.Findings {
		k := f.key()
		seen[k] = true
		sf := StoredFinding{Finding: f, FirstSeen: now}
		if p, ok := priorByKey[k]; ok && !p.FirstSeen.IsZero() {
			sf.FirstSeen = p.FirstSeen // carry forward; ResolvedAt cleared (active again)
		}
		out = append(out, sf)
	}

	// Carry forward prior findings that disappeared this scan: stamp
	// ResolvedAt (once) and keep them until the retention window elapses.
	for _, p := range prior.Findings {
		if seen[p.key()] {
			continue
		}
		if p.ResolvedAt.IsZero() {
			p.ResolvedAt = now
		}
		if now.Sub(p.ResolvedAt) <= resolvedRetention {
			out = append(out, p)
		}
	}

	pv := ProjectVulns{
		ScannedAt: r.ScannedAt,
		Skipped:   r.NoManifests,
		Findings:  out,
	}
	if r.NoManifests {
		pv.SkipReason = "no supported manifests found"
	}
	pv.Counts = CountBy(pv.ActiveFindings())
	return pv
}
