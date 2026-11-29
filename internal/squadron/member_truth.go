package squadron

import (
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
)

// Liveness sources shown to the owner. The word says what proves the lane is
// alive, so a shell prints "active, commit 4m ago" instead of guessing.
const (
	LivenessPID    = "pid"
	LivenessCommit = "commit"
	LivenessLease  = "lease"
	LivenessBeat   = "beat"
)

// applyMemberTruth overlays git, lease and process facts on a derived member.
// A commit newer than the last beat is a sign of life (it used to read STALE
// beside a 25-minute-old commit), the head can outrun the reported task text,
// and the branch says how much is landed. Pure given Deps; never stored.
func applyMemberTruth(mv *MemberView, m Member, now time.Time, thr time.Duration, d Deps) {
	mv.JobID = jobID(m)
	if !m.Live() {
		return
	}
	last := m.HeartbeatAt
	var commitAt time.Time
	if mv.LastCommit != nil {
		commitAt = mv.LastCommit.At
		mv.Unlanded = mv.Ahead
		mv.Landed = mv.Ahead == 0 && !mv.Dirty
		if commitAt.After(last) {
			last = commitAt
		}
	}
	if !last.IsZero() {
		t := last.UTC()
		mv.LastSignalAt = &t
	}
	commitFresh := !commitAt.IsZero() && now.Sub(commitAt) < thr && commitAt.After(m.HeartbeatAt)
	beatFresh := now.Sub(m.HeartbeatAt) < thr
	switch {
	case mv.Staleness == StalenessDead:
	case mv.pidAlive:
		mv.LivenessSource = LivenessPID
	case commitFresh:
		mv.LivenessSource = LivenessCommit
	case beatFresh:
		mv.LivenessSource = LivenessBeat
	case leaseLive(m, d):
		mv.LivenessSource = LivenessLease
	}
	if commitFresh && (mv.Staleness == StalenessStale || mv.Staleness == StalenessQuiet) {
		mv.Staleness = StalenessFresh
		mv.Why = ""
	}
	if mv.LivenessSource == LivenessCommit {
		mv.SilentSeconds = int(now.Sub(commitAt).Seconds())
		mv.Why = fmt.Sprintf("active, commit %s ago", humanAge(now.Sub(commitAt)))
	}
	// The head moved well past the beat that named the task.
	if m.Task != "" && !commitAt.IsZero() && commitAt.Sub(m.HeartbeatAt) >= thr {
		mv.TaskOutdated = true
	}
	applyReady(mv, m)
}

func leaseLive(m Member, d Deps) bool {
	if m.WorkbenchDir == "" || d.Git == nil || d.WorkbenchState == nil {
		return false
	}
	g, ok := d.Git(m.WorkbenchDir)
	if !ok {
		return false
	}
	switch d.WorkbenchState(g) {
	case wblease.Active, wblease.Ready:
		return true
	}
	return false
}

// jobID names the one job a row stands for: the claimed task, else the lane
// and its branch. A row keyed by it cannot fuse two jobs.
func jobID(m Member) string {
	if m.TaskRef != "" {
		return m.TaskRef
	}
	if m.Branch != "" {
		return m.ID + "@" + m.Branch
	}
	return m.ID
}

// applyReady makes READY a state: a verified READY report names a head, and
// the member is READY while that head is still the branch head (or the head is
// not observable). Status done is no longer required.
func applyReady(mv *MemberView, m Member) {
	if m.ReadyHead == "" {
		return
	}
	if mv.LastCommit != nil && mv.LastCommit.SHA != "" &&
		!strings.HasPrefix(mv.LastCommit.SHA, m.ReadyHead) && !strings.HasPrefix(m.ReadyHead, mv.LastCommit.SHA) {
		mv.ReadyOutdated = true
		return
	}
	mv.Ready = true
}

// ReadyEntry is one READY lane on the card.
type ReadyEntry struct {
	Member string `json:"member"`
	SHA    string `json:"sha"`
	// GateState is the evidence word: seen (fail-first observed), claimed or none.
	GateState string `json:"gate_state"`
}

func readyEntries(ms []MemberView) []ReadyEntry {
	var out []ReadyEntry
	for _, m := range ms {
		if m.Ready && m.Live() && !m.Dismissed && !m.Landed {
			sha := m.ReadyHead
			if len(sha) > 9 {
				sha = sha[:9]
			}
			out = append(out, ReadyEntry{Member: m.ID, SHA: sha, GateState: m.FailFirst})
		}
	}
	return out
}

// headline is the card's one line, READY first. Go composes it so every shell
// shows the same words.
func headline(v View, s *Squadron) string {
	var parts []string
	switch len(v.Ready) {
	case 0:
	case 1:
		parts = append(parts, fmt.Sprintf("1 ready to land: %s %s", v.Ready[0].Member, v.Ready[0].SHA))
	default:
		names := make([]string, len(v.Ready))
		for i, r := range v.Ready {
			names[i] = r.Member
		}
		parts = append(parts, fmt.Sprintf("%d ready to land: %s", len(v.Ready), strings.Join(names, ", ")))
	}
	if n := unassigned(v); n > 0 {
		parts = append(parts, fmt.Sprintf("%d unassigned", n))
	}
	if v.CoordinatorSilent != "" && v.CoordinatorSilentSeconds > 0 {
		parts = append(parts, "coordinator silent "+humanAge(time.Duration(v.CoordinatorSilentSeconds)*time.Second))
	}
	return strings.Join(parts, ", ")
}

func unassigned(v View) int {
	n := 0
	for _, t := range v.PlannedTasks {
		if t.EffectiveState() == TaskPending {
			n++
		}
	}
	return n
}
