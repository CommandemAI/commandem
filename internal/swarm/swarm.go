// Package swarm is the durable record of a SWARM: one bounded, time-boxed job
// (one goal -> a roster of worker runs launched together -> a report) that runs
// ON the fleet. See the swarms workspace design note (internal).
//
// The record REFERENCES fleet entities (project, surface/node, account Profile,
// role, run id) by their stable names and never copies their live state: a
// worker's phase is read from its agents.AgentRun, project health from the
// registry, node reachability from `fleet`. The one deliberate exception is the
// per-worker Outcome snapshot, which holds what the swarm PRODUCED because
// receipts.jsonl rolls over at 500 lines.
//
// Status is DERIVED (Derive) from member runs on every read; the persisted
// Status field is only a cache, so a launcher that crashes before recording a
// terminal state cannot leave the record lying.
//
// Nothing in this package starts work. A swarm is user-invoked and one-shot;
// there is no always-on swarm.
package swarm

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// CurrentSchemaVersion is the record schema this binary writes. Store.Update
// refuses to rewrite a record stamped higher (a newer commandem wrote it), so a
// downgrade can never strip fields it does not know.
const CurrentSchemaVersion = 1

// Write-side bounds. These keep a record small and its JSON cheap to poll; the
// app ports its own (smaller) render caps on top -- a read cap is not a render
// cap.
const (
	MaxGoalBytes      = 4 << 10
	MaxTaskBytes      = 8 << 10
	MaxSynthesisBytes = 16 << 10
	MaxEvents         = 500
	MaxEventDetail    = 280
	MaxWorkers        = 256
)

// TruncationMarker ends any field the bounds shortened, so a reader never
// mistakes a cut-off synthesis for the whole thing.
const TruncationMarker = " [truncated]"

// Status is the swarm LIFECYCLE (vocab swarm_statuses). Outcome lives on the
// separate Verdict axis: a stopped swarm can still be a partial success.
type Status string

const (
	StatusLaunching Status = "launching" // launcher alive, nothing launched yet
	StatusRunning   Status = "running"   // a worker is in flight, or pending with a live launcher
	StatusStopping  Status = "stopping"  // stop requested, members still winding down
	StatusFinished  Status = "finished"  // every non-removed worker terminal
	StatusStopped   Status = "stopped"   // stop requested and everything terminal
	StatusAbandoned Status = "abandoned" // launcher died with workers it can never start
)

// Statuses lists every Status (asserted against contract/vocab.json).
func Statuses() []Status {
	return []Status{StatusLaunching, StatusRunning, StatusStopping, StatusFinished, StatusStopped, StatusAbandoned}
}

// Terminal reports whether no further worker can change the swarm's state.
func (s Status) Terminal() bool {
	return s == StatusFinished || s == StatusStopped || s == StatusAbandoned
}

// Verdict is the swarm OUTCOME (vocab swarm_verdicts).
type Verdict string

const (
	VerdictPass       Verdict = "pass"
	VerdictPartial    Verdict = "partial"
	VerdictFail       Verdict = "fail"
	VerdictIncomplete Verdict = "incomplete"
)

// Verdicts lists every Verdict (asserted against contract/vocab.json).
func Verdicts() []Verdict {
	return []Verdict{VerdictPass, VerdictPartial, VerdictFail, VerdictIncomplete}
}

// WorkerState is a roster entry's launch state (vocab swarm_worker_states).
// A launched worker's live phase is its AgentRun's, never copied here.
type WorkerState string

const (
	WorkerPending  WorkerState = "pending"
	WorkerLaunched WorkerState = "launched"
	WorkerRemoved  WorkerState = "removed"
)

// WorkerStates lists every WorkerState (asserted against contract/vocab.json).
func WorkerStates() []WorkerState {
	return []WorkerState{WorkerPending, WorkerLaunched, WorkerRemoved}
}

// Origin names the surface the owner launched the swarm from (vocab
// swarm_origins).
type Origin string

