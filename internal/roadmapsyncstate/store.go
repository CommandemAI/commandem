// Package roadmapsyncstate holds the three DURABLE stores the field-level
// roadmap<->GitHub-Issue sync needs beyond the manifest itself, each following
// missionpollhealth.go's doctrine (schema-versioned, corruption-quarantined,
// store.WithLock-guarded, written only by an explicit path -- never implicitly):
//
//   - roadmap-sync-conflicts.json: the PENDING true conflicts a sync pass found
//     and could not auto-resolve, which the unified inbox surfaces as ONE card.
//   - roadmap-sync-rules.json: the REMEMBERED resolutions ("users do not want to
//     manually resolve repeatedly") -- a persistent per-field-kind decision and
//     one-shot per-conflict decisions, loaded into roadmap.RememberedRules and
//     passed into the PURE roadmap.Reconcile.
//   - roadmap-sync-poll-health.json: the SCHEDULED-poll health ledger, a no-write
//     observability record (separate from the manifest write-back the sync always
//     performs) of each background pass's per-project outcome.
//
// Plus the pure rate-limit guard the --poll-install surface reasons against
// (3 GETs x N_bindings x polls/hour vs GitHub's 5,000/hour token budget).
//
// It is the impure sibling of internal/roadmap (the pure merge): it imports
// roadmap for the conflict/rule vocabulary; roadmap never imports it.
package roadmapsyncstate

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// SchemaVersion is the shared write-ceiling for all three roadmap-sync state
// files. A file stamped higher was written by a newer commandem; the record
// paths refuse to rewrite it, the same ceiling discipline as
// mission-poll-health.json / links.json / monitor.json.
const SchemaVersion = 1

// -------------------- pending conflicts --------------------

// PendingConflict is one unresolved TRUE conflict awaiting an owner decision,
// scoped to the project it was found in. Field/Key/TaskTitle/Local/GitHub mirror
// roadmap.FieldConflict (short, human-readable summaries, never secrets).
type PendingConflict struct {
	Project      string    `json:"project"`
	Field        string    `json:"field"`
	Key          string    `json:"key"`
	MissionID    string    `json:"mission_id,omitempty"`
	MissionTitle string    `json:"mission_title,omitempty"`
	Issue        int       `json:"issue,omitempty"`
	TaskTitle    string    `json:"task_title,omitempty"`
	Local        string    `json:"local,omitempty"`
	GitHub       string    `json:"github,omitempty"`
	DetectedAt   time.Time `json:"detected_at"`
}

type conflictsState struct {
	SchemaVersion int               `json:"schema_version"`
	Conflicts     []PendingConflict `json:"conflicts"`
}

func conflictsPath() string { return support.Path("roadmap-sync-conflicts.json") }

func loadConflictsState() conflictsState {
	return loadJSON(conflictsPath(), func() conflictsState {
		return conflictsState{SchemaVersion: SchemaVersion, Conflicts: []PendingConflict{}}
	}, func(s *conflictsState) {
		if s.Conflicts == nil {
			s.Conflicts = []PendingConflict{}
		}
	})
}

// FromFieldConflict lifts a pure roadmap.FieldConflict into a project-scoped
// durable record (the detection -> store seam).
func FromFieldConflict(project string, c roadmap.FieldConflict, at time.Time) PendingConflict {
	return PendingConflict{
		Project: project, Field: c.Field, Key: c.Key,
		MissionID: c.MissionID, MissionTitle: c.MissionTitle, Issue: c.Issue,
		TaskTitle: c.TaskTitle, Local: c.Local, GitHub: c.GitHub, DetectedAt: at,
	}
}

