// Package squadron is the durable record of a SQUADRON: a group of agent lanes
// working one job, whether or not Commandem launched them. One small file per
// squadron lives under <support>/squadrons/<id>.json. Any lane can write itself
// into it with plain shell calls (`commandem squadron join|beat|leave`), so a
// Claude subagent that has no run, no chat lane and no workbench is still
// visible. See the squadron view design note (internal).
//
// Reported fields (what a lane says about itself) are stored. Derived fields
// (staleness, overlap, git state, build-slot wait, grade) are computed on read
// by View and never stored, so a stored value cannot go stale.
//
// Nothing in this package starts or stops work; stopping is a verb in
// cmd/commandem that acts on recorded pids only.
package squadron

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
)

// CurrentSchemaVersion is the newest schema this binary understands. Update
// refuses to rewrite a file stamped higher, so a downgrade cannot strip
// unknown fields.
// Schema 6 fences writers which preserve authority fields but would update
// the handoff history without moving the corresponding authoritative binding.
// Schema 7 fences enrollment writers that match sub-agents by unscoped tool ID.
// Schema 9 fences older writers from rewriting authoritative staff seat bindings.
// Schema 10 fences older writers from dropping the sub-agent task id the
// SubagentStop hook matches on.
// Schema 11 fences older writers from dropping the report keys, which would
// resend every receipt to the lead.
// Schema 12 fences older writers that do not understand pending report claims
// and relaunch delivery records. Restamping preserves both records as written.
// Schema 13 fences writers that do not enforce the durable member lane route.
// Schema 14 fences writers that would drop Member.ReadyReport (added
// additively in 875aa98d6 without a stamp).
// Schema 15 fences writers that would drop Member.Duty, DutySince and DutyReason
// (the Admiral's Guard standing duty states).
const CurrentSchemaVersion = 15

// BaseSchemaVersion identifies pre-handoff records.
const BaseSchemaVersion = 3

// HandoffSchemaVersion identifies historical records that carry Handoffs. A binary built
// before the handoff verb (24c55761d) knows only v3, drops the unknown field
// on rewrite, and lost the owner's hand-off on 2026-12-01; the stamp makes it
// refuse instead.
const HandoffSchemaVersion = 4

// Write-side bounds (design 1.1). Truncated text ends with TruncationMarker.
const (
	MaxMembers        = 64
	MaxTaskBytes      = 200
	MaxReasonBytes    = 200
	MaxClaims         = 32
	MaxPaths          = 200
	MaxEvents         = 200
	MaxPlannedTasks   = 64
	MaxTrackSpans     = 48
	DefaultStaleMins  = 10
	NoOpBeatWindow    = 60 * time.Second
	TruncationMarker  = " [truncated]"
	maxFieldBytes     = 200
	maxTitleBytes     = 200
	staleCeilingTimes = 3
)

var (
	ErrNotFound    = errors.New("squadron not found")
	ErrAmbiguous   = errors.New("squadron reference is ambiguous")
	ErrExists      = errors.New("squadron already exists")
	ErrNewerSchema = errors.New("squadron file was written by a newer commandem")
	ErrClosed      = errors.New("squadron is closed")
	ErrNoMember    = errors.New("member not found")
	// ErrReservedMemberName: admiral and commander name the fleet orchestrator.
	ErrReservedMemberName = errors.New("reserved member name")
	// errNoChange is returned from an Update callback to skip the write.
	errNoChange = errors.New("no change")
)

// Status is a member's reported state (vocab squadron_member_statuses).
type Status string

const (
	StatusRunning          Status = "running"
	StatusWaitingBuildSlot Status = "waiting_build_slot"
	StatusWaitingOwner     Status = "waiting_owner"
	StatusBlocked          Status = "blocked"
	StatusDone             Status = "done"
	StatusStopped          Status = "stopped"
)

// Statuses lists every member status, in vocab order.
var Statuses = []Status{StatusRunning, StatusWaitingBuildSlot, StatusWaitingOwner, StatusBlocked, StatusDone, StatusStopped}

// Valid reports whether s is a known member status.
func (s Status) Valid() bool {
	for _, k := range Statuses {
		if s == k {
			return true
		}
	}
	return false
}

// Staleness is the heartbeat overlay computed on read (vocab
// squadron_staleness). It is not a status: a dead lane keeps its last
// reported status and task.
type Staleness string

