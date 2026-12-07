package squadron

import (
	"fmt"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
)

// Board task states shown to surfaces (vocab squadron_board_task_states). They
// extend the queue's persisted states with what git and the member's report
// show: ready (the lane reported done, work not on trunk) and landed.
const (
	BoardPending = "pending"
	BoardClaimed = "claimed"
	BoardReady   = "ready"
	BoardLanded  = "landed"
	BoardFailed  = "failed"
)

// BoardTaskStates lists the board states in wire vocabulary order.
var BoardTaskStates = []string{BoardPending, BoardClaimed, BoardReady, BoardLanded, BoardFailed}

// noteAssignment records, on a manual board, which lane took a planned task.
// Only ClaimedBy and ClaimedAt are stamped; State stays empty so the queue
// machinery (which owns State) reads the task as pending.
func (s *Squadron) noteAssignment(memberID, ref string, now time.Time) {
	if s.Queue != nil || ref == "" || memberID == "" {
		return
	}
	t := s.plannedTask(ref)
	if t == nil {
		for i := range s.PlannedTasks {
			if s.PlannedTasks[i].TaskID == ref {
				t = &s.PlannedTasks[i]
				break
			}
		}
	}
	if t == nil || t.ClaimedBy == memberID {
		return
	}
	at := now.UTC()
	t.ClaimedBy, t.ClaimedAt = memberID, &at
}

// holderOf is the member that holds a planned task: the recorded holder on a
// queue or manual board, else a member whose current task ref names it.
func (s *Squadron) holderOf(t PlannedTask) *Member {
	if t.ClaimedBy != "" {
		if m := s.Member(t.ClaimedBy); m != nil {
			return m
		}
	}
	for i := range s.Members {
		ref := s.Members[i].TaskRef
		if ref == t.Ref || (s.Queue == nil && t.TaskID != "" && ref == t.TaskID) {
			return &s.Members[i]
		}
	}
	return nil
}

// boardTaskViews copies the planned tasks and fills the derived fields: who
// holds each task, whether it is unassigned, and its board state. Persisted
// fields are untouched. members are the derived views of s.Members.
func (s *Squadron) boardTaskViews(members []MemberView) []PlannedTask {
	if len(s.PlannedTasks) == 0 {
		return s.PlannedTasks
	}
	byID := map[string]MemberView{}
	for _, m := range members {
		byID[m.ID] = m
	}
	out := append([]PlannedTask(nil), s.PlannedTasks...)
	for i := range out {
		t := &out[i]
		if s.Queue != nil {
			t.State = t.EffectiveState()
		}
		t.MissionTaskRef = t.TaskID
		if t.MissionTaskRef == "" {
			t.MissionTaskRef = t.Ref
		}
		h := s.holderOf(*t)
		if h == nil {
			t.BoardState, t.Unassigned = BoardPending, true
			if s.Queue != nil && t.EffectiveState() == TaskFailed {
				t.BoardState, t.Unassigned = BoardFailed, false
			}
			continue
		}
		t.Holder, t.HolderAddress = h.ID, h.ChatAddress
		t.BoardState = boardStateOf(*t, s.Queue != nil, byID[h.ID])
	}
	return out
}

func memberLanded(m MemberView) bool {
	return m.Workspace != nil && m.Workspace.State == wblease.Landed
}

func boardStateOf(t PlannedTask, queue bool, h MemberView) string {
	if queue {
		switch t.EffectiveState() {
		case TaskPending:
			return BoardPending
		case TaskFailed:
			return BoardFailed
		case TaskClaimed:
			return BoardClaimed
		}
		if memberLanded(h) {
			return BoardLanded
		}
		return BoardReady
	}
	switch {
	case h.Member.ClosedByBoard():
		return BoardPending // closed by the board, not failed: the task is simply unfinished
	case memberLanded(h) && h.Status == StatusDone:
		return BoardLanded
	case h.Status == StatusDone:
		return BoardReady
	case !h.Live() || h.Status == StatusStopped:
		return BoardFailed // the lane ended without reporting done
	}
	return BoardClaimed
}

// manualBoardTerminal is the queue-less counterpart of queueTerminal: every
// planned task has a holder that reported done or left. An unassigned task
// keeps the board open.
func (s *Squadron) manualBoardTerminal() bool {
	for _, t := range s.PlannedTasks {
		h := s.holderOf(t)
		if h == nil || (h.Live() && h.Status != StatusDone) {
			return false
		}
	}
	return true
}

// ResyncMission adds Mission tasks the board does not have yet (matched by
// TaskID, else title) and returns how many were added. Existing rows, with
// their holders, are never replaced. A Mission task keeps its position ref unless
// that ref is taken; then the next free number is used.
func (s *Squadron) ResyncMission(tasks []PlannedTask) (int, error) {
	if s.Closed() {
		return 0, fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	if s.Queue != nil {
		return 0, fmt.Errorf("the Mission board cannot be resynced after the task queue has been configured")
	}
	have := map[string]bool{}
	next := 0
	for _, p := range s.PlannedTasks {
		if p.TaskID != "" {
			have["id:"+p.TaskID] = true
		}
		have["title:"+p.Title] = true
		var n int
		if _, err := fmt.Sscanf(p.Ref, "%d", &n); err == nil && n > next {
			next = n
		}
	}
	added := 0
	for _, t := range tasks {
		if (t.TaskID != "" && have["id:"+t.TaskID]) || have["title:"+t.Title] {
			continue
		}
		if len(s.PlannedTasks) >= MaxPlannedTasks {
			break
		}
		if t.Ref == "" || s.plannedTask(t.Ref) != nil {
			next++
			t.Ref = fmt.Sprint(next)
		} else if n, err := strconv.Atoi(t.Ref); err == nil && n > next {
			next = n
		}
		t.State, t.ClaimedBy, t.ClaimedAt = "", "", nil
		s.PlannedTasks = append(s.PlannedTasks, t)
		added++
	}
	return added, nil
}
