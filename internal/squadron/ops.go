package squadron

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// ClaimWarning reports that a new claim or declared path collides with a live
// member's. Claims always proceed (owner decision 3); the warning is surfaced
// and a claim_overlap event is recorded.
type ClaimWarning struct {
	Kind         string // "unit" or "path"
	Value        string
	Holder       string
	HolderStatus Status
	HolderAge    time.Duration
}

// String is the stderr text, without the "commandem: warning: " prefix.
func (w ClaimWarning) String() string {
	what := "unit"
	if w.Kind == "path" {
		what = "path"
	}
	return fmt.Sprintf("%s %q is already claimed by %s (%s, %s)", what, w.Value, w.Holder, w.HolderStatus, humanAge(w.HolderAge))
}

func humanAge(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

// JoinInput is what a lane reports when it joins or re-joins.
type JoinInput struct {
	ID          string
	Role        string
	Agent       string
	Model       string
	Account     string
	Loadout     string
	PoolReason  string
	BriefID     string
	Leader      bool
	Dir         string
	Branch      string
	Task        string
	TaskRef     string
	Claims      []string
	Paths       []string
	PID         int
	PIDStarted  string
	RunID       string
	ChatAddress string
	SessionID   string
	InProcess   bool
	BuildLabel  string
	Status      Status // empty means running
	// EnrolledBy records how the lane joined: dispatch, fanout or manual.
	EnrolledBy string
	// LaneKey is the caller-verified route and does not grant coordinator authority.
	LaneKey string
}

// BeatInput carries the fields a beat may change. Nil pointers leave a field
// alone.
type BeatInput struct {
	ID        string
	Task      *string
	TaskRef   *string
	Status    Status
	Blocked   *string
	FailFirst *string
	Claims    []string
	Paths     []string
	Tokens    *int64
	CostUSD   *float64
	// PID, when set, replaces the recorded pid: a lane that restarted beats from
	// its new process. PIDStarted is that process's start time.
	PID        int
	PIDStarted string
	SessionID  *string
	// BuildLabel is the heavy.sh label of the build being waited on or run.
	BuildLabel *string
	// Agent, Model, Account and ChatAddress correct what the lane reported at
	// join. A nil or empty value leaves the field alone.
	Agent       *string
	Model       *string
	Account     *string
	ChatAddress *string
	// ReadyHead marks the member READY at this head (a verified READY report).
	ReadyHead *string
	// ReadyReport is the rendered ready.v1 for ReadyHead. A second report for
	// the same head with different bytes is refused. Nil leaves the stored report alone.
	ReadyReport *string
}

func cleanList(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func mergeList(have, add []string) ([]string, bool) {
	changed := false
	seen := map[string]bool{}
	for _, v := range have {
		seen[v] = true
	}
	for _, v := range cleanList(add) {
		if !seen[v] {
			have = append(have, v)
			seen[v] = true
			changed = true
		}
	}
	return have, changed
}

func (s *Squadron) plannedTitle(ref string) string {
	for _, p := range s.PlannedTasks {
		if p.Ref == ref || (p.TaskID != "" && p.TaskID == ref) {
			return p.Title
		}
	}
	return ""
}

// ReservedMemberName reports whether a member name is taken by the fleet
// orchestrator: admiral, or its older name commander, with or without a leading @.
func ReservedMemberName(name string) bool {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "@")) {
	case "admiral", "commander":
		return true
	}
	return false
}

// isAdmiralStaffSeat reports whether id is the Admiral's own coordinator seat on a standing staff board.
func (s *Squadron) isAdmiralStaffSeat(id string) bool {
	return s.Standing && s.OriginChatTab != "" && strings.EqualFold(strings.TrimSpace(id), "admiral")
}

