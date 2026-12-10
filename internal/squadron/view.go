package squadron

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
)

// StaleThreshold turns the Settings preference (minutes; 0 or less means the
// default) into a duration.
func StaleThreshold(minutes int) time.Duration {
	if minutes <= 0 {
		minutes = DefaultStaleMins
	}
	return time.Duration(minutes) * time.Minute
}

// Liveness is what Commandem can observe about a member besides its own beats.
type Liveness struct {
	// PID is the recorded process (0 when none: an in-process subagent).
	PID      int
	PIDAlive bool
	// Other is any other sign of life: a process with its cwd in the member's
	// workbench, a held build slot, or a busy chat lane.
	Other bool
	// Restarted is true when the recorded pid is gone but the member's session
	// identity has a live process: the lane carried on after a relaunch.
	Restarted bool
}

// Alive reports whether anything shows the member is still running.
func (l Liveness) Alive() bool {
	return l.PIDAlive || l.Other || l.Restarted
}

// ComputeStaleness is the pure staleness overlay (design 2.3). now and the
// threshold are injected so tests need no clock. A member that already left has
// no staleness (empty).
//
//	pid recorded and dead                  -> dead
//	age < threshold                        -> fresh
//	age < 3*threshold, liveness seen       -> quiet
//	age < 3*threshold, none seen           -> stale
//	age >= 3*threshold                     -> stale (alive or not)
func ComputeStaleness(m Member, now time.Time, threshold time.Duration, l Liveness) Staleness {
	if !m.Live() {
		return ""
	}
	if l.PID > 0 && !l.PIDAlive && !l.Other && !l.Restarted {
		return StalenessDead
	}
	age := now.Sub(m.HeartbeatAt)
	if age < threshold {
		return StalenessFresh
	}
	if age < staleCeilingTimes*threshold && l.Alive() {
		return StalenessQuiet
	}
	return StalenessStale
}

// Commit is the last commit on a member's branch.
type Commit struct {
	SHA     string    `json:"sha"`
	Subject string    `json:"subject,omitempty"`
	At      time.Time `json:"at,omitzero"`
}

// GitState is the observed git state of a member's workbench.
type GitState struct {
	Branch string
	Dirty  bool
	Ahead  int
	Behind int // commits on trunk this branch does not have
	// LandedBy is the short trunk commit whose content already holds this
	// branch's work when its own commits are not ancestors of trunk (a
	// rewritten or squashed branch). Ahead is 0 in that case.
	LandedBy string
	Commit   *Commit
	Touched  []string // changed against trunk, plus dirty files
	// DirtyCount is the number of uncommitted paths (status entries).
	DirtyCount      int
	PrimaryDir      string // exact primary checkout, for matching the base project
	LeaseFactsKnown bool   // dirty and comparison to the checked-out trunk were observed
}

// Grade is the evidence a member's work carries. State uses the
// missiongrade trust vocabulary; a receipt alone never yields "verified".
type Grade struct {
	State         string  `json:"state"`
	Label         string  `json:"label"`
	KnownBy       string  `json:"known_by,omitempty"`
	FailFirstSeen bool    `json:"fail_first_seen"`
	Receipts      int     `json:"receipts,omitempty"`
	CostUSD       float64 `json:"cost_usd,omitempty"`
}

