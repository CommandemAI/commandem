package squadron

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	maxTaskAttempts  = 2
	maxQueueFailures = 3
)

var ErrClaimExpired = errors.New("claim expired")

// TaskState is the persisted progression of a task on the planned board.
type TaskState string

const (
	TaskPending TaskState = "pending"
	TaskClaimed TaskState = "claimed"
	TaskDone    TaskState = "done"
	TaskFailed  TaskState = "failed"
)

// TaskStates lists the board states in wire vocabulary order.
var TaskStates = []string{string(TaskPending), string(TaskClaimed), string(TaskDone), string(TaskFailed)}

// TaskQueue governs the planned board. A nil queue is a manual squadron.
type TaskQueue struct {
	Enabled             bool       `json:"enabled"`
	PausedAt            *time.Time `json:"paused_at,omitempty"`
	PauseReason         string     `json:"pause_reason,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures,omitempty"`
	FinishedAt          *time.Time `json:"finished_at,omitempty"`
}

// ClaimToken identifies the exact attempt the member is reporting.
type ClaimToken struct {
	Ref     string
	Attempt int
}

// TaskCompletion records the worker's report. Set Verified only when a
// trusted caller has run and passed the check independently.
type TaskCompletion struct {
	Failure  string
	Check    string
	Verified bool
}

// QueueOutcome is the result of a committed queue update. BlockedReason is
// a routine refusal whose status and event must be saved by Store.Update.
type QueueOutcome struct {
	Next          *PlannedTask `json:"next,omitempty"`
	BlockedReason string       `json:"blocked_reason,omitempty"`
	Finished      bool         `json:"finished"`
	UsageUnknown  bool         `json:"usage_unknown,omitempty"`
}

// ClaimConstraints carries observations collected outside the flock. A caller
// with a current limited reading must set both UsageKnown and UsageLimited.
type ClaimConstraints struct {
	GlobalStop   bool
	UsageKnown   bool
	UsageLimited bool
	Observations map[string]ClaimObservation
}

// ClaimObservation is bound to the observed attempt and member identity, so
// a concurrent pulse or restart invalidates stale process observations.
type ClaimObservation struct {
	member  Member
	attempt int
	stale   Staleness
	alive   bool
	probed  bool
}

// ObserveClaims checks only current claim holders. Do this before Store.Update.
func ObserveClaims(s *Squadron, now time.Time, deps Deps) map[string]ClaimObservation {
	out := make(map[string]ClaimObservation)
	for _, task := range s.PlannedTasks {
		if task.State != TaskClaimed {
			continue
		}
		m := s.Member(task.ClaimedBy)
		if m == nil || !m.Live() {
			continue
		}
		observedMember := *m
		observedMember.WorkbenchDir = workbenchKey(m.WorkbenchDir)
		l, _ := observeLiveness(observedMember, deps)
		hasSession := m.LaneKey == "" && (m.SessionID != "" || m.ChatAddress != "") && deps.SessionAlive != nil
		if m.PID <= 0 && hasSession {
			_, l.Restarted = deps.SessionAlive(*m)
		}
		probed := m.PID > 0 && deps.PIDAlive != nil ||
			(deps.ClaimInventoryKnown != nil && deps.ClaimInventoryKnown(*m))
		out[task.Ref] = ClaimObservation{
			member: *m, attempt: task.Attempts,
			stale: ComputeStaleness(*m, now, StaleThreshold(deps.StaleMinutes), l),
			alive: l.Other || l.Restarted || (l.PIDAlive && deps.PIDAlive != nil), probed: probed,
		}
	}
	return out
}

func (o ClaimObservation) matches(m *Member, attempt int) bool {
	p := o.member
	return m != nil && o.attempt == attempt && p.ID == m.ID && p.HeartbeatAt.Equal(m.HeartbeatAt) &&
		p.JoinedAt.Equal(m.JoinedAt) && p.PID == m.PID && p.PIDStarted == m.PIDStarted &&
		p.WorkbenchDir == m.WorkbenchDir && p.ChatAddress == m.ChatAddress &&
		p.SessionID == m.SessionID && p.RunID == m.RunID
}

// EffectiveState reads tasks written before the queue as pending.
func (t PlannedTask) EffectiveState() TaskState {
	if t.State == "" {
		return TaskPending
	}
	return t.State
}

// ClaimNext assigns the lowest pending ref to the exact member. Invoke it
// inside Store.Update and use the returned claim only after the write succeeds.
func (s *Squadron) ClaimNext(memberID string, now time.Time, limits ClaimConstraints) (QueueOutcome, error) {
	m, err := s.queueMember(memberID)
	if err != nil {
		return QueueOutcome{}, err
	}
	out := s.claimNext(m, now, limits)
	if out.Next != nil {
		detail := fmt.Sprintf("%s took %s of %d: %s", m.ID, out.Next.Ref, len(s.PlannedTasks), out.Next.Title)
		if out.UsageUnknown {
			detail += " (account usage unknown)"
		}
		s.AddEvent(now, EventQueueClaim, m.ID, detail)
	}
	s.finishQueue(now)
	out.Finished = s.Queue != nil && s.Queue.FinishedAt != nil
	return out, nil
}