// ReplaceMissionConflicts REPLACES the pending set for ONE mission (project +
// missionID) with the conflicts a single sync pass detected for it -- so a
// conflict that resolved (or that the two sides independently agreed on) CLEARS
// on the next pass that reconciles that mission, while every OTHER mission's
// entries (crucially including a mission SKIPPED this pass because its issue was
// unreachable) are untouched. A reconciled mission with no conflicts clears its
// own entries by passing an empty slice. latest-observation-per-MISSION, the
// analog of missionpollhealth's latest-per-binding.
func ReplaceMissionConflicts(project, missionID string, conflicts []PendingConflict) error {
	path := conflictsPath()
	if path == "" {
		return fmt.Errorf("no support directory for roadmap-sync-conflicts.json")
	}
	return store.WithLock(path, func() error {
		st := loadConflictsState()
		if st.SchemaVersion > SchemaVersion {
			return newerErr("roadmap-sync-conflicts.json", st.SchemaVersion)
		}
		kept := st.Conflicts[:0:0]
		for _, c := range st.Conflicts {
			if !(c.Project == project && c.MissionID == missionID) {
				kept = append(kept, c)
			}
		}
		kept = append(kept, conflicts...)
		sortConflicts(kept)
		st.Conflicts = kept
		return saveJSON(path, conflictsState{SchemaVersion: SchemaVersion, Conflicts: kept})
	})
}

// ListConflicts returns every pending conflict across all projects, newest
// first, read-only (the inbox producer reads these back in a later invocation).
func ListConflicts() []PendingConflict {
	out := append([]PendingConflict(nil), loadConflictsState().Conflicts...)
	sortConflicts(out)
	return out
}

// FindConflict returns the pending conflict with the given key, if any.
func FindConflict(key string) (PendingConflict, bool) {
	for _, c := range loadConflictsState().Conflicts {
		if c.Key == key {
			return c, true
		}
	}
	return PendingConflict{}, false
}

// RemoveConflict drops the pending conflict with the given key (after the owner
// resolves it). A missing key is a benign no-op.
func RemoveConflict(key string) error {
	path := conflictsPath()
	if path == "" {
		return fmt.Errorf("no support directory for roadmap-sync-conflicts.json")
	}
	return store.WithLock(path, func() error {
		st := loadConflictsState()
		if st.SchemaVersion > SchemaVersion {
			return newerErr("roadmap-sync-conflicts.json", st.SchemaVersion)
		}
		kept := st.Conflicts[:0:0]
		for _, c := range st.Conflicts {
			if c.Key != key {
				kept = append(kept, c)
			}
		}
		st.Conflicts = kept
		return saveJSON(path, conflictsState{SchemaVersion: SchemaVersion, Conflicts: kept})
	})
}

func sortConflicts(cs []PendingConflict) {
	sort.SliceStable(cs, func(i, j int) bool {
		if !cs[i].DetectedAt.Equal(cs[j].DetectedAt) {
			return cs[i].DetectedAt.After(cs[j].DetectedAt)
		}
		return cs[i].Key < cs[j].Key
	})
}

// -------------------- remembered rules --------------------

type projectRules struct {
	ByKind     map[string]string `json:"by_kind,omitempty"`
	ByConflict map[string]string `json:"by_conflict,omitempty"`
}

type rulesState struct {
	SchemaVersion int                     `json:"schema_version"`
	Projects      map[string]projectRules `json:"projects"`
}

func rulesPath() string { return support.Path("roadmap-sync-rules.json") }

func loadRulesState() rulesState {
	return loadJSON(rulesPath(), func() rulesState {
		return rulesState{SchemaVersion: SchemaVersion, Projects: map[string]projectRules{}}
	}, func(s *rulesState) {
		if s.Projects == nil {
			s.Projects = map[string]projectRules{}
		}
	})
}

// LoadRules returns one project's remembered resolutions as the PURE
// roadmap.RememberedRules value Reconcile consumes. Per-project so a task-conflict
// policy in one repo never silently governs another's.
func LoadRules(project string) roadmap.RememberedRules {
	pr := loadRulesState().Projects[project]
	return roadmap.RememberedRules{ByKind: copyMap(pr.ByKind), ByConflict: copyMap(pr.ByConflict)}
}

// RememberKind persists a per-field-kind decision for a project ("remember for
// this field kind" -- asked at most once). side must be app|github.
func RememberKind(project, kind, side string) error {
	if side != roadmap.ConflictSideApp && side != roadmap.ConflictSideGitHub {
		return fmt.Errorf("conflict side %q is not app or github", side)
	}
	return mutateRules(project, func(pr *projectRules) {
		if pr.ByKind == nil {
			pr.ByKind = map[string]string{}
		}
		pr.ByKind[kind] = side
	})
}