// Deps injects every observation View needs, so derivation is testable without
// a process table, git or the receipts file. A nil hook means "not observable":
// the member's reported value stands and no derived field is filled.
type Deps struct {
	StaleMinutes int
	PIDAlive     func(pid int, started string) bool
	// SessionAlive finds a live process for the member's stable session
	// identity (SessionID or ChatAddress) and returns its pid. Called only when
	// the recorded pid is gone and the member recorded an identity.
	SessionAlive func(m Member) (pid int, ok bool)
	DirBusy      func(dir string) bool
	// ClaimInventoryKnown reports whether the applicable liveness inventory
	// succeeded. A failed or unavailable inventory cannot recover a stale claim.
	ClaimInventoryKnown func(Member) bool
	Git                 func(dir string) (GitState, bool)
	SlotWait            func(m Member) (position, of int, ok bool)
	Receipts            func(m Member) (Grade, bool)
	// Workspace turns on the additive per-member `workspace` object (the
	// expanded squadron view). Build reports a running build-slot job for a
	// member's workbench; nil means not observable.
	Workspace bool
	Build     func(m Member) (label string, running bool)
	// WorkbenchState projects the same slot and Git facts used by workbench ls.
	WorkbenchState func(GitState) wblease.State
	// AutoClose reports why a settled member's Git disposition blocks closure.
	// Nil skips the check, as in brief and other read-only fast views.
	AutoClose func(Member) string
	// ProjectLanes lists the project's live workbench lanes with unlanded work
	// (see OutsideOverlaps). Nil means not observable: only member-to-member
	// overlaps are derived.
	ProjectLanes func(project string) []LaneTouch
	// AppDisruption returns when the app last started or quit (zero when
	// unknown). Lanes cannot beat while the app is down or just relaunched, so
	// the abandon sweep waits out its bound from that moment.
	AppDisruption func() time.Time
}

// MemberView is a member with its derived fields. Derived values are never
// stored in the file.
type MemberView struct {
	Member
	alive          bool   // any sign of life seen at derive time (pid, session, busy dir)
	pidAlive       bool   // the recorded process (or its restarted session) is running
	ReportedStatus Status `json:"reported_status"`
	// Restarted is set when the recorded pid ended but the same session is
	// running in a new process (NewPID); the member is not stopped.
	Restarted     bool      `json:"restarted,omitempty"`
	NewPID        int       `json:"new_pid,omitempty"`
	Status        Status    `json:"status"` // effective: a dead pid reads stopped
	Staleness     Staleness `json:"staleness,omitempty"`
	SilentSeconds int       `json:"silent_seconds"`
	// Why is the self-describing line a surface shows ("silent 22m, last: ...").
	Why string `json:"why,omitempty"`
	// NeedsOwner is true when a live member waits on the owner, is blocked, or
	// has gone stale or dead without finishing. Shells filter on it ("Needs me")
	// and never decide it themselves. Additive.
	NeedsOwner bool `json:"needs_owner,omitempty"`

	WaitPosition  int      `json:"wait_position,omitempty"`
	WaitOf        int      `json:"wait_of,omitempty"`
	GitBranch     string   `json:"git_branch,omitempty"`
	Dirty         bool     `json:"dirty,omitempty"`
	Ahead         int      `json:"ahead,omitempty"`
	Behind        int      `json:"behind,omitempty"`
	LandedBy      string   `json:"landed_by_content,omitempty"`
	LastCommit    *Commit  `json:"last_commit,omitempty"`
	TouchedPaths  []string `json:"touched_paths,omitempty"`
	TouchedSource string   `json:"touched_source,omitempty"` // git | reported
	Grade         *Grade   `json:"grade,omitempty"`
	FailFirst     string   `json:"fail_first,omitempty"` // seen | claimed | none
	ClaimedDone   bool     `json:"claimed_done,omitempty"`
	TokensSource  string   `json:"usage_source,omitempty"` // receipts | reported
	// ModelSource is "reported" when the lane (or its launcher) named a model;
	// empty means the model is not reported. It is never inferred from the name.
	ModelSource string `json:"model_source,omitempty"`
	// StopMode is what `squadron stop` would do: pid (a recorded process is
	// ended), note (a request is recorded; the lane must comply) or none (the
	// member already left).
	StopMode string `json:"stop_mode,omitempty"`
	// Workspace is the member's workbench facts, gathered in Go for the app's
	// expanded view. Additive; present only when observation was requested.
	Workspace *Workspace `json:"workspace,omitempty"`

	// Member truth (Mission m-1f383851): what proves the lane is alive comes
	// from git and the process, not from beats alone. Shells show these words
	// and never compute staleness themselves.
	// LivenessSource is pid | commit | lease | beat | "" (nothing recent).
	LivenessSource string `json:"liveness_source,omitempty"`
	// LastSignalAt is the newest of the beat and the last commit.
	LastSignalAt *time.Time `json:"last_signal_at,omitempty"`
	// TaskOutdated is set when commits landed on the branch well after the
	// last beat named the task, so the reported task text is likely old.
	TaskOutdated bool `json:"task_outdated,omitempty"`
	// Unlanded is the number of commits on the branch not on trunk; Landed is
	// true when the branch has a commit and nothing is left to land.
	Unlanded int  `json:"unlanded"`
	Landed   bool `json:"landed,omitempty"`
	// JobID names one job per row so a row can never fuse two jobs.
	JobID string `json:"job_id,omitempty"`

	// READY (Mission m-53dd5809): a verified READY report at the current head.
	Ready         bool `json:"ready,omitempty"`
	ReadyOutdated bool `json:"ready_outdated,omitempty"` // head moved past ReadyHead
}

