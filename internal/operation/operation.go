// Package operation is the durable record of an OPERATION ("op"): an ORDERED
// PLAN of stages (each stage ultimately one swarm), spanning however many
// quota windows it takes, that carries out a week's roadmap work and reports
// at the end. See the operation runner design note (internal).
//
// Renamed from (owner request) (Mission 850 P2, owner decision 2026-10-14): the
// word collided with the existing roadmap Campaign (registry.Campaign goal
// groups shown on the roadmap board), and the earlier `week plan`/`campaign`
// verb shape collided with the already-shipped `commandem week` and
// `commandem plan` commands. "op" is the plain, non-military noun; a STAGE
// is a dependency group, a LANE is one agent working one Mission -- the
// vocabulary this package, the `op` verb, and the design doc now share.
//
// An operation sits strictly above swarm on the same axis docs/
// design-swarms-workspace.md draws between swarm and fleet: fleet is standing
// capacity, a swarm is one bounded launch-to-report job, an operation is an
// authorization-to-final-report plan spanning multiple swarms. An operation
// record REFERENCES fleet/roadmap entities (project, Mission, account,
// swarm id) by their stable names and never copies their live state --
// mirroring swarm's own referencing discipline toward the entities IT
// references.
//
// P1 (this package's data model, durable storage, pure planner, dependency
// validation, and dry-run renderer) shipped with no CLI verb, no dispatch,
// and no spend. P2 adds the `op` verb (cmd/commandem/op.go): plan/ls/show/
// status/report/pause/resume/stop are wired to this store; `op start`
// (without --execute) VALIDATES and PERSISTS an approved plan only -- it
// still does not dispatch.
//
// P3 (Mission 850 task t-b7732e5f) adds `op start --execute`: an explicit,
// user-typed command (never a daemon or schedule, the rollout decision's
// gate) that dispatches a ready stage's lanes with a bounded fan-out through
// the SAME guarded runtime every conduct/orchestrate worker uses
// (cmd/commandem/op_dispatch.go -> runAcrossProjects: the RiskyToolDenylist
// floor, the kill switch, per-run turn/budget caps, receipts, queue-visible
// AgentRuns), then runs the stacked-batch integrator
// (internal/operationintegrate) over each finished stage before advancing to
// the next -- all synchronously inside that one invocation, which is what
// keeps "no daemon" true while still "advancing stages as dependencies
// finish." Stage.Launcher and Lane.SwarmWorker stay unused in P3 (dispatch
// is deliberately UNSTAMPED, not wired to internal/swarm, a scope reduction
// recorded honestly rather than silently -- see the "P3 implementation
// record" section in the operation runner design note (internal). Integration/SuiteRun/
// LaneVerdict are exactly the shape P1 reserved, now populated for real.
package operation

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// CurrentSchemaVersion is the record schema this binary writes. Store.Update
// refuses to rewrite a record stamped higher (a newer commandem wrote it), so
// a downgrade can never strip fields it does not know -- the same ceiling
// swarm's store already enforces (docs/contract-resilience.md).
// Schema 3 froze executable Mission bindings. Schema 4 preserves verifier-
// guard receipts and lets schema-3 execution/write ceilings refuse a downgrade.
// Schema 5 freezes editable route authorization; older writers/executors refuse it.
const CurrentSchemaVersion = 5

// Write-side bounds. A malformed or runaway planner proposal must never write
// an unbounded record; MaxStages/MaxLanesTotal are hard ceilings checked at
// Validate (the store refuses the write), the rest are per-field truncation
// caps checked at Bound (the store never refuses for these, it shortens).
const (
	MaxNameBytes        = 4 << 10
	MaxTaskBytes        = 8 << 10
	MaxSuiteOutputBytes = 4 << 10
	MaxEvents           = 500
	MaxEventDetail      = 280
	MaxNotes            = 64
	MaxStages           = 64
	MaxLanesTotal       = 256
)

// TruncationMarker ends any field the bounds shortened, so a reader never
// mistakes a cut-off string for the whole thing.
const TruncationMarker = " [truncated]"

// Status is the operation LIFECYCLE (vocab operation_statuses). Derived from
// its stages on every read (see Derive); the persisted field is a cache only.
type Status string