// CompleteAndClaim applies a fenced report and advances the same member in
// one Store.Update. A refusal to advance does not discard the completion.
func (s *Squadron) CompleteAndClaim(memberID string, token ClaimToken, completion TaskCompletion, now time.Time, limits ClaimConstraints) (QueueOutcome, error) {
	if s.Closed() {
		return QueueOutcome{}, ErrClosed
	}
	m := s.Member(memberID)
	if m == nil {
		return QueueOutcome{}, fmt.Errorf("%w: %q", ErrNoMember, memberID)
	}
	task := s.plannedTask(token.Ref)
	if s.Queue == nil || !m.Live() || token.Attempt < 1 || task == nil ||
		task.State != TaskClaimed || task.ClaimedBy != memberID || task.Attempts != token.Attempt {
		return QueueOutcome{}, fmt.Errorf("%w for task %s attempt %d; stop work on that task and do not land it", ErrClaimExpired, token.Ref, token.Attempt)
	}
	at := now.UTC()
	task.Check = truncate(strings.TrimSpace(completion.Check), MaxReasonBytes)
	m.HeartbeatAt = at
	detail := fmt.Sprintf("%s finished %s of %d", m.ID, task.Ref, len(s.PlannedTasks))
	if failure := strings.TrimSpace(completion.Failure); failure != "" {
		s.failAttempt(task, failure, at)
		detail = fmt.Sprintf("%s failed %s of %d: %s", m.ID, task.Ref, len(s.PlannedTasks), truncate(failure, 65))
	} else {
		task.DoneAt, task.State, task.Result = &at, TaskDone, "claimed"
		if completion.Verified {
			task.Result = "verified"
		}
		s.Queue.ConsecutiveFailures = 0
		detail += " (" + task.Result + ")"
	}
	m.TaskRef, m.Task = "", ""
	m.Status, m.BlockedReason = StatusRunning, ""
	m.recordTrack(now, s.Events)
	s.maybePauseQueue(now)
	var out QueueOutcome
	if !s.queueTerminal() {
		out = s.claimNext(m, now, limits)
	}
	if out.Next == nil && s.Standing && m.ID != s.CurrentCoordinator() && !m.OffDuty() {
		// Idle on a standing board: standby costs nothing until the next claim.
		_, _ = s.SetDuty(m.ID, DutyStandby, "no task to claim", now)
	}
	if out.Next != nil {
		detail += fmt.Sprintf(", took %s: %s", out.Next.Ref, out.Next.Title)
		if out.UsageUnknown {
			detail += " (account usage unknown)"
		}
	}
	s.AddEvent(now, EventQueueCompletion, m.ID, detail)
	s.finishQueue(now)
	out.Finished = s.Queue.FinishedAt != nil
	return out, nil
}

func (s *Squadron) queueMember(id string) (*Member, error) {
	if s.Closed() {
		return nil, ErrClosed
	}
	m := s.Member(id)
	if m == nil || !m.Live() {
		return nil, fmt.Errorf("%w: %q is not an active member", ErrNoMember, id)
	}
	return m, nil
}