// Overlap names members touching the same files or claiming the same unit.
type Overlap struct {
	Members  []string `json:"members"`
	Claims   []string `json:"claims,omitempty"`
	Paths    []string `json:"paths,omitempty"`
	Reserved []string `json:"reserved,omitempty"`
	// OtherKind is member (both lanes are on this squadron) or outside_lane (the
	// other lane is a live workbench of the project that is not a member).
	// OtherLane names the outside lane; Reason is the line a surface shows.
	OtherKind string `json:"other_kind,omitempty"`
	OtherLane string `json:"other_lane,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// Summary counts the live members by effective status and overlay.
type Summary struct {
	Members int `json:"members"`
	Live    int `json:"live"`
	Running int `json:"running"`
	Waiting int `json:"waiting_build_slot"`
	Owner   int `json:"waiting_owner"`
	Blocked int `json:"blocked"`
	Done    int `json:"done"`
	Stopped int `json:"stopped"`
	Stale   int `json:"stale"`
	Dead    int `json:"dead"`
	Overlap int `json:"overlaps"`
	// Standby and Parked count live off-duty members on a standing board
	// (additive; absent when zero).
	Standby int `json:"standby,omitempty"`
	Parked  int `json:"parked,omitempty"`
}

// View is the single derivation every surface reads (design 5.0).
type View struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Title         string `json:"title"`
	Handle        string `json:"handle,omitempty"`
	Project       string `json:"project"`
	MissionRef    string `json:"mission_ref,omitempty"`
	SwarmID       string `json:"swarm_id,omitempty"`
	Standing      bool   `json:"standing,omitempty"`
	// Coordinator is the creation-time coordinator (frozen meaning);
	// CurrentCoordinator applies the latest hand-off.
	Coordinator        string        `json:"coordinator,omitempty"`
	CurrentCoordinator string        `json:"current_coordinator,omitempty"`
	Handoffs           []Handoff     `json:"handoffs,omitempty"`
	OriginChat         string        `json:"origin_chat,omitempty"`
	OriginChatTab      string        `json:"origin_chat_tab,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
	ClosedAt           *time.Time    `json:"closed_at,omitempty"`
	FinishedAt         *time.Time    `json:"finished_at,omitempty"`
	Open               bool          `json:"open"`
	StaleMinutes       int           `json:"stale_minutes"`
	PlannedTasks       []PlannedTask `json:"planned_tasks,omitempty"`
	Queue              *TaskQueue    `json:"queue,omitempty"`
	Members            []MemberView  `json:"members"`
	Overlaps           []Overlap     `json:"overlaps"`
	OverlapFiles       []OverlapFile `json:"overlap_files"`
	LandingOrder       []LandingStep `json:"landing_order"`
	Summary            Summary       `json:"summary"`
	Events             []Event       `json:"events,omitempty"`

	// Headline is the one-line card summary Go composes (READY first), and
	// Ready lists the members it counts. Shells render both without deriving.
	Headline string       `json:"headline,omitempty"`
	Ready    []ReadyEntry `json:"ready,omitempty"`

	AutoCloseReady        bool               `json:"auto_close_ready,omitempty"`
	AutoCloseBlockers     []AutoCloseBlocker `json:"auto_close_blockers,omitempty"`
	AutoCloseQueuePending bool               `json:"auto_close_queue_pending,omitempty"`
	// AutoCloseAbandoned is set when every lane is done, left, or silent past
	// the stale bound with no live process, so the board may close without a
	// Git-verified landing. AutoCloseReason is the text recorded on close.
	AutoCloseAbandoned bool   `json:"auto_close_abandoned,omitempty"`
	AutoCloseReason    string `json:"auto_close_reason,omitempty"`
	// AutoCloseAttention is set when only the coordinator is silent: the board
	// is never closed over it, a person decides.
	AutoCloseAttention string `json:"auto_close_attention,omitempty"`

	// CoordinatorSilent is set when the coordinator member is stale or dead.
	CoordinatorSilent string `json:"coordinator_silent,omitempty"`
	// CoordinatorStaleness reads the coordinator's own beat, softened to quiet
	// when an in-process lane beat within the threshold (it is working inside
	// the coordinator's process, so the coordinator is busy, not gone).
	CoordinatorStaleness     Staleness `json:"coordinator_staleness,omitempty"`
	CoordinatorSilentSeconds int       `json:"coordinator_silent_seconds,omitempty"`

	// ReportBatches are the receipts sent to the lead; the Lookout reads them
	// (never serialized, so the view's JSON is unchanged).
	ReportBatches []ReportBatch `json:"-"`
}