const (
	StalenessFresh Staleness = "fresh"
	StalenessQuiet Staleness = "quiet"
	StalenessStale Staleness = "stale"
	StalenessDead  Staleness = "dead"
)

// Stalenesses lists every staleness value, in vocab order.
var Stalenesses = []Staleness{StalenessFresh, StalenessQuiet, StalenessStale, StalenessDead}

// Event kinds (vocab squadron_events). Heartbeats are never events.
const (
	EventCreated         = "created"
	EventJoined          = "joined"
	EventTaskChanged     = "task_changed"
	EventStatusChange    = "status_changed"
	EventStale           = "stale"
	EventClaimOverlap    = "claim_overlap"
	EventStopped         = "stopped"
	EventLeftDone        = "left_done"
	EventLeftStopped     = "left_stopped"
	EventClosed          = "closed"
	EventQueueClaim      = "queue_claim"
	EventQueueCompletion = "queue_completion"
	EventQueueBlocked    = "queue_blocked"
	EventQueuePause      = "queue_pause"
	EventQueueFinish     = "queue_finish"
	EventOriginChatMove  = "origin_chat_move"
)

// EventKinds lists every event kind, in vocab order.
var EventKinds = []string{
	EventCreated, EventJoined, EventTaskChanged, EventStatusChange, EventStale,
	EventClaimOverlap, EventStopped, EventLeftDone, EventLeftStopped, EventClosed,
	EventQueueClaim, EventQueueCompletion, EventQueueBlocked, EventQueuePause, EventQueueFinish,
	EventOriginChatMove,
}

// Event is one entry in a squadron's history.
type Event struct {
	Seq        uint64          `json:"seq,omitempty"`
	At         time.Time       `json:"at"`
	Kind       string          `json:"kind"`
	Member     string          `json:"member,omitempty"`
	Detail     string          `json:"detail,omitempty"`
	OriginMove *OriginChatMove `json:"origin_move,omitempty"`
}

// PlannedTask is a task from the linked Mission. Manual boards use its
// identity and title. The queue also records claims and outcomes.
type PlannedTask struct {
	Ref       string     `json:"ref"`
	TaskID    string     `json:"task_id,omitempty"`
	Title     string     `json:"title"`
	State     TaskState  `json:"state,omitempty"`
	ClaimedBy string     `json:"claimed_by,omitempty"`
	ClaimedAt *time.Time `json:"claimed_at,omitempty"`
	Attempts  int        `json:"attempts,omitempty"`
	DoneAt    *time.Time `json:"done_at,omitempty"`
	Result    string     `json:"result,omitempty"`
	Check     string     `json:"check,omitempty"`

	// Derived on the view only, never stored (see boardTaskViews).
	BoardState     string `json:"board_state,omitempty"`
	Holder         string `json:"holder,omitempty"`
	HolderAddress  string `json:"holder_address,omitempty"`
	MissionTaskRef string `json:"mission_task_ref,omitempty"`
	Unassigned     bool   `json:"unassigned,omitempty"`
}

// RelaunchDelivery binds a queued note to the observed lane. The note's
// transport must deduplicate delivery by squadron, task reference and attempt.
type RelaunchDelivery struct {
	LaunchID    string `json:"launch_id"`
	TaskRef     string `json:"task_ref"`
	Attempt     int    `json:"attempt"`
	ChatAddress string `json:"chat_address"`
	SessionID   string `json:"session_id"`
	Staged      bool   `json:"staged,omitempty"`
}