// Join adds the member or updates it (idempotent on ID). It returns claim
// warnings; the claim is recorded regardless.
func (s *Squadron) Join(in JoinInput, now time.Time) ([]ClaimWarning, error) {
	if s.Closed() {
		return nil, fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" {
		return nil, fmt.Errorf("a member name is required (--as NAME)")
	}
	// The one exception: the Admiral's OWN standing staff board enrolls the Admiral as its coordinator member
	// (named admiral). Every other squadron, and the name commander anywhere, stays reserved.
	if ReservedMemberName(in.ID) && !s.isAdmiralStaffSeat(in.ID) {
		return nil, fmt.Errorf("%w: %q names the Admiral (the fleet orchestrator), so it cannot be a squadron member; choose another name with --as", ErrReservedMemberName, in.ID)
	}
	if in.Status == "" {
		in.Status = StatusRunning
	}
	if !in.Status.Valid() {
		return nil, fmt.Errorf("unknown status %q", in.Status)
	}
	if err := s.validateQueuedTaskRef(in.ID, in.TaskRef); err != nil {
		return nil, err
	}
	if in.Task == "" && in.TaskRef != "" {
		in.Task = s.plannedTitle(in.TaskRef)
	}
	claims, paths := cleanList(in.Claims), cleanList(in.Paths)
	warns := s.claimWarnings(in.ID, claims, paths, now)

	m := s.Member(in.ID)
	if m != nil && m.LaneKey != "" && in.LaneKey != "" && m.LaneKey != in.LaneKey {
		return nil, fmt.Errorf("member %q is already enrolled on lane %q", m.ID, m.LaneKey)
	}
	if m != nil && in.Dir != "" && s.Queue != nil {
		for _, task := range s.PlannedTasks {
			if task.State == TaskClaimed && task.ClaimedBy == m.ID && workbenchKey(in.Dir) != workbenchKey(m.WorkbenchDir) {
				return nil, fmt.Errorf("%s must finish or release task %s before changing workbenches", m.ID, task.Ref)
			}
		}
	}
	if m == nil {
		if len(s.Members) >= MaxMembers {
			return nil, fmt.Errorf("squadron %s already has %d members", s.ID, MaxMembers)
		}
		s.Members = append(s.Members, Member{ID: in.ID, JoinedAt: now.UTC()})
		m = &s.Members[len(s.Members)-1]
		s.AddEvent(now, EventJoined, in.ID, joinDetail(in))
		if s.CurrentCoordinator() == "" {
			s.Coordinator = in.ID
		}
	} else if m.LeftAt != nil {
		m.LeftAt, m.LeaveReason, m.DepartureHead = nil, "", ""
		s.AddEvent(now, EventJoined, in.ID, "rejoined")
	}
	setStr := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	setStr(&m.Role, in.Role)
	setStr(&m.Agent, in.Agent)
	setStr(&m.Model, in.Model)
	setStr(&m.Account, in.Account)
	setStr(&m.Loadout, in.Loadout)
	setStr(&m.PoolReason, in.PoolReason)
	setStr(&m.BriefID, in.BriefID)
	setStr(&m.EnrolledBy, in.EnrolledBy)
	if in.Leader {
		m.Leader = true
	}
	setStr(&m.WorkbenchDir, in.Dir)
	setStr(&m.Branch, in.Branch)
	setStr(&m.TaskRef, in.TaskRef)
	s.noteAssignment(m.ID, in.TaskRef, now)
	setStr(&m.PIDStarted, in.PIDStarted)
	setStr(&m.RunID, in.RunID)
	setStr(&m.LaneKey, in.LaneKey)
	setStr(&m.ChatAddress, in.ChatAddress)
	setStr(&m.SessionID, in.SessionID)
	setStr(&m.BuildLabel, in.BuildLabel)
	if in.Task != "" && in.Task != m.Task {
		if m.Task != "" {
			s.AddEvent(now, EventTaskChanged, in.ID, in.Task)
		}
		m.Task = in.Task
	}
	if in.PID > 0 {
		m.PID = in.PID
	}
	if in.InProcess {
		m.InProcess = true
	}
	m.Claims, _ = mergeList(m.Claims, claims)
	m.Paths, _ = mergeList(m.Paths, paths)
	m.Status = in.Status
	m.HeartbeatAt = now.UTC()
	m.recordTrack(now, s.Events)
	s.recordOverlaps(in.ID, warns, now)
	return warns, nil
}