// OverlapFile is one touched file and every live lane touching it.
type OverlapFile struct {
	Path     string   `json:"path"`
	Members  []string `json:"members"`
	Reserved bool     `json:"reserved,omitempty"`
}

// ReservedFiles are one-example-account files (CLAUDE.md). A path equal to one
// of these, or under a directory ending in "/", is reserved.
var ReservedFiles = []string{
	"cmd/commandem/agentq.go", "cmd/commandem/runner.go", "cmd/commandem/autopilot.go",
	"cmd/commandem/orchestrate.go", "internal/agents/",
}

func isReserved(p string) bool {
	p = strings.TrimPrefix(p, "./")
	for _, r := range ReservedFiles {
		if p == r || (strings.HasSuffix(r, "/") && strings.HasPrefix(p, r)) {
			return true
		}
	}
	return false
}

// Derive computes the View of s at now. It never mutates s.
func Derive(s *Squadron, now time.Time, d Deps) View {
	thr := StaleThreshold(d.StaleMinutes)
	mins := int(thr / time.Minute)
	v := View{
		SchemaVersion: s.SchemaVersion, ID: s.ID, Title: s.Title, Project: s.Project, Standing: s.Standing,
		MissionRef: s.MissionRef, SwarmID: s.SwarmID, Coordinator: s.Coordinator, CurrentCoordinator: s.CurrentCoordinator(), Handoffs: s.Handoffs, OriginChat: s.OriginChat, OriginChatTab: s.OriginChatTab,
		CreatedAt: s.CreatedAt, ClosedAt: s.ClosedAt, FinishedAt: s.FinishedAt, Open: !s.Closed(), StaleMinutes: mins,
		PlannedTasks: s.PlannedTasks, Queue: s.Queue, Events: s.Events, ReportBatches: s.ReportBatches,
		Members: []MemberView{}, Overlaps: []Overlap{}, OverlapFiles: []OverlapFile{}, LandingOrder: []LandingStep{},
	}
	if s.Queue != nil && len(s.PlannedTasks) > 0 {
		v.PlannedTasks = append([]PlannedTask(nil), s.PlannedTasks...)
		for i := range v.PlannedTasks {
			v.PlannedTasks[i].State = v.PlannedTasks[i].EffectiveState()
		}
	}
	for _, m := range s.Members {
		v.Members = append(v.Members, deriveMember(m, now, thr, d))
	}
	v.PlannedTasks = s.boardTaskViews(v.Members)
	v.AutoCloseReady, v.AutoCloseBlockers = deriveAutoClose(s, d.AutoClose)
	v.AutoCloseQueuePending = d.AutoClose != nil && !s.Standing && !s.Closed() && !s.queueTerminal()
	v.AutoCloseReady = v.AutoCloseReady && !v.AutoCloseQueuePending
	v.AutoCloseAbandoned, v.AutoCloseReason, v.AutoCloseAttention = deriveAbandon(s, v.Members, now, thr, d)
	v.Overlaps = overlaps(v.Members)
	v.Overlaps = append(v.Overlaps, OutsideOverlaps(v.Members, s.Project, d.ProjectLanes)...)
	v.OverlapFiles = overlapFiles(v.Members, v.Overlaps)
	v.LandingOrder = LandingOrder(v.Members)
	v.Handle = s.Handle
	for _, mv := range v.Members {
		v.Summary.Members++
		if mv.Dismissed {
			continue
		}
		if mv.Live() {
			v.Summary.Live++
		}
		switch mv.Status {
		case StatusRunning:
			v.Summary.Running++
		case StatusWaitingBuildSlot:
			v.Summary.Waiting++
		case StatusWaitingOwner:
			v.Summary.Owner++
		case StatusBlocked:
			v.Summary.Blocked++
		case StatusDone:
			v.Summary.Done++
		case StatusStopped:
			v.Summary.Stopped++
		}
		if mv.Live() {
			switch mv.Duty {
			case DutyStandby:
				v.Summary.Standby++
			case DutyParked:
				v.Summary.Parked++
			}
		}
		switch mv.Staleness {
		case StalenessStale:
			if !mv.OffDuty() {
				v.Summary.Stale++
			}
		case StalenessDead:
			v.Summary.Dead++
		}
		if mv.ID == s.CurrentCoordinator() && !mv.OffDuty() && (mv.Staleness == StalenessStale || mv.Staleness == StalenessDead) {
			v.CoordinatorSilent = fmt.Sprintf("coordinator silent since %s", mv.HeartbeatAt.UTC().Format(time.RFC3339))
		}
	}
	v.Summary.Overlap = len(v.Overlaps)
	v.CoordinatorStaleness, v.CoordinatorSilentSeconds = coordinatorLiveness(s.CurrentCoordinator(), v.Members, now, thr)
	v.Ready = readyEntries(v.Members)
	v.Headline = headline(v, s)
	return v
}