const (
	OriginConduct     Origin = "conduct"
	OriginOrchestrate Origin = "orchestrate" // per-project --task fan-out
	OriginBroadcast   Origin = "broadcast"   // orchestrate --goal across projects
	OriginRecipe      Origin = "recipe"      // recipe run --all/--group/--tag --execute
	OriginTemplate    Origin = "template"    // swarm run <template>
)

// Origins lists every Origin (asserted against contract/vocab.json).
func Origins() []Origin {
	return []Origin{OriginConduct, OriginOrchestrate, OriginBroadcast, OriginRecipe, OriginTemplate}
}

// EventKind classifies a recorded control-plane event (vocab swarm_events).
type EventKind string

const (
	EventCreated        EventKind = "created"
	EventWorkerLaunched EventKind = "worker_launched"
	EventWorkerFinished EventKind = "worker_finished"
	EventWorkerAdded    EventKind = "worker_added"
	EventWorkerRemoved  EventKind = "worker_removed"
	EventSteered        EventKind = "steered"
	EventWorkerKilled   EventKind = "worker_killed"
	EventStopRequested  EventKind = "stop_requested"
	EventCapsChanged    EventKind = "caps_changed"
	EventSynthesized    EventKind = "synthesized"
	EventMergeLanded    EventKind = "merge_landed"
	EventMergeConflict  EventKind = "merge_conflict"
	EventMergeAssist    EventKind = "merge_assist"
)

// EventKinds lists every EventKind (asserted against contract/vocab.json).
func EventKinds() []EventKind {
	return []EventKind{EventCreated, EventWorkerLaunched, EventWorkerFinished, EventWorkerAdded,
		EventWorkerRemoved, EventSteered, EventWorkerKilled, EventStopRequested, EventCapsChanged,
		EventSynthesized, EventMergeLanded, EventMergeConflict, EventMergeAssist}
}

// TemplateRef pins the exact template version a swarm was launched from.
type TemplateRef struct {
	Name     string `json:"name"`
	Version  int    `json:"version"`
	Revision string `json:"revision"`
}

// Caps are the per-worker turn/budget caps and the concurrency bound the
// swarm was launched with. Live per-run changes are recorded as caps_changed
// events and applied through the per-run caps override, not by rewriting a
// running worker's record.
type Caps struct {
	MaxTurns     int     `json:"max_turns,omitempty"`
	MaxBudgetUSD float64 `json:"max_budget_usd,omitempty"`
	Fanout       int     `json:"fanout,omitempty"`
}

// Proc identifies the launching process (pid + `ps lstart`, the pid-reuse
// defence used by the run reconciler).
type Proc struct {
	PID         int    `json:"pid"`
	ProcStarted string `json:"proc_started,omitempty"`
}