func joinDetail(in JoinInput) string {
	var parts []string
	if in.Role != "" {
		parts = append(parts, in.Role)
	}
	if in.Task != "" {
		parts = append(parts, in.Task)
	}
	return strings.Join(parts, ": ")
}

// Beat refreshes a member's heartbeat and any changed fields. changed is false
// for a no-op beat inside NoOpBeatWindow of the last write, which the caller
// must not persist.
func (s *Squadron) Beat(in BeatInput, now time.Time) (changed bool, warns []ClaimWarning, err error) {
	if s.Closed() {
		return false, nil, fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	m := s.Member(in.ID)
	if m == nil {
		return false, nil, fmt.Errorf("%w: %q is not in %s; run `commandem squadron join` first", ErrNoMember, in.ID, s.ID)
	}
	if in.Status != "" && !in.Status.Valid() {
		return false, nil, fmt.Errorf("unknown status %q", in.Status)
	}
	if m.LeftAt != nil {
		return false, nil, fmt.Errorf("%w: %q already left %s; run `commandem squadron join` to return", ErrNoMember, in.ID, s.ID)
	}
	if in.TaskRef != nil {
		if err := s.validateQueuedTaskRef(in.ID, *in.TaskRef); err != nil {
			return false, nil, err
		}
		if in.Task == nil {
			if t := s.plannedTitle(*in.TaskRef); t != "" {
				in.Task = &t
			}
		}
	}
	for _, f := range []struct {
		dst *string
		src *string
	}{{&m.Agent, in.Agent}, {&m.Model, in.Model}, {&m.Account, in.Account}, {&m.ChatAddress, in.ChatAddress}} {
		if f.src != nil && *f.src != "" && *f.src != *f.dst {
			*f.dst, changed = *f.src, true
		}
	}
	claims, paths := cleanList(in.Claims), cleanList(in.Paths)
	warns = s.claimWarnings(in.ID, claims, paths, now)

	if in.Task != nil && *in.Task != m.Task {
		m.Task = *in.Task
		s.AddEvent(now, EventTaskChanged, in.ID, m.Task)
		changed = true
	}
	if in.TaskRef != nil && *in.TaskRef != m.TaskRef {
		m.TaskRef = *in.TaskRef
		s.noteAssignment(m.ID, m.TaskRef, now)
		changed = true
	}
	status := in.Status
	if in.Blocked != nil {
		status = StatusBlocked
		if m.BlockedReason != *in.Blocked {
			m.BlockedReason = *in.Blocked
			changed = true
		}
	}
	if status != "" && status != m.Status {
		s.AddEvent(now, EventStatusChange, in.ID, string(status))
		m.Status = status
		changed = true
		if status != StatusBlocked && in.Blocked == nil && m.BlockedReason != "" {
			m.BlockedReason = ""
		}
	}
	if in.BuildLabel != nil && *in.BuildLabel != m.BuildLabel {
		m.BuildLabel, changed = *in.BuildLabel, true
	}
	if in.FailFirst != nil && *in.FailFirst != m.FailFirstClaimed {
		m.FailFirstClaimed = *in.FailFirst
		changed = true
	}
	if in.PID > 0 && (in.PID != m.PID || (in.PIDStarted != "" && in.PIDStarted != m.PIDStarted)) {
		m.PID, m.PIDStarted, changed = in.PID, in.PIDStarted, true
	}
	if in.SessionID != nil && *in.SessionID != m.SessionID {
		m.SessionID, changed = *in.SessionID, true
	}
	prevHead, prevReport := m.ReadyHead, m.ReadyReport
	if in.ReadyHead != nil && *in.ReadyHead != "" && *in.ReadyHead != m.ReadyHead {
		t := now.UTC()
		m.ReadyHead, m.ReadyAt, changed = *in.ReadyHead, &t, true
	}
	if in.ReadyReport != nil {
		nextHead := prevHead
		if in.ReadyHead != nil && *in.ReadyHead != "" {
			nextHead = *in.ReadyHead
		}
		// A new head is a new artifact. Only a second body for the same head conflicts.
		if nextHead == prevHead && prevHead != "" && prevReport != "" && *in.ReadyReport != prevReport {
			return false, nil, fmt.Errorf("READY report already identifies different bytes")
		}
		if *in.ReadyReport != m.ReadyReport {
			m.ReadyReport = *in.ReadyReport
			changed = true
		}
	}
	var c1, c2 bool
	m.Claims, c1 = mergeList(m.Claims, claims)
	m.Paths, c2 = mergeList(m.Paths, paths)
	changed = changed || c1 || c2
	if in.Tokens != nil && *in.Tokens != m.Tokens {
		m.Tokens, changed = *in.Tokens, true
	}
	if in.CostUSD != nil && *in.CostUSD != m.CostUSD {
		m.CostUSD, changed = *in.CostUSD, true
	}
	// A keyed lane can beat immediately after another lane enrolls it. The
	// join timestamp alone is no evidence that the enrolled lane checked in.
	firstKeyedBeat := m.LaneKey != "" && m.FirstBeatAt == nil
	if !changed && !firstKeyedBeat && now.Sub(m.HeartbeatAt) < NoOpBeatWindow {
		return false, nil, nil
	}
	if m.FirstBeatAt == nil {
		t := now.UTC()
		m.FirstBeatAt = &t
	}
	m.HeartbeatAt = now.UTC()
	m.recordTrack(now, s.Events)
	s.recordOverlaps(in.ID, warns, now)
	return true, warns, nil
}

// Leave marks a member as finished. done=true means it claims completion;
// otherwise it left stopped with reason.
func (s *Squadron) Leave(id string, done bool, reason string, now time.Time) error {
	m := s.Member(id)
	if m == nil {
		return fmt.Errorf("%w: %q is not in %s", ErrNoMember, id, s.ID)
	}
	t := now.UTC()
	m.LeftAt, m.HeartbeatAt, m.LeaveReason = &t, t, reason
	if done {
		m.Status = StatusDone
		s.AddEvent(now, EventLeftDone, id, "")
	} else {
		m.Status = StatusStopped
		s.AddEvent(now, EventLeftStopped, id, reason)
	}
	m.recordTrack(now, s.Events)
	s.recoverDepartedClaims(id, now)
	return nil
}

// Leave reasons written when a close finalizes a member. They are distinct
// from a lane's own stop so a board can tell "the coordinator closed it" from
// "the lane failed".
const (
	LeaveClosedByCoordinator = "closed by coordinator"
	LeaveAbandoned           = "abandoned"
)

// ClosedByBoard reports whether the member was stopped by a squadron close or
// the abandon sweep rather than by its own lane.
func (m Member) ClosedByBoard() bool {
	return m.Status == StatusStopped &&
		(m.LeaveReason == LeaveClosedByCoordinator || m.LeaveReason == LeaveAbandoned)
}

// Close ends the squadron, finalizing only members with no live process (see
// finalizeMembers). A recorded pid counts as alive when it cannot be observed.
func (s *Squadron) Close(now time.Time) error {
	_, err := s.CloseWith(now, Deps{})
	return err
}

// CloseWith is Close with observed liveness. It returns the ids of members
// left running because their process is alive, so the caller can warn.
func (s *Squadron) CloseWith(now time.Time, d Deps) ([]string, error) {
	if s.Closed() {
		return nil, fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	t := now.UTC()
	s.ClosedAt = &t
	s.AddEvent(now, EventClosed, "", "")
	return s.finalizeMembers(now, LeaveClosedByCoordinator, d), nil
}

// ErrLiveMembers is returned by CloseChecked when a member is still running or
// waiting and the close was not forced.
var ErrLiveMembers = errors.New("squadron has live members")

// ActiveMembers names the members still running or waiting: not left, not
// done, not the coordinator (who issues the close), status running or
// waiting_*, and not observed dead. Each entry is
// "id (status)". A member whose process is observed dead is not active; a
// close finalizes it as before.
func (s *Squadron) ActiveMembers(now time.Time, d Deps) []string {
	thr := StaleThreshold(d.StaleMinutes)
	var out []string
	for _, m := range s.Members {
		if m.LeftAt != nil || m.ID == s.CurrentCoordinator() {
			continue // the coordinator is the lane issuing the close
		}
		switch m.Status {
		case StatusRunning, StatusWaitingBuildSlot, StatusWaitingOwner:
		default:
			continue
		}
		if mv := deriveMember(m, now, thr, d); mv.Status == StatusStopped {
			continue
		}
		out = append(out, fmt.Sprintf("%s (%s)", m.ID, m.Status))
	}
	return out
}

// CloseChecked is the owner-facing close. Without force it refuses, changing
// nothing, while any member is running or waiting, and names them. With force
// it closes and also finalizes those live members; it returns their names
// (the same "id (status)" form) so the caller can say what it ended. It never
// signals a process. Members with a live process but another status (blocked)
// are left as CloseWith leaves them and returned as left.
func (s *Squadron) CloseChecked(now time.Time, d Deps, force bool) (left, forced []string, err error) {
	if s.Closed() {
		return nil, nil, fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	active := s.ActiveMembers(now, d)
	if len(active) > 0 && !force {
		return nil, nil, fmt.Errorf("%w: %s has %d member(s) still running or waiting: %s; stop them or pass --force",
			ErrLiveMembers, s.ID, len(active), strings.Join(active, ", "))
	}
	t := now.UTC()
	s.ClosedAt = &t
	s.AddEvent(now, EventClosed, "", "")
	return s.finalize(now, LeaveClosedByCoordinator, d, force), active, nil
}

// finalizeMembers settles the members of a closing board.
//
// Owner decision 2026-11-30: a close finalizes ONLY members with no live
// process. A member whose process is alive is left exactly as it was (it can
// still beat, land and leave on its own) and is returned so the caller warns;
// the close is never refused. A finalized member keeps its prior status in
// PriorStatus, leaves with a distinct reason (LeaveClosedByCoordinator, or
// LeaveAbandoned from the sweep), and a manual task board does not derive
// "failed" from it. Done members and members that already left are untouched.
// Only additive fields are written (StoppedAt, StoppedReason, PriorStatus).
func (s *Squadron) finalizeMembers(now time.Time, leaveReason string, d Deps) []string {
	return s.finalize(now, leaveReason, d, false)
}

// finalize is finalizeMembers; force also settles members whose process is
// alive (the owner's explicit close --force), still without signaling them.
func (s *Squadron) finalize(now time.Time, leaveReason string, d Deps, force bool) []string {
	t := now.UTC()
	var live []string
	for i := range s.Members {
		m := &s.Members[i]
		if m.LeftAt != nil || m.Status == StatusDone {
			continue
		}
		if l, _ := observeLiveness(*m, d); l.Alive() && !force {
			live = append(live, m.ID)
			continue
		}
		m.PriorStatus = m.Status
		m.Status = StatusStopped
		m.LeftAt = &t
		m.StoppedAt = &t
		m.StoppedReason = leaveReason
		m.LeaveReason = leaveReason
		m.recordTrack(now, s.Events)
	}
	return live
}

// claimWarnings checks the new claims and paths against every other member
// that has not left, stale ones included (a stale lane may still hold work).
func (s *Squadron) claimWarnings(self string, claims, paths []string, now time.Time) []ClaimWarning {
	var out []ClaimWarning
	for _, o := range s.Members {
		if o.ID == self || !o.Live() {
			continue
		}
		age := now.Sub(o.HeartbeatAt)
		for _, c := range claims {
			for _, oc := range o.Claims {
				if strings.EqualFold(c, oc) {
					out = append(out, ClaimWarning{"unit", c, o.ID, o.Status, age})
				}
			}
		}
		for _, p := range paths {
			for _, op := range o.Paths {
				if PathsOverlap(p, op) {
					out = append(out, ClaimWarning{"path", p, o.ID, o.Status, age})
					break
				}
			}
		}
	}
	return out
}

func (s *Squadron) recordOverlaps(member string, warns []ClaimWarning, now time.Time) {
	for _, w := range warns {
		s.AddEvent(now, EventClaimOverlap, member, w.String())
	}
}

// PathsOverlap reports whether two repo paths are the same or one contains the
// other (a directory claim covers the files under it).
func PathsOverlap(a, b string) bool {
	a, b = path.Clean(strings.TrimSuffix(a, "/")), path.Clean(strings.TrimSuffix(b, "/"))
	if a == b {
		return true
	}
	return strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// RecordStop records that a stop was asked of (or carried out on) a member.
// killed=true means its process was ended directly: the member is marked
// stopped and left. Otherwise only the request is recorded (a stop note to the
// coordinator for an in-process lane), and the member keeps its status until
// it complies and leaves.
func (s *Squadron) RecordStop(id, detail string, killed bool, now time.Time) error {
	m := s.Member(id)
	if m == nil {
		return fmt.Errorf("%w: %q is not in %s", ErrNoMember, id, s.ID)
	}
	t := now.UTC()
	m.StopRequestedAt = &t
	if killed {
		m.LeftAt, m.Status, m.LeaveReason = &t, StatusStopped, truncate(detail, MaxReasonBytes)
	}
	s.AddEvent(now, EventStopped, id, detail)
	if killed {
		s.recoverDepartedClaims(id, now)
	}
	return nil
}

// LinkMission sets the squadron's Mission and the planned tasks filled from
// its open tasks. It replaces planned tasks only when tasks is non-nil.
func (s *Squadron) LinkMission(ref string, tasks []PlannedTask) error {
	if s.Closed() {
		return fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	if s.Queue != nil && (tasks != nil || ref != s.MissionRef) {
		return fmt.Errorf("the Mission board cannot be replaced after the task queue has been configured")
	}
	if tasks != nil && ref == s.MissionRef && len(s.PlannedTasks) > 0 {
		// Linking the same Mission again picks up tasks added since, and keeps
		// every existing row with its holder.
		_, err := s.ResyncMission(tasks)
		return err
	}
	s.MissionRef = ref
	if tasks != nil {
		s.PlannedTasks = tasks
	}
	return nil
}

// CurrentCoordinator is the coordinator now: the latest hand-off's target, or
// the creation-time Coordinator when there is none.
func (s *Squadron) CurrentCoordinator() string {
	if n := len(s.Handoffs); n > 0 {
		return s.Handoffs[n-1].To
	}
	return s.Coordinator
}

// HandOff passes the coordinator role to a live member. The creation-time
// Coordinator is never rewritten; the change is appended to Handoffs.
func (s *Squadron) HandOff(to string, now time.Time) error {
	if s.CoordinatorBinding != nil {
		return fmt.Errorf("bound handoff requires verified authority")
	}
	return s.handOff(to, now)
}

func (s *Squadron) handOff(to string, now time.Time) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return fmt.Errorf("a new coordinator is required (--to)")
	}
	if s.Closed() {
		return fmt.Errorf("squadron %s is closed", s.ID)
	}
	m := s.Member(to)
	if m == nil || !m.Live() {
		return fmt.Errorf("%s is not a live member of squadron %s; join it first", to, s.ID)
	}
	from := s.CurrentCoordinator()
	if from == to {
		return fmt.Errorf("%s is already the coordinator of squadron %s", to, s.ID)
	}
	s.Handoffs = append(s.Handoffs, Handoff{From: from, To: to, At: now.UTC()})
	return nil
}

// Rename changes the title and handle. The id never changes. taken lists the
// handles of the OTHER open squadrons.
func (s *Squadron) Rename(title string, taken map[string]bool) error {
	title = truncate(strings.TrimSpace(title), maxTitleBytes)
	if title == "" {
		return fmt.Errorf("a new name is required")
	}
	s.Title = title
	s.Handle = UniqueHandle(Slug(title), taken)
	return nil
}