func (s *Squadron) claimNext(m *Member, now time.Time, limits ClaimConstraints) QueueOutcome {
	blocked := func(reason string) QueueOutcome {
		s.noteQueueBlock(now, m.ID, reason)
		return QueueOutcome{BlockedReason: reason}
	}
	switch {
	case s.Queue == nil || !s.Queue.Enabled:
		return blocked("The task queue is off.")
	case s.Queue.PausedAt != nil:
		return blocked("The task queue is paused: " + s.Queue.PauseReason)
	case m.StopRequestedAt != nil:
		return blocked("This member has a stop request.")
	case limits.GlobalStop:
		return blocked("The global stop is active.")
	case limits.UsageKnown && limits.UsageLimited:
		const reason = "The member's account is at its usage limit."
		m.Status, m.BlockedReason = StatusWaitingOwner, reason
		m.recordTrack(now, s.Events)
		return blocked(reason)
	}

	for _, t := range s.PlannedTasks {
		if t.State == TaskClaimed && t.ClaimedBy == m.ID {
			return blocked(fmt.Sprintf("%s already holds task %s.", m.ID, t.Ref))
		}
	}

	// Only observations of other holders can recover leases.
	for i := range s.PlannedTasks {
		t := &s.PlannedTasks[i]
		if t.State != TaskClaimed {
			continue
		}
		holder := s.Member(t.ClaimedBy)
		o, observed := limits.Observations[t.Ref]
		switch {
		case holder == nil || !holder.Live():
			s.reclaimTask(t, now, "the holder left")
		case observed && o.matches(holder, t.Attempts):
			if o.stale == StalenessDead || (o.stale == StalenessStale && !o.alive && o.probed) {
				s.reclaimTask(t, now, "the holder has no sign of life")
			} else if o.stale == StalenessStale {
				reason := "its holder's liveness is unconfirmed"
				if o.alive {
					reason = holder.ID + " is still alive"
				}
				s.noteQueueBlock(now, holder.ID, fmt.Sprintf("Task %s has a stale pulse; %s.", t.Ref, reason))
			}
		}
		if s.maybePauseQueue(now) {
			return blocked("The task queue is paused: " + s.Queue.PauseReason)
		}
	}

	var next *PlannedTask
	dir := workbenchKey(m.WorkbenchDir)
	for i := range s.PlannedTasks {
		t := &s.PlannedTasks[i]
		switch t.EffectiveState() {
		case TaskClaimed:
			holder := s.Member(t.ClaimedBy)
			if holder != nil && workbenchKey(holder.WorkbenchDir) == dir {
				return blocked(fmt.Sprintf("%s already holds task %s in this workbench.", holder.ID, t.Ref))
			}
		case TaskPending:
			if next == nil || lessTaskRef(t.Ref, next.Ref) {
				next = t
			}
		}
	}
	if next == nil {
		if s.queueTerminal() {
			return QueueOutcome{Finished: true}
		}
		return blocked("No board tasks are pending.")
	}

	at := now.UTC()
	next.State, next.ClaimedBy, next.ClaimedAt = TaskClaimed, m.ID, &at
	next.Attempts++
	next.DoneAt, next.Result, next.Check = nil, "", ""
	m.TaskRef, m.Task, m.HeartbeatAt = next.Ref, next.Title, at
	m.Status, m.BlockedReason = StatusRunning, ""
	m.wake(now)
	m.recordTrack(now, s.Events)
	claimed := *next
	return QueueOutcome{Next: &claimed, UsageUnknown: !limits.UsageKnown}
}

// Empty paths deliberately share a key. Resolve aliases for existing
// workbenches and retain a cleaned absolute key when a directory is absent.
func workbenchKey(dir string) string {
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return filepath.Clean(dir)
}

func lessTaskRef(a, b string) bool {
	x, ex := strconv.Atoi(a)
	y, ey := strconv.Atoi(b)
	if ex == nil && ey == nil && x != y {
		return x < y
	}
	if (ex == nil) != (ey == nil) {
		return ex == nil
	}
	return a < b
}

// A heartbeat can describe current work, but cannot acquire a board task.
func (s *Squadron) validateQueuedTaskRef(memberID, ref string) error {
	if ref == "" || s.Queue == nil || !s.Queue.Enabled {
		return nil
	}
	t := s.plannedTask(ref)
	if t == nil || t.State != TaskClaimed || t.ClaimedBy != memberID {
		return fmt.Errorf("task %s is not claimed by %s; use `commandem squadron claim` to take a queued task", ref, memberID)
	}
	return nil
}

func (s *Squadron) plannedTask(ref string) *PlannedTask {
	for i := range s.PlannedTasks {
		if s.PlannedTasks[i].Ref == ref {
			return &s.PlannedTasks[i]
		}
	}
	return nil
}

func (s *Squadron) noteQueueBlock(now time.Time, member, detail string) {
	detail = truncate(detail, MaxReasonBytes)
	if n := len(s.Events); n > 0 {
		last := s.Events[n-1]
		if last.Kind == EventQueueBlocked && last.Member == member && last.Detail == detail {
			return
		}
	}
	s.AddEvent(now, EventQueueBlocked, member, detail)
}

func (s *Squadron) failAttempt(t *PlannedTask, reason string, at time.Time) {
	t.State, t.Result, t.ClaimedBy, t.ClaimedAt = TaskPending, truncate(reason, MaxReasonBytes), "", nil
	s.Queue.ConsecutiveFailures++
	if t.Attempts >= maxTaskAttempts {
		t.State, t.DoneAt = TaskFailed, &at
	}
}

func (s *Squadron) reclaimTask(t *PlannedTask, now time.Time, cause string) {
	at := now.UTC()
	holder := t.ClaimedBy
	reason := "Claim recovered because " + cause + "."
	s.failAttempt(t, reason, at)
	if m := s.Member(holder); m != nil && m.TaskRef == t.Ref {
		m.TaskRef, m.Task = "", ""
	}
	s.noteQueueBlock(now, holder, fmt.Sprintf("Task %s: %s", t.Ref, reason))
}