// coordinatorLiveness reads the coordinator's staleness and silence. A stale
// coordinator reads quiet, never stale, while an in-process lane beat within
// the threshold: that lane runs inside the coordinator's process.
func coordinatorLiveness(coordinator string, ms []MemberView, now time.Time, thr time.Duration) (Staleness, int) {
	var c *MemberView
	for i := range ms {
		if ms[i].ID == coordinator {
			c = &ms[i]
		}
	}
	if c == nil || coordinator == "" || !c.Live() {
		return "", 0
	}
	st := c.Staleness
	if st == StalenessStale {
		for _, m := range ms {
			if m.InProcess && m.Live() && !m.Dismissed && now.Sub(m.HeartbeatAt) < thr {
				st = StalenessQuiet
				break
			}
		}
	}
	return st, c.SilentSeconds
}

func observeLiveness(m Member, d Deps) (Liveness, int) {
	var newPID int
	l := Liveness{PID: m.PID}
	if m.PID > 0 && d.PIDAlive != nil {
		l.PIDAlive = d.PIDAlive(m.PID, m.PIDStarted)
	} else if m.PID > 0 {
		l.PIDAlive = true // not observable: do not call a lane dead on no evidence
	}
	if m.PID > 0 && !l.PIDAlive && d.SessionAlive != nil && (m.LaneKey != "" || m.SessionID != "" || m.ChatAddress != "") {
		if np, ok := d.SessionAlive(m); ok {
			l.Restarted, newPID = true, np
		}
	}
	if m.PID <= 0 && m.LaneKey != "" && d.SessionAlive != nil {
		_, l.Other = d.SessionAlive(m)
	}
	if !l.Other && m.WorkbenchDir != "" && d.DirBusy != nil {
		l.Other = d.DirBusy(m.WorkbenchDir)
	}
	return l, newPID
}