const (
	StatusDraft     Status = "draft"     // staged, never authorized
	StatusScheduled Status = "scheduled" // authorized; stages remain, nothing in flight right now
	StatusRunning   Status = "running"   // a stage is dispatching/running/integrating
	StatusPaused    Status = "paused"    // reserved for a future explicit pause verb (not set by Derive in P1)
	StatusStopping  Status = "stopping"  // stop/kill requested, something still winding down
	StatusFinished  Status = "finished"  // every stage done or skipped
	StatusStopped   Status = "stopped"   // stop/kill requested and everything terminal
	StatusDegraded  Status = "degraded"  // a stage needs owner attention and nothing later is running
)

// Statuses lists every Status (for a future contract/vocab.json assertion,
// once the CLI-shape decision lands and this crosses the wire boundary).
func Statuses() []Status {
	return []Status{StatusDraft, StatusScheduled, StatusRunning, StatusPaused, StatusStopping, StatusFinished, StatusStopped, StatusDegraded}
}

// Terminal reports whether no further scheduler action will change the
// operation's state.
func (s Status) Terminal() bool { return s == StatusFinished || s == StatusStopped }

// StageStatus is one stage's derived state (vocab operation_stage_statuses).
type StageStatus string

const (
	StagePending        StageStatus = "pending"         // not yet eligible: an earlier stage is not done/skipped
	StageReady          StageStatus = "ready"           // eligible to dispatch now (operation-level context)
	StageDispatching    StageStatus = "dispatching"     // dispatch initiated, no lane confirmed launched yet
	StageRunning        StageStatus = "running"         // at least one lane dispatched, integration not terminal
	StageIntegrating    StageStatus = "integrating"     // the stacked-batch integrator is running
	StageDone           StageStatus = "done"            // integration passed and landed (or every lane skipped)
	StageDegraded       StageStatus = "degraded"        // integration failed/conflicted/partial; needs the owner
	StageAwaitingReview StageStatus = "awaiting_review" // integration passed honestly but was NOT landed (AutoIntegrate is off, or `op integrate --execute` is still owed); needs the owner, nothing is broken (P3)
	StageSkipped        StageStatus = "skipped"         // every lane skipped (owner chose not to run this stage)
)

// StageStatuses lists every StageStatus.
func StageStatuses() []StageStatus {
	return []StageStatus{StagePending, StageReady, StageDispatching, StageRunning, StageIntegrating, StageDone, StageDegraded, StageAwaitingReview, StageSkipped}
}

// LaneState is one lane's launch state (vocab operation_lane_states). A
// launched lane's live phase is its AgentRun's, never copied here -- the
// same discipline swarm.WorkerState already holds toward AgentRun.
type LaneState string

const (
	LanePlanned    LaneState = "planned"    // authored, not yet dispatched
	LaneDispatched LaneState = "dispatched" // a worker run exists for it
	LaneIntegrated LaneState = "integrated" // its branch landed on trunk
	LaneSkipped    LaneState = "skipped"    // the owner removed it from the plan before dispatch
)

// LaneStates lists every LaneState.
func LaneStates() []LaneState {
	return []LaneState{LanePlanned, LaneDispatched, LaneIntegrated, LaneSkipped}
}

// EventKind classifies a recorded control-plane event (vocab operation_events).
type EventKind string

const (
	EventCreated         EventKind = "created"
	EventAuthorized      EventKind = "authorized" // `op start`: draft -> scheduled (P2: validates + persists only, no dispatch)
	EventStageDispatched EventKind = "stage_dispatched"
	EventStageFinished   EventKind = "stage_finished"
	EventStageIntegrated EventKind = "stage_integrated"
	EventStageSkipped    EventKind = "stage_skipped"
	EventStageHeldQuota  EventKind = "stage_held_quota"
	EventStageRerouted   EventKind = "stage_rerouted"
	EventLaneFailedOver  EventKind = "lane_failed_over"
	EventStopped         EventKind = "stopped"
	EventPaused          EventKind = "paused"
	EventResumed         EventKind = "resumed"
	EventBudgetNearCap   EventKind = "budget_near_cap"
	// EventLaneAdjusted is `op adjust` (P3): a still-planned lane was dropped
	// or added. Detail distinguishes which.
	EventLaneAdjusted EventKind = "lane_adjusted"
)

// EventKinds lists every EventKind.
func EventKinds() []EventKind {
	return []EventKind{EventCreated, EventAuthorized, EventStageDispatched, EventStageFinished, EventStageIntegrated,
		EventStageSkipped, EventStageHeldQuota, EventStageRerouted, EventLaneFailedOver,
		EventStopped, EventPaused, EventResumed, EventBudgetNearCap, EventLaneAdjusted}
}