// Member is one lane. Fields here are REPORTED; derived values live on
// MemberView.
type Member struct {
	ID      string `json:"id"`
	Role    string `json:"role,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Account string `json:"account,omitempty"`
	// Loadout is the Loadout name the member was launched under (label only;
	// additive). Empty when the member did not come from a Loadout.
	Loadout string `json:"loadout,omitempty"`
	// PoolReason is the model-pool choice that picked this member's agent,
	// model and account (additive; empty when the member was not tier-routed).
	PoolReason string `json:"pool_reason,omitempty"`
	// BriefID is the id of the Orders text delivered to this member (additive;
	// the text is stored under <support>/team_briefs/<id>.json).
	BriefID string `json:"brief_id,omitempty"`
	// EnrolledBy is how the lane joined: dispatch, fanout or manual (additive).
	EnrolledBy string `json:"enrolled_by,omitempty"`
	// Leader marks the squad leader (additive; set from a template launch).
	Leader        bool     `json:"leader,omitempty"`
	WorkbenchDir  string   `json:"workbench_dir,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Task          string   `json:"task,omitempty"`
	TaskRef       string   `json:"task_ref,omitempty"`
	Status        Status   `json:"status"`
	BlockedReason string   `json:"blocked_reason,omitempty"`
	Claims        []string `json:"claims,omitempty"`
	Paths         []string `json:"paths,omitempty"`
	PID           int      `json:"pid,omitempty"`
	PIDStarted    string   `json:"pid_started,omitempty"`
	RunID         string   `json:"run_id,omitempty"`
	// SubagentKey binds a verified provider tool use to its parent lane and thread.
	SubagentKey string `json:"subagent_key,omitempty"`
	// SubagentTaskID is the provider's agent id for the sub-agent, which the
	// SubagentStart and SubagentStop hooks carry (additive).
	SubagentTaskID string `json:"subagent_task_id,omitempty"`
	ChatAddress    string `json:"chat_address,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	InProcess      bool   `json:"in_process,omitempty"` // runs inside the coordinator's process
	// LaneKey is the durable route. ChatAddress and SessionID are observations.
	LaneKey string `json:"lane_key,omitempty"`
	// FailFirstClaimed is a CLAIM that this check failed on the unchanged base.
	// Only a verifier record can make it "seen"; a claim alone never verifies.
	FailFirstClaimed string    `json:"fail_first_claimed,omitempty"`
	Tokens           int64     `json:"tokens,omitempty"`   // reported
	CostUSD          float64   `json:"cost_usd,omitempty"` // reported
	JoinedAt         time.Time `json:"joined_at"`
	HeartbeatAt      time.Time `json:"heartbeat_at"`
	// FirstBeatAt is the first beat after joining (additive). A record
	// without it that never moved HeartbeatAt past JoinedAt has never beat.
	FirstBeatAt *time.Time `json:"first_beat_at,omitempty"`
	LeftAt      *time.Time `json:"left_at,omitempty"`
	LeaveReason string     `json:"leave_reason,omitempty"`
	// DepartureHead is the exact clean checkout revision observed at leave.
	DepartureHead string `json:"departure_head,omitempty"`
	// BuildLabel is the heavy.sh label of the build this member is waiting on or
	// running; it ties a build-slot waiter to its lane.
	BuildLabel string `json:"build_label,omitempty"`
	// StopRequestedAt is when a stop was asked of this member. For an in-process
	// lane it is a note to the coordinator; the lane stops only when it complies.
	StopRequestedAt *time.Time `json:"stop_requested_at,omitempty"`
	Dismissed       bool       `json:"dismissed,omitempty"`
	// Track is the reported-status history, newest last, at most MaxTrackSpans
	// spans. Heartbeats are never events, so this is the only record of "who was
	// running when". A span covers beats that reported one status with no gap
	// longer than the stale threshold.
	Track []Span `json:"track,omitempty"`
	// OwnerWaitStartedAt survives churn in the bounded event and beat histories.
	OwnerWaitStartedAt *time.Time `json:"owner_wait_started_at,omitempty"`
	// LastPassHead is a committed head observed passing this member's shell
	// gate. It does not establish a discriminating or owner-approved check.
	LastPassHead         string          `json:"last_pass_head,omitempty"`
	LastPassGateRevision string          `json:"last_pass_gate_revision,omitempty"`
	GateRegression       *GateRegression `json:"gate_regression,omitempty"`
	// ReadyHead is the head a verified `squadron beat --ready` report named.
	// READY is a first-class state: it no longer needs status done.
	ReadyHead string     `json:"ready_head,omitempty"`
	ReadyAt   *time.Time `json:"ready_at,omitempty"`
	// ReadyReport is the rendered ready.v1 accepted for ReadyHead. The beat
	// stores it on the member. workbench land publishes it outside the chat
	// sandbox only after the lease or commit trailer has already named the Mission.
	ReadyReport string `json:"ready_report,omitempty"`
	// StoppedAt and StoppedReason record that the board's close stopped this
	// member while it was still running or stale (additive).
	StoppedAt     *time.Time `json:"stopped_at,omitempty"`
	StoppedReason string     `json:"stopped_reason,omitempty"`
	// PriorStatus is the status the member had when a close finalized it.
	PriorStatus Status `json:"prior_status,omitempty"`
	// RelaunchDelivery records the last launch that assigned work to this member.
	RelaunchDelivery *RelaunchDelivery `json:"relaunch_delivery,omitempty"`
	// Duty is the standing-board duty state (vocab squadron_member_duties).
	// Empty reads active. It is separate from Status: a standby member keeps
	// its last reported status, so a beat cannot overwrite the duty.
	Duty       Duty       `json:"duty,omitempty"`
	DutySince  *time.Time `json:"duty_since,omitempty"`
	DutyReason string     `json:"duty_reason,omitempty"`
}

// Span is one stretch of a member reporting one status.
type Span struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Status Status    `json:"status"`
}

// OwnerWaitStart returns the recorded start or recovers it from older boards'
// trailing owner-wait spans. Same-status spans may be split by gaps in beats.
func (m Member) OwnerWaitStart(events []Event) time.Time {
	if m.Status != StatusWaitingOwner {
		return time.Time{}
	}
	if m.OwnerWaitStartedAt != nil {
		return *m.OwnerWaitStartedAt
	}
	var start time.Time
	i := len(m.Track) - 1
	for ; i >= 0 && m.Track[i].Status == StatusWaitingOwner; i-- {
		start = m.Track[i].From
	}
	var latest Event
	for _, event := range events {
		if event.Kind == EventStatusChange && event.Member == m.ID && !event.At.Before(latest.At) {
			latest = event
		}
	}
	if latest.Detail == string(StatusWaitingOwner) && (i < 0 || !latest.At.Before(m.Track[i].To)) &&
		(start.IsZero() || latest.At.Before(start)) {
		start = latest.At
	}
	return start
}

// recordTrack notes that the member reported its current status at now. It
// extends the last span when the status is unchanged and the gap since the last
// span's end is under the stale threshold; otherwise it opens a new span.
func (m *Member) recordTrack(now time.Time, events []Event) {
	now = now.UTC()
	if m.Status != StatusWaitingOwner {
		m.OwnerWaitStartedAt = nil
	} else if m.OwnerWaitStartedAt == nil {
		start := m.OwnerWaitStart(events)
		if start.IsZero() {
			start = now
		}
		m.OwnerWaitStartedAt = &start
	}
	thr := StaleThreshold(0)
	if n := len(m.Track); n > 0 {
		last := &m.Track[n-1]
		if last.Status == m.Status && now.Sub(last.To) < thr {
			if now.After(last.To) {
				last.To = now
			}
			return
		}
	}
	m.Track = append(m.Track, Span{From: now, To: now, Status: m.Status})
	if len(m.Track) > MaxTrackSpans {
		m.Track = append([]Span(nil), m.Track[len(m.Track)-MaxTrackSpans:]...)
	}
}

// Live reports whether the member has not left.
func (m Member) Live() bool { return m.LeftAt == nil }

// Handoff records one change of coordinator.
type Handoff struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// CoordinatorBinding is the authority-owned coordinator member and durable lane.
type CoordinatorBinding struct {
	MemberID string `json:"member_id"`
	LaneKey  string `json:"lane_key"`
}

// Squadron is the stored record.
type Squadron struct {
	// These bindings are changed only by purpose-specific verified enrollment,
	// handoff, and owner recovery. Session and address reports cannot set them.
	CoordinatorBinding *CoordinatorBinding  `json:"coordinator_binding,omitempty"`
	TrustedMemberLanes map[string]string    `json:"trusted_member_lanes,omitempty"`
	StaffSeatLanes     map[StaffSeat]string `json:"staff_seat_lanes,omitempty"`
	SchemaVersion      int                  `json:"schema_version"`
	Standing           bool                 `json:"standing,omitempty"` // explicit close only
	ID                 string               `json:"id"`
	Title              string               `json:"title"`
	// Handle is the short readable slug made from the title. The hex ID stays
	// the stable key; the handle is what people type.
	Handle      string `json:"handle,omitempty"`
	Project     string `json:"project"`
	MissionRef  string `json:"mission_ref,omitempty"`
	SwarmID     string `json:"swarm_id,omitempty"`
	Coordinator string `json:"coordinator,omitempty"`
	// Handoffs is the additive record of coordinator hand-offs, oldest first.
	// Coordinator stays the creation-time value; CurrentCoordinator applies
	// the latest hand-off.
	Handoffs      []Handoff  `json:"handoffs,omitempty"`
	OriginChat    string     `json:"origin_chat,omitempty"`
	OriginChatTab string     `json:"origin_chat_tab,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
	// FinishedAt records terminal work state independently of member departures or manual close.
	FinishedAt   *time.Time    `json:"finished_at,omitempty"`
	PlannedTasks []PlannedTask `json:"planned_tasks,omitempty"`
	Queue        *TaskQueue    `json:"queue,omitempty"`
	Members      []Member      `json:"members"`
	Events       []Event       `json:"events,omitempty"`
	// PendingReport reserves one outbound attempt. Reported and ReportBatches
	// contain confirmed transport or local receipts (additive; see reports.go).
	PendingReport *PendingReport `json:"pending_report,omitempty"`
	Reported      []string       `json:"reported,omitempty"`
	ReportBatches []ReportBatch  `json:"report_batches,omitempty"`
}