// A member who explicitly leaves forfeits the exact claim it held, even if it
// rejoins under the same member ID before another lane requests a claim.
func (s *Squadron) recoverDepartedClaims(memberID string, now time.Time) {
	if s.Queue == nil {
		return
	}
	for i := range s.PlannedTasks {
		t := &s.PlannedTasks[i]
		if t.State == TaskClaimed && t.ClaimedBy == memberID {
			s.reclaimTask(t, now, "the holder left without reporting the task result")
		}
	}
	s.maybePauseQueue(now)
	s.finishQueue(now)
}

func (s *Squadron) maybePauseQueue(now time.Time) bool {
	if s.Queue.ConsecutiveFailures < maxQueueFailures || !s.Queue.Enabled || s.Queue.PausedAt != nil {
		return false
	}
	_ = s.SetPause(now, "Three consecutive attempts failed or were recovered.")
	return true
}

func (s *Squadron) queueTerminal() bool {
	if s.Queue == nil {
		return s.manualBoardTerminal()
	}
	for _, task := range s.PlannedTasks {
		if task.State != TaskDone && task.State != TaskFailed {
			return false
		}
	}
	return true
}

func (s *Squadron) finishQueue(now time.Time) {
	if s.Queue == nil || s.Queue.FinishedAt != nil || !s.queueTerminal() {
		return
	}
	at := now.UTC()
	s.Queue.FinishedAt, s.FinishedAt = &at, &at
	done, failed := 0, 0
	for _, task := range s.PlannedTasks {
		switch task.State {
		case TaskDone:
			done++
		case TaskFailed:
			failed++
		}
	}
	s.AddEvent(now, EventQueueFinish, "", fmt.Sprintf("Task queue finished with %d done and %d failed.", done, failed))
}

// SetPause prevents new claims while allowing work in hand to finish.
func (s *Squadron) SetPause(now time.Time, reason string) error {
	if s.Closed() {
		return ErrClosed
	}
	if s.Queue == nil || !s.Queue.Enabled || s.Queue.PausedAt != nil || s.Queue.FinishedAt != nil {
		return nil
	}
	if reason = strings.TrimSpace(reason); reason == "" {
		reason = "Paused by the owner."
	}
	at := now.UTC()
	s.Queue.PausedAt, s.Queue.PauseReason = &at, truncate(reason, MaxReasonBytes)
	s.AddEvent(now, EventQueuePause, "", "Task queue paused: "+reason)
	return nil
}

// Resume enables the board and resets a previous automatic pause's streak.
func (s *Squadron) Resume(now time.Time) error {
	if s.Closed() {
		return ErrClosed
	}
	if len(s.PlannedTasks) == 0 {
		return fmt.Errorf("the task queue needs a Mission board with open tasks; link a Mission first")
	}
	if s.Queue != nil && (s.Queue.FinishedAt != nil || (s.Queue.Enabled && s.Queue.PausedAt == nil)) {
		return nil
	}
	for _, m := range s.Members {
		if !m.Live() || m.TaskRef == "" {
			continue
		}
		t := s.plannedTask(m.TaskRef)
		if t == nil || t.State != TaskClaimed || t.ClaimedBy != m.ID {
			return fmt.Errorf("%s still holds manual task %s; finish or clear that assignment before enabling the queue", m.ID, m.TaskRef)
		}
	}
	if s.Queue == nil {
		s.Queue = &TaskQueue{}
	}
	s.Queue.Enabled, s.Queue.PausedAt, s.Queue.PauseReason, s.Queue.ConsecutiveFailures = true, nil, "", 0
	s.AddEvent(now, EventQueuePause, "", "Task queue resumed.")
	s.finishQueue(now)
	return nil
}

// Off disables new claims and preserves work in hand and the board history.
func (s *Squadron) Off(now time.Time) error {
	if s.Closed() {
		return ErrClosed
	}
	if s.Queue == nil || !s.Queue.Enabled {
		return nil
	}
	s.Queue.Enabled, s.Queue.PausedAt, s.Queue.PauseReason = false, nil, ""
	s.AddEvent(now, EventQueuePause, "", "Task queue turned off.")
	return nil
}

// ReleaseTask recovers an owner-selected claim and fences its prior attempt.
func (s *Squadron) ReleaseTask(ref string, now time.Time) error {
	if s.Closed() {
		return ErrClosed
	}
	t := s.plannedTask(ref)
	if s.Queue == nil || t == nil || t.State != TaskClaimed {
		return fmt.Errorf("task %q has no active queue claim", ref)
	}
	s.reclaimTask(t, now, "the owner released it")
	s.maybePauseQueue(now)
	s.finishQueue(now)
	return nil
}