func deriveMember(m Member, now time.Time, thr time.Duration, d Deps) MemberView {
	mv := MemberView{Member: m, ReportedStatus: m.Status, Status: m.Status}
	if age := now.Sub(m.HeartbeatAt); age > 0 {
		mv.SilentSeconds = int(age.Seconds())
	}
	l, newPID := observeLiveness(m, d)
	mv.Restarted, mv.NewPID = l.Restarted, newPID
	mv.Staleness = ComputeStaleness(m, now, thr, l)
	mv.alive = l.Alive()
	mv.pidAlive = l.PIDAlive || l.Restarted
	// A parked member's dead process is expected, so it does not read stopped.
	if mv.Staleness == StalenessDead && m.Status != StatusDone && m.Status != StatusStopped && m.Duty != DutyParked {
		mv.Status = StatusStopped
	}
	mv.Why = why(m, mv.Staleness, now)
	mv.NeedsOwner = memberNeedsOwner(m, mv.Staleness)
	if mv.Restarted {
		mv.Why = fmt.Sprintf("restarted: process %d replaced %d, same session", mv.NewPID, m.PID)
		if mv.Staleness == StalenessStale {
			mv.Why += ", silent " + humanAge(now.Sub(m.HeartbeatAt))
		}
	}

	if d.SlotWait != nil && m.Status == StatusWaitingBuildSlot {
		if pos, of, ok := d.SlotWait(m); ok {
			mv.WaitPosition, mv.WaitOf = pos, of
		}
	}
	// Touched paths: git wins when observable, else what the lane reported.
	mv.TouchedPaths, mv.TouchedSource = append([]string(nil), m.Paths...), "reported"
	if len(m.Paths) == 0 {
		mv.TouchedSource = ""
	}
	if m.WorkbenchDir != "" && d.Git != nil {
		if g, ok := d.Git(m.WorkbenchDir); ok {
			mv.GitBranch, mv.Dirty, mv.Ahead, mv.Behind, mv.LastCommit = g.Branch, g.Dirty, g.Ahead, g.Behind, g.Commit
			mv.LandedBy = g.LandedBy
			seen := map[string]bool{}
			var merged []string
			for _, p := range append(append([]string(nil), g.Touched...), m.Paths...) {
				if !seen[p] {
					seen[p] = true
					merged = append(merged, p)
				}
			}
			sort.Strings(merged)
			if len(merged) > MaxPaths {
				merged = merged[:MaxPaths]
			}
			mv.TouchedPaths, mv.TouchedSource = merged, "git"
		}
	}
	if d.Workspace {
		mv.Workspace = observeWorkspace(m, d)
	}
	applyMemberTruth(&mv, m, now, thr, d)
	if m.Model != "" {
		mv.ModelSource = "reported"
	}
	switch {
	case !m.Live():
		mv.StopMode = "none"
	case m.PID > 0 && !m.InProcess:
		mv.StopMode = "pid"
	default:
		mv.StopMode = "note"
	}
	mv.FailFirst = "none"
	if m.FailFirstClaimed != "" {
		mv.FailFirst = "claimed"
	}
	if d.Receipts != nil {
		if g, ok := d.Receipts(m); ok {
			gc := g
			mv.Grade = &gc
			mv.TokensSource = "receipts"
			if g.FailFirstSeen {
				mv.FailFirst = "seen"
			}
		}
	}
	if m.Status == StatusDone {
		mv.ClaimedDone = true
		if mv.Grade == nil {
			// No record of a check: a claim of done, never plain "done".
			mv.Grade = &Grade{State: "claimed", Label: "done (claimed)", KnownBy: "the lane reported done; no check is linked"}
		}
	}
	if mv.TokensSource == "" && (m.Tokens > 0 || m.CostUSD > 0) {
		mv.TokensSource = "reported"
	}
	return mv
}