// Event is one control-plane fact. Actor is (owner request), (owner request), or
// "scheduler" -- a control never happens anonymously (the swarm precedent).
type Event struct {
	At         time.Time `json:"at"`
	Kind       EventKind `json:"kind"`
	StageIndex *int      `json:"stage_index,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Actor      string    `json:"actor"`
}

// Caps are the per-lane turn/budget caps and the per-stage concurrency bound.
// Reused VERBATIM from swarm (never re-declared): a stage, once dispatched,
// becomes literally one swarm, and its Caps must be byte-for-byte swarm.Caps
// for that reuse to hold without a field-by-field translation layer.
type Caps = swarm.Caps

// Proc identifies a stage's launching process. Reused verbatim from swarm
// for the same reason as Caps.
type Proc = swarm.Proc

// SuiteRun is one run of the project's check_command over a stacked
// integration batch: the first full run, plus at most one single-rerun of a
// flaky leaf (see the operation runner design note (internal) section 7.2).
type SuiteRun struct {
	Scope       string                 `json:"scope"` // "full" | "rerun:<leaf>"
	Command     string                 `json:"command"`
	Passed      bool                   `json:"passed"` // actual suite outcome; guard evidence is separate
	DurationS   int                    `json:"duration_s"`
	Output      string                 `json:"output,omitempty"` // bounded/redacted tail
	At          time.Time              `json:"at"`
	VerifyGuard *VerifierGuardEvidence `json:"verify_guard,omitempty"` // nil = legacy/not observed
}

// LaneVerdict is one lane's GATE-HONESTY evidence, recorded by the
// integrator BEFORE it stacks anything (Mission 850 P3, owner decision 2:
// "a lane's own verify gate must be shown FAILING on the unchanged base
// before that lane is eligible to auto-merge"). This is the mechanized form
// of the project's own fan-out operating policy lesson ("`go build && go
// test` passes on the UNCHANGED repo" -- a vacuous gate accepts a no-op).
//
// Base is the lane's frozen Mission gate (or explicit legacy verify command)
// run in a scratch checkout of unchanged trunk; it must be behaviorally rejected
// (non-vacuous: the gate actually discriminates "done" from "not done").
// Branch is the SAME gate run against the lane's own branch; it must
// PASS (honest: the lane's "I'm done" claim is backed by its own gate).
// Eligible is true only when both hold; a lane that is not Eligible never
// disqualifies the OTHER lanes individually, but per the owner's "auto-merge
// only when ALL hold" framing it blocks AUTO-MERGE for the whole batch (see
// Integration.Status "awaiting_review") -- never a silent merge.
type LaneVerdict struct {
	LaneID       string                   `json:"lane_id"`
	Verify       string                   `json:"verify,omitempty"`
	BaseFailed   bool                     `json:"base_failed"`             // true = non-vacuous (good)
	BaseOutput   string                   `json:"base_output,omitempty"`   // bounded tail
	BranchPassed bool                     `json:"branch_passed"`           // true = honest (good)
	BranchOutput string                   `json:"branch_output,omitempty"` // bounded tail
	Eligible     bool                     `json:"eligible"`
	Reason       string                   `json:"reason,omitempty"` // set when not Eligible
	BaseGate     *gatecontract.GateResult `json:"base_gate,omitempty"`
	BranchGate   *gatecontract.GateResult `json:"branch_gate,omitempty"`
}

// Integration is the stacked-batch result for one stage. Status values:
// "pending" (not yet attempted), "running" (in progress), "passed" (the
// stack's full suite passed AND it auto-merged), "awaiting_review" (every
// gate was honest and the suite passed, but it was NOT landed -- AutoIntegrate
// is off, or a vacuous/dishonest lane gate blocked the whole batch), "failed"
// (the stacked suite itself failed), "conflict" (a lane could not be
// stacked), "partial" (some lanes landed, some did not -- reserved for a
// future multi-attempt integrate, unused by the P3 single-pass integrator).
type Integration struct {
	Status       string        `json:"status"`
	StackedAt    *time.Time    `json:"stacked_at,omitempty"`
	Order        []string      `json:"order"` // lane ids, the stacking order actually used
	LaneVerdicts []LaneVerdict `json:"lane_verdicts,omitempty"`
	SuiteRuns    []SuiteRun    `json:"suite_runs"`
	Landed       []string      `json:"landed"`     // lane ids that made it to trunk
	Conflicted   []string      `json:"conflicted"` // lane ids left on their own branch, unresolved
	Notes        []string      `json:"notes"`
}

// Lane is one unit of dispatch: one project, one roadmap Mission, one task.
// DependsOn is a durable SNAPSHOT of the dependency edges the planner saw at
// build time (the owner-reviewed plan's authored order is what stands, per
// the operation runner design note (internal) section 3.5 -- an operation never re-walks
// the live roadmap graph to re-derive its own stage order).
type Lane struct {
	ID            string   `json:"id"`          // "s<stage>-l<n>", stable, never reused
	Project       string   `json:"project"`     // registry name (reference)
	MissionRef    string   `json:"mission_ref"` // "<project>@m-xxxxxxxx" (roadmap.MissionRef.String())
	Title         string   `json:"title,omitempty"`
	Task          string   `json:"task"` // the exact dispatch prompt
	DependsOn     []string `json:"depends_on,omitempty"`
	ResourceClass string   `json:"resource_class,omitempty"` // "" (generic) | "native-build" | ...
	Account       string   `json:"account,omitempty"`        // "" = role-resolved per project
	Agent         string   `json:"agent,omitempty"`
	Model         string   `json:"model,omitempty"`
	// Theater carries the Mission's own Campaign.Theater (theater synergy
	// #5, orchestration/evidence/theater-synergies-20261029/DESIGN.md
	// section 5) -- frozen at plan time like every other route input. At
	// authorization (opRouteResolveRole), a non-empty Theater adds a
	// THIRD role-resolution layer (manifest > theater > global > default,
	// roles.ResolveForTheater) that a lane with no Agent/Model override of
	// its own routes through automatically. Empty means no theater
	// applies, the unchanged pre-theater behavior.
	Theater                 string                     `json:"theater,omitempty"`
	RouteMode               string                     `json:"route_mode,omitempty"`
	RouteRevision           string                     `json:"route_revision,omitempty"`
	AuthorizedRoute         *AuthorizedRoute           `json:"authorized_route,omitempty"`
	RouteEscalationRefusals int                        `json:"route_escalation_refusals,omitempty"`
	MaxTurns                int                        `json:"max_turns,omitempty"`      // 0 = operation/stage default
	MaxBudgetUSD            float64                    `json:"max_budget_usd,omitempty"` // 0 = operation/stage default
	EstCostUSD              float64                    `json:"est_cost_usd,omitempty"`   // planner's conservative estimate
	Verify                  string                     `json:"verify,omitempty"`         // explicit legacy command; empty fallback is review-only repo health
	GateContract            *gatecontract.GateContract `json:"gate_contract,omitempty"`  // frozen Mission outcome definition
	SwarmWorker             string                     `json:"swarm_worker,omitempty"`   // "w<N>" once dispatched (P2+, unused -- P3 dispatches unstamped, see the operation runner design note (internal)'s "P3 implementation record" section)

	// StudyIntents preserves only the reviewed explicit reference/phase.
	StudyIntents []StudyIntent `json:"study_intents,omitempty"`

	// RunID and State identify an admitted dispatch: the Operation-only
	// publisher may save them after its queue record and limit policy are
	// durable, before worktree creation or provider entry. Admission does not
	// prove that a provider entered, produced a change, or completed a turn.
	// Branch, DiffStat, Reason and Err are saved when dispatch returns,
	// including a pre-provider refusal. An empty Branch is meaningful as a
	// no-change outcome only with the returned dispatch evidence. Mission outcome
	// proof is still required before completion can advance a dependent
	// stage; a clean sentinel alone does not establish Mission completion.
	// Tip is the commit Branch pointed at when the dispatch returned. Integration
	// uses it instead of re-reading the ref, which a run could have moved.
	Tip      string    `json:"tip,omitempty"`
	Branch   string    `json:"branch,omitempty"`   // the branch the dispatch left in the project's repo, if any
	DiffStat string    `json:"diffstat,omitempty"` // short diffstat of Branch vs trunk at dispatch time
	Reason   string    `json:"reason,omitempty"`   // the autopilot stop reason ("sentinel", "max-turns", "error", ...)
	RunID    string    `json:"run_id,omitempty"`   // the queue-visible AgentRun id (commandem queue / kill --run)
	Err      string    `json:"error,omitempty"`    // set when the dispatch itself errored
	State    LaneState `json:"state"`
}

// Stage is one ordered step of the plan. Index is the structural execution
// dependency: stage N+1 never dispatches before stage N reaches a terminal,
// reviewed state (Derive / the operation runner design note (internal) section 7.4).
type Stage struct {
	Index        int          `json:"index"` // 0-based, execution order
	Name         string       `json:"name,omitempty"`
	Lanes        []Lane       `json:"lanes"`
	Status       StageStatus  `json:"status"` // derived cache; see Derive/DeriveStageStatus
	SwarmID      string       `json:"swarm_id,omitempty"`
	Launcher     *Proc        `json:"launcher,omitempty"`
	Integration  *Integration `json:"integration,omitempty"`
	DispatchedAt *time.Time   `json:"dispatched_at,omitempty"`
	EndedAt      *time.Time   `json:"ended_at,omitempty"`
}

// Operation is the per-plan record (<support>/operations/<id>.json).
type Operation struct {
	SchemaVersion int    `json:"schema_version"`
	RouteVersion  int    `json:"route_version,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	Week          string `json:"week,omitempty"` // ISO week id, if planner-authored ("2026-W42")
	// Theater, when the plan was scoped with `op plan --theater <name>`, is
	// the cross-project theater name frozen into the draft at plan time --
	// the same way Week is frozen in, never re-derived on a later read. ""
	// means the plan was not theater-scoped (ordinary [op]/--tag eligibility
	// only). Additive/omitempty: an older record with no Theater round-trips
	// unchanged, and this is a plain informational field (display + audit),
	// not re-applied as a filter on resume/adjust/dispatch.
	Theater        string     `json:"theater,omitempty"`
	Status         Status     `json:"status"` // derived cache; see Derive
	Stages         []Stage    `json:"stages"`
	TotalBudgetUSD float64    `json:"total_budget_usd,omitempty"` // planning figure only, NOT enforced (never summed or checked at dispatch); 0 = none declared
	SpentUSD       float64    `json:"spent_usd"`                  // running sum, updated at stage close (P2+)
	Caps           Caps       `json:"caps"`                       // default per-lane caps; stages may override (P2+)
	AutoIntegrate  bool       `json:"auto_integrate"`
	StopRequested  *time.Time `json:"stop_requested,omitempty"`
	KillRequested  *time.Time `json:"kill_requested,omitempty"`
	// PausedAt, when set, is `op pause`: graceful ("finish the active stage,
	// dispatch nothing new"), resumable (PausedAt cleared, never a
	// StopRequested-style terminal flag). P2 has no scheduler yet (nothing
	// ever becomes active), so this field's only effect today is the
	// persisted intent a P3 scheduler will read; Derive already honors it.
	PausedAt      *time.Time `json:"paused_at,omitempty"`
	Events        []Event    `json:"events,omitempty"`
	DroppedEvents int        `json:"dropped_events,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
}

// Sentinel errors. Callers errors.Is them to tell a refused control apart
// from a persistence failure (the swarm precedent).
var (
	ErrNotFound      = errors.New("operation not found")
	ErrExists        = errors.New("operation already exists")
	ErrAmbiguous     = errors.New("ambiguous operation reference")
	ErrNewerSchema   = errors.New("operation record written by a newer commandem")
	ErrTooManyStages = errors.New("operation has more stages than MaxStages allows")
	ErrTooManyLanes  = errors.New("operation has more lanes than MaxLanesTotal allows")
	ErrDuplicateLane = errors.New("duplicate lane id")
)

var idRE = regexp.MustCompile(`^op-\d{10}-[0-9a-f]{12}$`)

// NewID returns a sortable, collision-resistant operation id: "op-" + unix
// seconds + 6 random bytes.
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("op-%d-%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

// IsID reports whether s is a well-formed operation id. Store paths are built
// only from ids that pass this, so a reference can never escape the
// operations dir.
func IsID(s string) bool { return idRE.MatchString(s) }

// New returns a fresh draft record with a created event. Stages/Lanes are
// added by the caller (typically the planner's output, or a future
// hand-authoring path) before Create persists it.
func New(name, week string, now time.Time) *Operation {
	c := &Operation{
		SchemaVersion: CurrentSchemaVersion,
		ID:            NewID(),
		Name:          name,
		Week:          week,
		Status:        StatusDraft,
		Stages:        []Stage{},
		CreatedAt:     now.UTC(),
	}
	c.AppendEvent(Event{At: now, Kind: EventCreated, Actor: "owner"})
	return c
}

// AppendEvent records e, keeping at most MaxEvents (oldest dropped, counted).
func (c *Operation) AppendEvent(e Event) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.At = e.At.UTC()
	e.Detail = truncate(e.Detail, MaxEventDetail)
	c.Events = append(c.Events, e)
	if over := len(c.Events) - MaxEvents; over > 0 {
		c.Events = append([]Event(nil), c.Events[over:]...)
		c.DroppedEvents += over
	}
}

// LaneCount returns the total lane count across every stage.
func (c *Operation) LaneCount() int {
	n := 0
	for _, g := range c.Stages {
		n += len(g.Lanes)
	}
	return n
}

// Validate reports a STRUCTURAL problem that must refuse the write outright
// (never silently truncated): too many stages/lanes, or a duplicate lane id.
// Bound (below) handles the field-length truncations that are safe to apply
// silently.
func (c *Operation) Validate() error {
	if c.SchemaVersion > CurrentSchemaVersion {
		return fmt.Errorf("%w (v%d > v%d): refusing execution or write; update commandem", ErrNewerSchema, c.SchemaVersion, CurrentSchemaVersion)
	}
	if len(c.Stages) > MaxStages {
		return fmt.Errorf("%w: %d > %d", ErrTooManyStages, len(c.Stages), MaxStages)
	}
	if n := c.LaneCount(); n > MaxLanesTotal {
		return fmt.Errorf("%w: %d > %d", ErrTooManyLanes, n, MaxLanesTotal)
	}
	seen := make(map[string]bool)
	for _, g := range c.Stages {
		for _, l := range g.Lanes {
			if err := validateStudyIntents(l); err != nil {
				return err
			}
			if err := validateLaneGate(l); err != nil {
				return err
			}
			if seen[l.ID] {
				return fmt.Errorf("%w: %s", ErrDuplicateLane, l.ID)
			}
			seen[l.ID] = true
		}
	}
	if err := validateGatePayloads(c); err != nil {
		return err
	}
	return validateRoutePayloads(c)
}

// Bound applies every write-side truncation cap. Store calls it before each
// write so no path can persist an unbounded record.
func (c *Operation) Bound() {
	c.Name = truncate(c.Name, MaxNameBytes)
	c.Theater = truncate(c.Theater, MaxNameBytes)
	for gi := range c.Stages {
		g := &c.Stages[gi]
		for li := range g.Lanes {
			g.Lanes[li].Task = truncate(g.Lanes[li].Task, MaxTaskBytes)
		}
		if g.Integration != nil {
			if over := len(g.Integration.Notes) - MaxNotes; over > 0 {
				g.Integration.Notes = append([]string(nil), g.Integration.Notes[over:]...)
			}
			for si := range g.Integration.SuiteRuns {
				g.Integration.SuiteRuns[si].Output = truncate(g.Integration.SuiteRuns[si].Output, MaxSuiteOutputBytes)
				g.Integration.SuiteRuns[si].VerifyGuard = BoundVerifierGuard(g.Integration.SuiteRuns[si].VerifyGuard)
			}
			for vi := range g.Integration.LaneVerdicts {
				g.Integration.LaneVerdicts[vi].BaseOutput = truncate(g.Integration.LaneVerdicts[vi].BaseOutput, MaxSuiteOutputBytes)
				g.Integration.LaneVerdicts[vi].BranchOutput = truncate(g.Integration.LaneVerdicts[vi].BranchOutput, MaxSuiteOutputBytes)
				g.Integration.LaneVerdicts[vi].BaseGate = boundedGateResult(g.Integration.LaneVerdicts[vi].BaseGate)
				g.Integration.LaneVerdicts[vi].BranchGate = boundedGateResult(g.Integration.LaneVerdicts[vi].BranchGate)
			}
		}
	}
	for i := range c.Events {
		c.Events[i].Detail = truncate(c.Events[i].Detail, MaxEventDetail)
	}
	if over := len(c.Events) - MaxEvents; over > 0 {
		c.Events = append([]Event(nil), c.Events[over:]...)
		c.DroppedEvents += over
	}
}

// truncate shortens s to at most n bytes (marker included) on a rune
// boundary (the swarm precedent, verbatim).
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len(TruncationMarker)
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && !utf8RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + TruncationMarker
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }
