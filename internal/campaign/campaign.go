// Package campaign is the durable record of a CAMPAIGN: an ORDERED PLAN of
// groups (each group ultimately one swarm), spanning however many quota
// windows it takes, that carries out a week's roadmap work and reports at
// the end. See docs/design-campaign-runner.md.
//
// A campaign sits strictly above swarm on the same axis docs/
// design-swarms-workspace.md draws between swarm and fleet: fleet is standing
// capacity, a swarm is one bounded launch-to-report job, a campaign is an
// authorization-to-final-report plan spanning multiple swarms. A campaign
// record REFERENCES fleet/roadmap entities (project, Mission, account,
// swarm id) by their stable names and never copies their live state --
// mirroring swarm's own referencing discipline toward the entities IT
// references.
//
// THIS SLICE (Mission 850, P1) ships the data model, durable storage, a pure
// planner, dependency validation, and a dry-run renderer only. There is
// deliberately no CLI verb, no dispatch, and no spend here: those wait on the
// owner's still-pending CLI-noun-shape and integrate-mode decisions (see the
// design doc's (owner request) section). Group.SwarmID/Launcher and the
// Integration/SuiteRun shapes are included now, unused, so the schema does
// not need to change again once dispatch (P2) and the integrator (P4) land.
package campaign

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/CommandemAI/commandem/internal/swarm"
)

// CurrentSchemaVersion is the record schema this binary writes. Store.Update
// refuses to rewrite a record stamped higher (a newer commandem wrote it), so
// a downgrade can never strip fields it does not know -- the same ceiling
// swarm's store already enforces (CLAUDE.md's "contract resilience").
const CurrentSchemaVersion = 1

// Write-side bounds. A malformed or runaway planner proposal must never write
// an unbounded record; MaxGroups/MaxLanesTotal are hard ceilings checked at
// Validate (the store refuses the write), the rest are per-field truncation
// caps checked at Bound (the store never refuses for these, it shortens).
const (
	MaxNameBytes        = 4 << 10
	MaxTaskBytes        = 8 << 10
	MaxSuiteOutputBytes = 4 << 10
	MaxEvents           = 500
	MaxEventDetail      = 280
	MaxNotes            = 64
	MaxGroups           = 64
	MaxLanesTotal       = 256
)

// TruncationMarker ends any field the bounds shortened, so a reader never
// mistakes a cut-off string for the whole thing.
const TruncationMarker = " [truncated]"

// Status is the campaign LIFECYCLE (vocab campaign_statuses). Derived from
// its groups on every read (see Derive); the persisted field is a cache only.
type Status string

const (
	StatusDraft     Status = "draft"     // staged, never authorized
	StatusScheduled Status = "scheduled" // authorized; groups remain, nothing in flight right now
	StatusRunning   Status = "running"   // a group is dispatching/running/integrating
	StatusPaused    Status = "paused"    // reserved for a future explicit pause verb (not set by Derive in P1)
	StatusStopping  Status = "stopping"  // stop/kill requested, something still winding down
	StatusFinished  Status = "finished"  // every group done or skipped
	StatusStopped   Status = "stopped"   // stop/kill requested and everything terminal
	StatusDegraded  Status = "degraded"  // a group needs owner attention and nothing later is running
)

// Statuses lists every Status (for a future contract/vocab.json assertion,
// once the CLI-shape decision lands and this crosses the wire boundary).
func Statuses() []Status {
	return []Status{StatusDraft, StatusScheduled, StatusRunning, StatusPaused, StatusStopping, StatusFinished, StatusStopped, StatusDegraded}
}

// Terminal reports whether no further scheduler action will change the
// campaign's state.
func (s Status) Terminal() bool { return s == StatusFinished || s == StatusStopped }

// GroupStatus is one group's derived state (vocab campaign_group_statuses).
type GroupStatus string

const (
	GroupPending     GroupStatus = "pending"     // not yet eligible: an earlier group is not done/skipped
	GroupReady       GroupStatus = "ready"       // eligible to dispatch now (campaign-level context)
	GroupDispatching GroupStatus = "dispatching" // dispatch initiated, no lane confirmed launched yet
	GroupRunning     GroupStatus = "running"     // at least one lane dispatched, integration not terminal
	GroupIntegrating GroupStatus = "integrating" // the stacked-batch integrator is running
	GroupDone        GroupStatus = "done"        // integration passed (or every lane skipped)
	GroupDegraded    GroupStatus = "degraded"    // integration failed/conflicted/partial; needs the owner
	GroupSkipped     GroupStatus = "skipped"     // every lane skipped (owner chose not to run this group)
)

// GroupStatuses lists every GroupStatus.
func GroupStatuses() []GroupStatus {
	return []GroupStatus{GroupPending, GroupReady, GroupDispatching, GroupRunning, GroupIntegrating, GroupDone, GroupDegraded, GroupSkipped}
}

// LaneState is one lane's launch state (vocab campaign_lane_states). A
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

// EventKind classifies a recorded control-plane event (vocab campaign_events).
type EventKind string

const (
	EventCreated         EventKind = "created"
	EventGroupDispatched EventKind = "group_dispatched"
	EventGroupFinished   EventKind = "group_finished"
	EventGroupIntegrated EventKind = "group_integrated"
	EventGroupSkipped    EventKind = "group_skipped"
	EventGroupHeldQuota  EventKind = "group_held_quota"
	EventGroupRerouted   EventKind = "group_rerouted"
	EventLaneFailedOver  EventKind = "lane_failed_over"
	EventStopped         EventKind = "stopped"
	EventPaused          EventKind = "paused"
	EventResumed         EventKind = "resumed"
	EventBudgetNearCap   EventKind = "budget_near_cap"
)

// EventKinds lists every EventKind.
func EventKinds() []EventKind {
	return []EventKind{EventCreated, EventGroupDispatched, EventGroupFinished, EventGroupIntegrated,
		EventGroupSkipped, EventGroupHeldQuota, EventGroupRerouted, EventLaneFailedOver,
		EventStopped, EventPaused, EventResumed, EventBudgetNearCap}
}

// Event is one control-plane fact. Actor is (owner request), (owner request), or
// "scheduler" -- a control never happens anonymously (the swarm precedent).
type Event struct {
	At         time.Time `json:"at"`
	Kind       EventKind `json:"kind"`
	GroupIndex *int      `json:"group_index,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Actor      string    `json:"actor"`
}

// Caps are the per-lane turn/budget caps and the per-group concurrency bound.
// Reused VERBATIM from swarm (never re-declared): a group, once dispatched,
// becomes literally one swarm, and its Caps must be byte-for-byte swarm.Caps
// for that reuse to hold without a field-by-field translation layer.
type Caps = swarm.Caps

// Proc identifies a group's launching process. Reused verbatim from swarm
// for the same reason as Caps.
type Proc = swarm.Proc

// SuiteRun is one run of the project's check_command over a stacked
// integration batch: the first full run, plus at most one single-rerun of a
// flaky leaf (see docs/design-campaign-runner.md section 7.2).
type SuiteRun struct {
	Scope     string    `json:"scope"` // "full" | "rerun:<leaf>"
	Command   string    `json:"command"`
	Passed    bool      `json:"passed"`
	DurationS int       `json:"duration_s"`
	Output    string    `json:"output,omitempty"` // bounded/redacted tail
	At        time.Time `json:"at"`
}

// Integration is the stacked-batch result for one group (unused until P4;
// the shape ships now so the schema is settled).
type Integration struct {
	Status     string     `json:"status"` // pending|running|passed|failed|conflict|partial
	StackedAt  *time.Time `json:"stacked_at,omitempty"`
	Order      []string   `json:"order"` // lane ids, the stacking order actually used
	SuiteRuns  []SuiteRun `json:"suite_runs"`
	Landed     []string   `json:"landed"`     // lane ids that made it to trunk
	Conflicted []string   `json:"conflicted"` // lane ids left on their own branch, unresolved
	Notes      []string   `json:"notes"`
}

// Lane is one unit of dispatch: one project, one roadmap Mission, one task.
// DependsOn is a durable SNAPSHOT of the dependency edges the planner saw at
// build time (the owner-reviewed plan's authored order is what stands, per
// docs/design-campaign-runner.md section 3.5 -- a campaign never re-walks
// the live roadmap graph to re-derive its own group order).
type Lane struct {
	ID            string    `json:"id"`          // "g<group>-l<n>", stable, never reused
	Project       string    `json:"project"`     // registry name (reference)
	MissionRef    string    `json:"mission_ref"` // "<project>@m-xxxxxxxx" (roadmap.MissionRef.String())
	Title         string    `json:"title,omitempty"`
	Task          string    `json:"task"` // the exact dispatch prompt
	DependsOn     []string  `json:"depends_on,omitempty"`
	ResourceClass string    `json:"resource_class,omitempty"` // "" (generic) | "native-build" | ...
	Account       string    `json:"account,omitempty"`        // "" = role-resolved per project
	Agent         string    `json:"agent,omitempty"`
	Model         string    `json:"model,omitempty"`
	MaxTurns      int       `json:"max_turns,omitempty"`      // 0 = campaign/group default
	MaxBudgetUSD  float64   `json:"max_budget_usd,omitempty"` // 0 = campaign/group default
	EstCostUSD    float64   `json:"est_cost_usd,omitempty"`   // planner's conservative estimate
	Verify        string    `json:"verify,omitempty"`         // "" = project's check_command
	SwarmWorker   string    `json:"swarm_worker,omitempty"`   // "w<N>" once dispatched (P2+)
	State         LaneState `json:"state"`
}

// Group is one ordered step of the plan. Index is the structural execution
// dependency: group N+1 never dispatches before group N reaches a terminal,
// reviewed state (Derive / docs/design-campaign-runner.md section 7.4).
type Group struct {
	Index        int          `json:"index"` // 0-based, execution order
	Name         string       `json:"name,omitempty"`
	Lanes        []Lane       `json:"lanes"`
	Status       GroupStatus  `json:"status"` // derived cache; see Derive/DeriveGroupStatus
	SwarmID      string       `json:"swarm_id,omitempty"`
	Launcher     *Proc        `json:"launcher,omitempty"`
	Integration  *Integration `json:"integration,omitempty"`
	DispatchedAt *time.Time   `json:"dispatched_at,omitempty"`
	EndedAt      *time.Time   `json:"ended_at,omitempty"`
}

// Campaign is the per-plan record (<support>/campaigns/<id>.json).
type Campaign struct {
	SchemaVersion  int        `json:"schema_version"`
	ID             string     `json:"id"`
	Name           string     `json:"name,omitempty"`
	Week           string     `json:"week,omitempty"` // ISO week id, if planner-authored ("2026-W42")
	Status         Status     `json:"status"`         // derived cache; see Derive
	Groups         []Group    `json:"groups"`
	TotalBudgetUSD float64    `json:"total_budget_usd,omitempty"` // 0 = no campaign-wide cap
	SpentUSD       float64    `json:"spent_usd"`                  // running sum, updated at group close (P2+)
	Caps           Caps       `json:"caps"`                       // default per-lane caps; groups may override (P2+)
	AutoIntegrate  bool       `json:"auto_integrate"`
	StopRequested  *time.Time `json:"stop_requested,omitempty"`
	KillRequested  *time.Time `json:"kill_requested,omitempty"`
	Events         []Event    `json:"events,omitempty"`
	DroppedEvents  int        `json:"dropped_events,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
}

// Sentinel errors. Callers errors.Is them to tell a refused control apart
// from a persistence failure (the swarm precedent).
var (
	ErrNotFound      = errors.New("campaign not found")
	ErrExists        = errors.New("campaign already exists")
	ErrAmbiguous     = errors.New("ambiguous campaign reference")
	ErrNewerSchema   = errors.New("campaign record written by a newer commandem")
	ErrTooManyGroups = errors.New("campaign has more groups than MaxGroups allows")
	ErrTooManyLanes  = errors.New("campaign has more lanes than MaxLanesTotal allows")
	ErrDuplicateLane = errors.New("duplicate lane id")
)

var idRE = regexp.MustCompile(`^camp-\d{10}-[0-9a-f]{12}$`)

// NewID returns a sortable, collision-resistant campaign id: "camp-" + unix
// seconds + 6 random bytes.
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("camp-%d-%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

// IsID reports whether s is a well-formed campaign id. Store paths are built
// only from ids that pass this, so a reference can never escape the
// campaigns dir.
func IsID(s string) bool { return idRE.MatchString(s) }

// New returns a fresh draft record with a created event. Groups/Lanes are
// added by the caller (typically the planner's output, or a future
// hand-authoring path) before Create persists it.
func New(name, week string, now time.Time) *Campaign {
	c := &Campaign{
		SchemaVersion: CurrentSchemaVersion,
		ID:            NewID(),
		Name:          name,
		Week:          week,
		Status:        StatusDraft,
		Groups:        []Group{},
		CreatedAt:     now.UTC(),
	}
	c.AppendEvent(Event{At: now, Kind: EventCreated, Actor: "owner"})
	return c
}

// AppendEvent records e, keeping at most MaxEvents (oldest dropped, counted).
func (c *Campaign) AppendEvent(e Event) {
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

// LaneCount returns the total lane count across every group.
func (c *Campaign) LaneCount() int {
	n := 0
	for _, g := range c.Groups {
		n += len(g.Lanes)
	}
	return n
}

// Validate reports a STRUCTURAL problem that must refuse the write outright
// (never silently truncated): too many groups/lanes, or a duplicate lane id.
// Bound (below) handles the field-length truncations that are safe to apply
// silently.
func (c *Campaign) Validate() error {
	if len(c.Groups) > MaxGroups {
		return fmt.Errorf("%w: %d > %d", ErrTooManyGroups, len(c.Groups), MaxGroups)
	}
	if n := c.LaneCount(); n > MaxLanesTotal {
		return fmt.Errorf("%w: %d > %d", ErrTooManyLanes, n, MaxLanesTotal)
	}
	seen := make(map[string]bool)
	for _, g := range c.Groups {
		for _, l := range g.Lanes {
			if seen[l.ID] {
				return fmt.Errorf("%w: %s", ErrDuplicateLane, l.ID)
			}
			seen[l.ID] = true
		}
	}
	return nil
}

// Bound applies every write-side truncation cap. Store calls it before each
// write so no path can persist an unbounded record.
func (c *Campaign) Bound() {
	c.Name = truncate(c.Name, MaxNameBytes)
	for gi := range c.Groups {
		g := &c.Groups[gi]
		for li := range g.Lanes {
			g.Lanes[li].Task = truncate(g.Lanes[li].Task, MaxTaskBytes)
		}
		if g.Integration != nil {
			if over := len(g.Integration.Notes) - MaxNotes; over > 0 {
				g.Integration.Notes = append([]string(nil), g.Integration.Notes[over:]...)
			}
			for si := range g.Integration.SuiteRuns {
				g.Integration.SuiteRuns[si].Output = truncate(g.Integration.SuiteRuns[si].Output, MaxSuiteOutputBytes)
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