var idRE = regexp.MustCompile(`^sq-[0-9a-f]{8}$`)

// IsID reports whether s is a squadron id.
func IsID(s string) bool { return idRE.MatchString(s) }

// NewID mints a fresh id.
func NewID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "sq-" + hex.EncodeToString(b[:])
}

// New builds an empty squadron.
func New(title, project string, now time.Time) *Squadron {
	return &Squadron{
		SchemaVersion: CurrentSchemaVersion,
		ID:            NewID(),
		Title:         truncate(strings.TrimSpace(title), maxTitleBytes),
		Project:       project,
		CreatedAt:     now.UTC(),
		Members:       []Member{},
	}
}

// Closed reports whether the squadron has been closed.
func (s *Squadron) Closed() bool { return s.ClosedAt != nil }

// Member returns the named member, or nil.
func (s *Squadron) Member(id string) *Member {
	for i := range s.Members {
		if s.Members[i].ID == id {
			return &s.Members[i]
		}
	}
	return nil
}

// AddEvent appends an event, bounded to MaxEvents (oldest dropped).
func (s *Squadron) AddEvent(now time.Time, kind, member, detail string) {
	var seq uint64 = 1
	if n := len(s.Events); n > 0 {
		seq = s.Events[n-1].Seq + 1
	}
	s.Events = append(s.Events, Event{Seq: seq, At: now.UTC(), Kind: kind, Member: member, Detail: truncate(detail, MaxReasonBytes)})
	if len(s.Events) > MaxEvents {
		s.Events = append([]Event(nil), s.Events[len(s.Events)-MaxEvents:]...)
	}
}