// Event is one control-plane fact. Actor is (owner request), (owner request), or
// "plugin:<name>" -- a control never happens anonymously.
type Event struct {
	At     time.Time `json:"at"`
	Kind   EventKind `json:"kind"`
	Worker string    `json:"worker,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Actor  string    `json:"actor"`
}

// Outcome is the worker's result, snapshotted when it finishes. Field names
// match agents.Receipt so the report can fall back to a live receipt join
// while a swarm is still running.
type Outcome struct {
	Phase         string    `json:"phase"`
	Reason        string    `json:"reason,omitempty"`
	Err           string    `json:"err,omitempty"`
	CostUSD       float64   `json:"cost_usd,omitempty"`
	Turns         int       `json:"turns,omitempty"`
	DurationS     int       `json:"duration_s,omitempty"`
	InTokens      int64     `json:"in_tokens,omitempty"`
	OutTokens     int64     `json:"out_tokens,omitempty"`
	Graded        string    `json:"graded,omitempty"`
	GradeDetail   string    `json:"grade_detail,omitempty"`
	DiffStat      string    `json:"diff_stat,omitempty"`
	VerifyFails   int       `json:"verify_fails,omitempty"`
	VacuousVerify bool      `json:"vacuous_verify,omitempty"`
	FinishedAt    time.Time `json:"finished_at,omitempty"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits FinishedAt when
// zero, unlike several siblings in this sweep. Outcome is anonymously
// embedded in ReportWorker (report.go) alongside Worker -- a method on
// Outcome would get PROMOTED to ReportWorker too, silently dropping
// Worker's own fields (Branch, State, ...) and ReportWorker's own
// Passed/Ungraded/Unverified from `swarm show`/`swarm report --json`
// (confirmed by a real test failure, TestSwarmShowJSONDerivesStatus,
// before this was caught -- the same hazard as project.Project and
// agents.AgentRun; see their matching notes). No menubar/iOS surface
// consumes swarm JSON yet (verified: no Swift file decodes a distinctive
// swarm field), so left as a disclosed gap rather than threading a
// ReportWorker-level fix through ~30 flattened fields for an
// unconsumed surface.

// Worker is one roster entry. Project/Surface/Account/Role are REFERENCES to
// fleet entities; RunID links the live AgentRun.
type Worker struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Surface string `json:"surface"`
	Role    string `json:"role,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Account string `json:"account,omitempty"`
	Loadout string `json:"loadout,omitempty"` // provenance label only; the app expands Loadouts
	// PoolReason is the model-pool choice behind this worker's agent, model and
	// account, in one line (additive; empty when no tier was resolved).
	PoolReason string `json:"pool_reason,omitempty"`
	// BriefID is the id of the Orders text delivered to this worker (additive;
	// the text is stored under <support>/team_briefs/<id>.json).
	BriefID string `json:"brief_id,omitempty"`
	// Leader marks the squad leader of a template launch (additive; at most one).
	Leader  bool        `json:"leader,omitempty"`
	Task    string      `json:"task"`
	Verify  string      `json:"verify,omitempty"`
	State   WorkerState `json:"state"`
	RunID   string      `json:"run_id,omitempty"`
	Branch  string      `json:"branch,omitempty"`
	Outcome *Outcome    `json:"outcome,omitempty"`
	AddedAt time.Time   `json:"added_at"`
}

// Swarm is the per-launch record (<support>/swarms/<id>.json).
type Swarm struct {
	SchemaVersion int          `json:"schema_version"`
	ID            string       `json:"id"`
	Name          string       `json:"name,omitempty"`
	Origin        Origin       `json:"origin"`
	Goal          string       `json:"goal"`
	Template      *TemplateRef `json:"template,omitempty"`
	PlanRevision  string       `json:"plan_revision,omitempty"`
	Status        Status       `json:"status"`
	Caps          Caps         `json:"caps"`
	// AuthorizedCaps are the per-worker caps the owner launched with. A worker
	// never runs past them (autopilot pins them in memory), so `swarm budget`
	// refuses a raise above them instead of writing an override that would be
	// clamped. Additive; nil on records written before it existed.
	AuthorizedCaps *Caps      `json:"authorized_caps,omitempty"`
	Verify         string     `json:"verify,omitempty"`
	Workers        []Worker   `json:"workers"`
	Launcher       *Proc      `json:"launcher,omitempty"`
	StopRequested  *time.Time `json:"stop_requested,omitempty"`
	Synthesis      string     `json:"synthesis,omitempty"`
	Events         []Event    `json:"events,omitempty"`
	DroppedEvents  int        `json:"dropped_events,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
}

// Sentinel errors. Callers errors.Is them to tell a refused control apart
// from a persistence failure.
var (
	ErrNotFound    = errors.New("swarm not found")
	ErrExists      = errors.New("swarm already exists")
	ErrAmbiguous   = errors.New("ambiguous swarm reference")
	ErrNewerSchema = errors.New("swarm record written by a newer commandem")
	ErrNoWorker    = errors.New("no such worker")
	ErrNotPending  = errors.New("worker is not pending")
	ErrStopped     = errors.New("swarm stop already requested")
	ErrRosterFull  = errors.New("swarm roster is full")
)