func why(m Member, s Staleness, now time.Time) string {
	age := humanAge(now.Sub(m.HeartbeatAt))
	last := ""
	if m.Task != "" {
		last = ", last: " + m.Task
	}
	switch s {
	case StalenessQuiet:
		return fmt.Sprintf("quiet %s, process alive%s", age, last)
	case StalenessStale:
		return fmt.Sprintf("silent %s%s", age, last)
	case StalenessDead:
		return fmt.Sprintf("process ended, did not leave (last beat %s ago)%s", age, last)
	}
	return ""
}

// overlaps intersects the live members' touched paths and claims, and flags
// reserved files touched by two or more lanes.
func overlaps(ms []MemberView) []Overlap {
	var live []MemberView
	for _, m := range ms {
		if m.Live() && !m.Dismissed {
			live = append(live, m)
		}
	}
	var out []Overlap
	for i := 0; i < len(live); i++ {
		for j := i + 1; j < len(live); j++ {
			a, b := live[i], live[j]
			o := Overlap{Members: []string{a.ID, b.ID}}
			for _, ca := range a.Claims {
				for _, cb := range b.Claims {
					if strings.EqualFold(ca, cb) {
						o.Claims = append(o.Claims, ca)
					}
				}
			}
			seen := map[string]bool{}
			for _, pa := range a.TouchedPaths {
				for _, pb := range b.TouchedPaths {
					if PathsOverlap(pa, pb) {
						p := pa
						if len(pb) > len(pa) {
							p = pb
						}
						if !seen[p] {
							seen[p] = true
							o.Paths = append(o.Paths, p)
						}
					}
				}
			}
			ra, rb := reservedOf(a.TouchedPaths), reservedOf(b.TouchedPaths)
			if len(ra) > 0 && len(rb) > 0 {
				o.Reserved = unionSorted(ra, rb)
			}
			if len(o.Claims) > 0 || len(o.Paths) > 0 || len(o.Reserved) > 0 {
				sort.Strings(o.Paths)
				o.OtherKind = OverlapMember
				o.Reason = memberReason(a.ID, b.ID, o)
				out = append(out, o)
			}
		}
	}
	return out
}

func reservedOf(paths []string) []string {
	var out []string
	for _, p := range paths {
		if isReserved(p) {
			out = append(out, p)
		}
	}
	return out
}

// unionSorted merges two path lists. Reserved files are one lane at a time, so
// two lanes touching ANY reserved file overlap even on different files.
func unionSorted(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append(append([]string(nil), a...), b...) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// overlapFiles regroups the pairwise overlaps by file: one entry per file with
// every lane touching it. Reserved files touched by two or more lanes appear
// too, with the lanes that touch each. Largest group first, then path.
func overlapFiles(ms []MemberView, pairs []Overlap) []OverlapFile {
	byPath := map[string]map[string]bool{}
	add := func(p string, members ...string) {
		if byPath[p] == nil {
			byPath[p] = map[string]bool{}
		}
		for _, m := range members {
			byPath[p][m] = true
		}
	}
	for _, o := range pairs {
		for _, p := range o.Paths {
			add(p, o.Members...)
		}
		for _, r := range o.Reserved {
			for _, m := range ms {
				for _, tp := range m.TouchedPaths {
					if tp == r && m.Live() && !m.Dismissed {
						add(r, m.ID)
					}
				}
			}
		}
	}
	out := []OverlapFile{}
	for p, set := range byPath {
		f := OverlapFile{Path: p, Reserved: isReserved(p)}
		for m := range set {
			f.Members = append(f.Members, m)
		}
		sort.Strings(f.Members)
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Members) != len(out[j].Members) {
			return len(out[i].Members) > len(out[j].Members)
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// memberNeedsOwner is the one definition of "needs me" for a member: it has not
// left and was not dismissed, and it is waiting on the owner, blocked, or stale
// or dead without having finished (done or stopped on its own).
func memberNeedsOwner(m Member, st Staleness) bool {
	if m.LeftAt != nil || m.Dismissed || m.OffDuty() {
		return false
	}
	switch m.Status {
	case StatusWaitingOwner, StatusBlocked:
		return true
	case StatusDone, StatusStopped:
		return false
	}
	return st == StalenessStale || st == StalenessDead
}