// Bound enforces the write-side limits in place.
func (s *Squadron) Bound() {
	s.Title = truncate(s.Title, maxTitleBytes)
	if len(s.Members) > MaxMembers {
		s.Members = s.Members[:MaxMembers]
	}
	if len(s.PlannedTasks) > MaxPlannedTasks {
		s.PlannedTasks = s.PlannedTasks[:MaxPlannedTasks]
	}
	for i := range s.PlannedTasks {
		s.PlannedTasks[i].Title = truncate(s.PlannedTasks[i].Title, MaxTaskBytes)
	}
	for i := range s.Members {
		m := &s.Members[i]
		if len(m.Track) > MaxTrackSpans {
			m.Track = append([]Span(nil), m.Track[len(m.Track)-MaxTrackSpans:]...)
		}
		m.Task = truncate(m.Task, MaxTaskBytes)
		m.BlockedReason = truncate(m.BlockedReason, MaxReasonBytes)
		m.LeaveReason = truncate(m.LeaveReason, MaxReasonBytes)
		m.FailFirstClaimed = truncate(m.FailFirstClaimed, maxFieldBytes)
		if len(m.Claims) > MaxClaims {
			m.Claims = m.Claims[:MaxClaims]
		}
		if len(m.Paths) > MaxPaths {
			m.Paths = m.Paths[:MaxPaths]
		}
	}
	if len(s.Events) > MaxEvents {
		s.Events = append([]Event(nil), s.Events[len(s.Events)-MaxEvents:]...)
	}
	if s.Members == nil {
		s.Members = []Member{}
	}
}

// truncate shortens s to at most n bytes (marker included) on a rune boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len(TruncationMarker)
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + TruncationMarker
}