var idRE = regexp.MustCompile(`^sw-\d{10}-[0-9a-f]{12}$`)

// NewID returns a sortable, collision-resistant swarm id: "sw-" + unix seconds
// + 6 random bytes. The "sw-" prefix keeps it distinguishable from a run id
// (`kill --run` vs `kill --swarm`).
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("sw-%d-%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

// IsID reports whether s is a well-formed swarm id. Store paths are built only
// from ids that pass this, so a reference can never escape the swarms dir.
func IsID(s string) bool { return idRE.MatchString(s) }

// New returns a fresh record in the launching state with a created event.
func New(origin Origin, goal string, now time.Time) *Swarm {
	s := &Swarm{
		SchemaVersion: CurrentSchemaVersion,
		ID:            NewID(),
		Origin:        origin,
		Goal:          goal,
		Status:        StatusLaunching,
		Workers:       []Worker{},
		CreatedAt:     now.UTC(),
	}
	s.AppendEvent(Event{At: now, Kind: EventCreated, Detail: string(origin), Actor: "owner"})
	return s
}

// Worker returns the roster entry with this id, or nil.
func (s *Swarm) Worker(id string) *Worker {
	for i := range s.Workers {
		if s.Workers[i].ID == id {
			return &s.Workers[i]
		}
	}
	return nil
}

// WorkerByRun returns the roster entry linked to runID, or nil.
func (s *Swarm) WorkerByRun(runID string) *Worker {
	if runID == "" {
		return nil
	}
	for i := range s.Workers {
		if s.Workers[i].RunID == runID {
			return &s.Workers[i]
		}
	}
	return nil
}

// AddWorker appends a pending worker with the next never-reused id ("w<N>").
// Refused once a stop was requested or the roster is full; a missing project
// or task is refused before anything is recorded.
func (s *Swarm) AddWorker(w Worker, actor string, now time.Time) (Worker, error) {
	if s.StopRequested != nil {
		return Worker{}, ErrStopped
	}
	if len(s.Workers) >= MaxWorkers {
		return Worker{}, fmt.Errorf("%w (%d workers)", ErrRosterFull, MaxWorkers)
	}
	if strings.TrimSpace(w.Project) == "" || strings.TrimSpace(w.Task) == "" {
		return Worker{}, errors.New("a worker needs a project and a task")
	}
	w.ID = fmt.Sprintf("w%d", s.nextWorkerNumber())
	if w.Surface == "" {
		w.Surface = "local"
	}
	w.State = WorkerPending
	w.RunID, w.Branch, w.Outcome = "", "", nil
	w.AddedAt = now.UTC()
	w.Task = truncate(w.Task, MaxTaskBytes)
	s.Workers = append(s.Workers, w)
	s.AppendEvent(Event{At: now, Kind: EventWorkerAdded, Worker: w.ID, Detail: w.Project, Actor: actor})
	return w, nil
}

func (s *Swarm) nextWorkerNumber() int {
	max := 0
	for _, w := range s.Workers {
		var n int
		if _, err := fmt.Sscanf(w.ID, "w%d", &n); err == nil && n > max {
			max = n
		}
	}
	return max + 1
}

// RemoveWorker marks a PENDING worker removed. A launched worker is stopped
// with kill, never "removed" (its run already exists and spends).
func (s *Swarm) RemoveWorker(id, actor string, now time.Time) error {
	w := s.Worker(id)
	if w == nil {
		return fmt.Errorf("%w: %s", ErrNoWorker, id)
	}
	if w.State != WorkerPending {
		return fmt.Errorf("%w: %s is %s (stop a launched worker with kill)", ErrNotPending, id, w.State)
	}
	w.State = WorkerRemoved
	s.AppendEvent(Event{At: now, Kind: EventWorkerRemoved, Worker: id, Actor: actor})
	return nil
}

// MarkLaunched links a pending worker to its AgentRun.
func (s *Swarm) MarkLaunched(id, runID, branch string, now time.Time) error {
	w := s.Worker(id)
	if w == nil {
		return fmt.Errorf("%w: %s", ErrNoWorker, id)
	}
	if w.State != WorkerPending {
		return fmt.Errorf("%w: %s is %s", ErrNotPending, id, w.State)
	}
	w.State, w.RunID, w.Branch = WorkerLaunched, runID, branch
	s.AppendEvent(Event{At: now, Kind: EventWorkerLaunched, Worker: id, Detail: runID, Actor: "launcher"})
	return nil
}

// RecordOutcome snapshots a worker's result (see the package doc for why).
func (s *Swarm) RecordOutcome(id string, o Outcome, actor string, now time.Time) error {
	w := s.Worker(id)
	if w == nil {
		return fmt.Errorf("%w: %s", ErrNoWorker, id)
	}
	if o.FinishedAt.IsZero() {
		o.FinishedAt = now.UTC()
	}
	w.Outcome = &o
	detail := o.Phase
	if o.Reason != "" {
		detail += ": " + o.Reason
	}
	s.AppendEvent(Event{At: now, Kind: EventWorkerFinished, Worker: id, Detail: detail, Actor: actor})
	return nil
}

// RequestStop records the swarm-wide stop. Idempotent: returns true only the
// first time, so the caller logs/discloses once.
func (s *Swarm) RequestStop(actor string, now time.Time) bool {
	if s.StopRequested != nil {
		return false
	}
	at := now.UTC()
	s.StopRequested = &at
	s.AppendEvent(Event{At: now, Kind: EventStopRequested, Actor: actor})
	return true
}

// SetSynthesis stores the integrate synthesis (bounded).
func (s *Swarm) SetSynthesis(text, actor string, now time.Time) {
	s.Synthesis = truncate(text, MaxSynthesisBytes)
	s.AppendEvent(Event{At: now, Kind: EventSynthesized, Actor: actor})
}

// AppendEvent records e, keeping at most MaxEvents (oldest dropped, counted).
func (s *Swarm) AppendEvent(e Event) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.At = e.At.UTC()
	e.Detail = truncate(e.Detail, MaxEventDetail)
	s.Events = append(s.Events, e)
	if over := len(s.Events) - MaxEvents; over > 0 {
		s.Events = append([]Event(nil), s.Events[over:]...)
		s.DroppedEvents += over
	}
}

// Bound applies every write-side cap. Store calls it before each write so no
// path can persist an unbounded record.
func (s *Swarm) Bound() {
	s.Goal = truncate(s.Goal, MaxGoalBytes)
	s.Synthesis = truncate(s.Synthesis, MaxSynthesisBytes)
	for i := range s.Workers {
		s.Workers[i].Task = truncate(s.Workers[i].Task, MaxTaskBytes)
	}
	for i := range s.Events {
		s.Events[i].Detail = truncate(s.Events[i].Detail, MaxEventDetail)
	}
	if over := len(s.Events) - MaxEvents; over > 0 {
		s.Events = append([]Event(nil), s.Events[over:]...)
		s.DroppedEvents += over
	}
}

// PlanRevision is the sha256 of the roster's PLAN fields (who does what under
// which gate and routing), excluding launch state, so it identifies the plan
// the owner confirmed and changes only when the plan does.
func PlanRevision(workers []Worker) string {
	type planned struct {
		ID, Project, Surface, Role, Agent, Model, Effort, Account, Task, Verify string
	}
	rows := make([]planned, 0, len(workers))
	for _, w := range workers {
		rows = append(rows, planned{w.ID, w.Project, w.Surface, w.Role, w.Agent, w.Model, w.Effort, w.Account, w.Task, w.Verify})
	}
	b, _ := json.Marshal(rows)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// truncate shortens s to at most n bytes (marker included) on a rune
// boundary.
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