// RememberConflict persists a ONE-SHOT decision for a specific conflict key.
func RememberConflict(project, key, side string) error {
	if side != roadmap.ConflictSideApp && side != roadmap.ConflictSideGitHub {
		return fmt.Errorf("conflict side %q is not app or github", side)
	}
	return mutateRules(project, func(pr *projectRules) {
		if pr.ByConflict == nil {
			pr.ByConflict = map[string]string{}
		}
		pr.ByConflict[key] = side
	})
}

// ClearOneShotRules removes consumed one-shot (by-conflict) decisions for a
// project after a sync pass applied them (SyncAction.ResolvedConflictKeys).
func ClearOneShotRules(project string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	return mutateRules(project, func(pr *projectRules) {
		for _, k := range keys {
			delete(pr.ByConflict, k)
		}
	})
}

// ClearMissionOneShotRules prunes stale one-shot decisions observed before a
// clean sync pass's remote read. Under the rules lock, remove only observed
// mission-prefix keys whose current side still matches the snapshot; a newly
// inserted key or differently replaced decision was not observed by that pass
// and must survive. An empty prefix or snapshot is a no-op.
//
// Key/side equality cannot distinguish a same-value replacement or ABA; this
// bounded protection does not claim a generation identity or transaction across
// the remote read. The caller's detached observed map is never modified.
func ClearMissionOneShotRules(project, keyPrefix string, observed map[string]string) error {
	if keyPrefix == "" || len(observed) == 0 {
		return nil
	}
	return mutateRules(project, func(pr *projectRules) {
		for key, side := range observed {
			if strings.HasPrefix(key, keyPrefix) && pr.ByConflict[key] == side {
				delete(pr.ByConflict, key)
			}
		}
	})
}

func mutateRules(project string, fn func(*projectRules)) error {
	path := rulesPath()
	if path == "" {
		return fmt.Errorf("no support directory for roadmap-sync-rules.json")
	}
	return store.WithLock(path, func() error {
		st := loadRulesState()
		if st.SchemaVersion > SchemaVersion {
			return newerErr("roadmap-sync-rules.json", st.SchemaVersion)
		}
		pr := st.Projects[project]
		fn(&pr)
		if len(pr.ByKind) == 0 && len(pr.ByConflict) == 0 {
			delete(st.Projects, project)
		} else {
			st.Projects[project] = pr
		}
		return saveJSON(path, rulesState{SchemaVersion: SchemaVersion, Projects: st.Projects})
	})
}

// -------------------- scheduled-poll health --------------------

// Poll health result codes. Deliberately coarse + honest: a finer rate_limited
// class would require capturing gh's stderr, which the thin gh boundary does not
// do, so it is RESERVED (the ledger carries arbitrary codes additively) rather
// than fabricated.
const (
	PollResultOK          = "ok"
	PollResultUnreachable = "unreachable"  // the linked issues could not be read (offline / no remote)
	PollResultError       = "error"        // gh missing or the sync pass failed
	PollResultRateLimited = "rate_limited" // reserved; not emitted yet (see above)
)

func knownPollResult(r string) bool {
	switch r {
	case PollResultOK, PollResultUnreachable, PollResultError, PollResultRateLimited:
		return true
	}
	return false
}

// PollHealthObservation is ONE project's most recent scheduled-poll outcome.
type PollHealthObservation struct {
	Project string    `json:"project"`
	Result  string    `json:"result"`
	At      time.Time `json:"at"`
}

type pollHealthState struct {
	SchemaVersion int                     `json:"schema_version"`
	Observations  []PollHealthObservation `json:"observations"`
}

func pollHealthPath() string { return support.Path("roadmap-sync-poll-health.json") }

func loadPollHealthState() pollHealthState {
	return loadJSON(pollHealthPath(), func() pollHealthState {
		return pollHealthState{SchemaVersion: SchemaVersion, Observations: []PollHealthObservation{}}
	}, func(s *pollHealthState) {
		if s.Observations == nil {
			s.Observations = []PollHealthObservation{}
		}
	})
}

// RecordPollHealth persists one project's latest scheduled-poll outcome
// (latest-observation-PER-PROJECT, so a later ok overwrites an earlier failure).
// result must be a known code.
func RecordPollHealth(project, result string) error {
	if project == "" {
		return fmt.Errorf("poll health observation requires a project")
	}
	if !knownPollResult(result) {
		return fmt.Errorf("poll health result %q is not a known code", result)
	}
	path := pollHealthPath()
	if path == "" {
		return fmt.Errorf("no support directory for roadmap-sync-poll-health.json")
	}
	return store.WithLock(path, func() error {
		st := loadPollHealthState()
		if st.SchemaVersion > SchemaVersion {
			return newerErr("roadmap-sync-poll-health.json", st.SchemaVersion)
		}
		now := time.Now().UTC()
		for i := range st.Observations {
			if st.Observations[i].Project == project {
				st.Observations[i].Result, st.Observations[i].At = result, now
				return saveJSON(path, st)
			}
		}
		st.Observations = append(st.Observations, PollHealthObservation{Project: project, Result: result, At: now})
		return saveJSON(path, st)
	})
}

// LoadPollHealth returns every scheduled-poll observation, read-only.
func LoadPollHealth() []PollHealthObservation {
	return append([]PollHealthObservation(nil), loadPollHealthState().Observations...)
}

// -------------------- rate-limit guard (pure) --------------------

// GitHubHourlyBudget is GitHub's documented standard authenticated REST rate
// limit, per token, SHARED across all of commandem's gh usage on that login.
const GitHubHourlyBudget = 5000

// safeFraction is the share of the hourly budget a scheduled roadmap poll may
// consume by itself, leaving headroom for every OTHER gh-using feature
// (opportunistic --sync, reviews, pr, ...). Conservative on purpose: the guard
// protects a user from self-rate-limiting their whole account.
const safeFraction = 0.5

// GETsPerBinding is the per-binding per-pass cost the design doc measured
// ("a stamped target costs at most three GETs": user/login, repository, issue).
const GETsPerBinding = 3

// EstimateHourlyGETs returns the estimated GitHub GETs/hour a scheduled poll of
// nBindings at the given interval would cost: 3 x N x (polls/hour). A
// non-positive interval or binding count costs zero.
func EstimateHourlyGETs(nBindings int, interval time.Duration) int {
	if nBindings <= 0 || interval <= 0 {
		return 0
	}
	pollsPerHour := float64(time.Hour) / float64(interval)
	return int(float64(GETsPerBinding*nBindings)*pollsPerHour + 0.5)
}

// RateVerdict is the pure install-time decision for a chosen interval.
type RateVerdict struct {
	HourlyGETs int     // estimated GETs/hour this poll would cost
	Budget     int     // GitHubHourlyBudget
	SafeCap    int     // safeFraction * Budget
	OK         bool    // within the safe cap
	Fraction   float64 // HourlyGETs / Budget
}

// Verdict evaluates a chosen poll interval against the shared budget.
func Verdict(nBindings int, interval time.Duration) RateVerdict {
	hourly := EstimateHourlyGETs(nBindings, interval)
	safeCap := int(float64(GitHubHourlyBudget) * safeFraction)
	return RateVerdict{
		HourlyGETs: hourly,
		Budget:     GitHubHourlyBudget,
		SafeCap:    safeCap,
		OK:         hourly <= safeCap,
		Fraction:   float64(hourly) / float64(GitHubHourlyBudget),
	}
}

// -------------------- shared JSON helpers --------------------

// loadJSON reads a schema-versioned state file; a missing/unreadable file yields
// empty(), a CORRUPT file is quarantined (not silently returned empty, so the
// next record call can't overwrite recoverable bytes) then empty() -- the
// links.LoadState / missionpollhealth doctrine. normalize fixes nil slices/maps.
func loadJSON[T any](path string, empty func() T, normalize func(*T)) T {
	if path == "" {
		return empty()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return empty()
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		if q, qerr := store.QuarantineCorrupt(path); qerr == nil {
			log.Errorf("roadmapsyncstate: corrupt %s quarantined to %s: %v", path, q, err)
		} else {
			log.Errorf("roadmapsyncstate: corrupt %s (quarantine failed: %v): %v", path, qerr, err)
		}
		return empty()
	}
	normalize(&v)
	return v
}

func saveJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o644)
}

func newerErr(name string, found int) error {
	return fmt.Errorf("%s written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)", name, found, SchemaVersion)
}

func copyMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
