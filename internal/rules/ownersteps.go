package rules

import (
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// CategoryYourSteps is the Needs you category for things only the owner can do
// (an account setup, a purchase, a decision, a manual upload). It is the wire
// token pinned by contract/vocab.json (needs_you_categories).
const CategoryYourSteps = "your_steps"

// OwnerStep is one open owner step: a Mission task in state (owner request). The policy
// is deterministic: a task is an owner step iff it is not done and its state is
// "ask", on a Mission that is not itself done. No model output feeds it.
type OwnerStep struct {
	Project      string `json:"project"`
	MissionID    string `json:"mission_id"`
	MissionIndex int    `json:"mission_index"`
	MissionTitle string `json:"mission_title"`
	TaskID       string `json:"task_id"`
	TaskIndex    int    `json:"task_index"`
	Title        string `json:"title"`
	Note         string `json:"note,omitempty"`
	// Asked is the RFC3339 time the step was created; empty for a step that
	// predates the field (its age is then unknown, never invented).
	Asked       string `json:"asked,omitempty"`
	ChatSession string `json:"chat_session,omitempty"`
	Anchor      string `json:"anchor,omitempty"`
	// Additive: the saved asking message and why an anchor stayed unresolved.
	AskExcerpt   string `json:"ask_excerpt,omitempty"`
	AskExcerptAt string `json:"ask_excerpt_at,omitempty"`
	AnchorNote   string `json:"anchor_note,omitempty"`
	// Additive: decision steps close on the owner's chat answer; task steps stay
	// open and show "Answered in chat". StepKind is always "decision" or "task".
	StepKind      string `json:"step_kind"`
	AnsweredAt    string `json:"answered_at,omitempty"`
	AnswerExcerpt string `json:"answer_excerpt,omitempty"`
	ClosedBy      string `json:"closed_by,omitempty"`
	// Additive: whether answer detection could read the asking chat. Status is
	// (owner request), (owner request) (chat readable, no owner reply yet) or (owner request)
	// (the step will not close by itself; Note is the reason code). Empty when
	// detection does not apply (no chat or no concrete anchor).
	AnswerStatus string `json:"answer_status,omitempty"`
	AnswerNote   string `json:"answer_note,omitempty"`
	// Additive: set once the Admiral asked this step in its own chat. The Orig*
	// fields keep the lane that raised it, for the relay of the answer.
	AskedBy         string `json:"asked_by,omitempty"`
	OrigChatSession string `json:"orig_chat_session,omitempty"`
	OrigAnchor      string `json:"orig_anchor,omitempty"`
	OrigSessionID   string `json:"orig_session_id,omitempty"`
	// ChatSessionID is the provider session of the chat that raised the step
	// (additive), so a step the Admiral posted but never recorded can still be
	// relayed to its lane.
	ChatSessionID string `json:"chat_session_id,omitempty"`
	// Additive: the step's due date (YYYY-MM-DD), its Mission's state, and a
	// deterministic urgency ("week", "later" or "stale") set when the steps are
	// listed. The panel counts "week" steps, folds "later" ones and hides stale.
	Due          string `json:"due,omitempty"`
	MissionState string `json:"mission_state,omitempty"`
	Urgency      string `json:"urgency,omitempty"`
}

// Step urgencies.
const (
	UrgencyWeek  = "week"
	UrgencyLater = "later"
	UrgencyStale = "stale"
)

// OwnerStepUrgency classifies a step at now. Stale: the due date passed and
// the Mission is done. Week: due within 7 days (an overdue date on an open
// Mission counts), or a decision with no due date on a now/next Mission.
// Everything else is later. Deterministic; no model output.
func OwnerStepUrgency(s OwnerStep, now time.Time) string {
	if due, err := time.Parse("2006-01-02", s.Due); err == nil {
		end := due.Add(24 * time.Hour)
		if now.After(end) && s.MissionState == "done" {
			return UrgencyStale
		}
		if due.Before(now.Add(7 * 24 * time.Hour)) {
			return UrgencyWeek
		}
		return UrgencyLater
	}
	if s.StepKind == StepKindDecision && (s.MissionState == "now" || s.MissionState == "next") {
		return UrgencyWeek
	}
	return UrgencyLater
}

// AskedByAdmiral is the AskedBy token for a step the Admiral asked.
const AskedByAdmiral = "admiral"

// Answer statuses.
const (
	AnswerStatusAnswered   = "answered"
	AnswerStatusWaiting    = "waiting"
	AnswerStatusUnreadable = "unreadable"
)

// Step kinds and the closed-by token.
const (
	StepKindDecision = "decision"
	StepKindTask     = "task"
	ClosedByAnswer   = "answer"
)

// NormalizeStepKind maps a stored value to decision or task; anything else
// (including missing) reads as task, the safe kind that never auto-closes.
func NormalizeStepKind(k string) string {
	if strings.EqualFold(strings.TrimSpace(k), StepKindDecision) {
		return StepKindDecision
	}
	return StepKindTask
}

// Answer is a detected owner reply in the asking chat.
type Answer struct {
	AnsweredAt string
	Excerpt    string
	// Note is a reason code when detection could not read the chat; the step
	// then stays open with AnswerStatus "unreadable".
	Note string
	// Checked is true when detection ran for this step.
	Checked bool
}

// ApplyAnswers merges detected answers (step ID -> Answer) into steps. A
// decision step with an answer leaves the open list and is returned in closed
// with ClosedBy "answer"; a task step stays open with the answered fields. A
// step that already carries answered_at from the roadmap keeps it.
func ApplyAnswers(steps []OwnerStep, answers map[string]Answer) (open, closed []OwnerStep) {
	for _, s := range steps {
		if s.AnsweredAt == "" {
			if a, ok := answers[s.ID()]; ok {
				switch {
				case a.AnsweredAt != "":
					s.AnsweredAt, s.AnswerExcerpt = a.AnsweredAt, a.Excerpt
					s.AnswerStatus = AnswerStatusAnswered
				case a.Note != "":
					s.AnswerStatus, s.AnswerNote = AnswerStatusUnreadable, a.Note
				case a.Checked:
					s.AnswerStatus = AnswerStatusWaiting
				}
			}
		}
		if s.AnsweredAt != "" && s.StepKind == StepKindDecision {
			s.ClosedBy = ClosedByAnswer
			closed = append(closed, s)
			continue
		}
		open = append(open, s)
	}
	return open, closed
}

// ID is the stable identity used by acks, snoozes and notification dedup.
func (s OwnerStep) ID() string { return s.Project + ":" + s.MissionID + ":" + s.TaskID }

// Age renders the step's age against now ("" when unknown).
func (s OwnerStep) Age(now time.Time) string {
	t, err := time.Parse(time.RFC3339, s.Asked)
	if err != nil || t.After(now) {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Hour:
		return "<1h"
	case d < 48*time.Hour:
		return itoa(int(d.Hours())) + "h"
	default:
		return itoa(int(d.Hours()/24)) + "d"
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// OwnerSteps lists the open owner steps of one project's roadmap in roadmap
// order. A task with no durable id is still listed (TaskID empty) so nothing
// the owner must do is hidden; the verbs that write assign ids first.
func OwnerSteps(project string, missions []registry.Mission) []OwnerStep {
	var out []OwnerStep
	for mi, m := range missions {
		if m.Status == "done" {
			continue
		}
		for ti, t := range m.Tasks {
			if t.TaskState() != registry.TaskStateAsk || strings.TrimSpace(t.Title) == "" {
				continue
			}
			out = append(out, OwnerStep{
				Project: project, MissionID: m.Id, MissionIndex: mi + 1, MissionTitle: m.Title,
				TaskID: t.Id, TaskIndex: ti + 1, Title: t.Title, Note: t.Note,
				Asked: t.Asked, ChatSession: t.ChatSession, Anchor: t.Anchor,
				AskExcerpt: t.AskExcerpt, AskExcerptAt: t.AskExcerptAt, AnchorNote: t.AnchorNote,
				StepKind: NormalizeStepKind(t.StepKind), AnsweredAt: t.AnsweredAt, AnswerExcerpt: t.AnswerExcerpt,
				AskedBy: t.AskedBy, OrigChatSession: t.OrigChatSession, OrigAnchor: t.OrigAnchor, OrigSessionID: t.OrigSessionID,
				ChatSessionID: t.ChatSessionID, Due: t.Due, MissionState: m.Status,
			})
		}
	}
	return out
}

// OwnerStepSnoozed reports whether a step is muted at now. snoozedUntil maps
// OwnerStep.ID() to the mute deadline, the same until-timestamp semantics as
// project snoozes: a deadline in the past mutes nothing.
func OwnerStepSnoozed(snoozedUntil map[string]time.Time, s OwnerStep, now time.Time) bool {
	until, ok := snoozedUntil[s.ID()]
	return ok && now.Before(until)
}

// VisibleOwnerSteps drops snoozed steps and orders the rest oldest first (an
// unknown age sorts last), then by project and roadmap position.
func VisibleOwnerSteps(steps []OwnerStep, snoozedUntil map[string]time.Time, now time.Time) []OwnerStep {
	var out []OwnerStep
	for _, s := range steps {
		if OwnerStepSnoozed(snoozedUntil, s, now) {
			continue
		}
		s.Urgency = OwnerStepUrgency(s, now)
		if s.Urgency == UrgencyStale {
			continue
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Asked, out[j].Asked
		if (a == "") != (b == "") {
			return a != ""
		}
		if a != b {
			return a < b
		}
		return out[i].Project < out[j].Project
	})
	return out
}

// OwnerStepStaleAfter is how old a step (by its filed time) or how quiet its
// project (no commit and no chat) may be before the Admiral stops asking it on
// its own (owner decision 2026-11-28: a months-old step from a dormant project
// was posted fresh in two Admiral sessions, Project3 t-22966361).
const OwnerStepStaleAfter = 14 * 24 * time.Hour

// OwnerStepStalePrefix opens every stale reason so a reader can tell the step
// is still open and listed, only not auto-asked.
const OwnerStepStalePrefix = "stale, not auto-asked: "

// OwnerStepStaleReason reports why a pending step is not auto-asked, or "".
// lastActivity is the project's newest commit or chat (zero when unknown, which
// never marks a step stale). Deterministic; no model output.
func OwnerStepStaleReason(s OwnerStep, lastActivity, now time.Time) string {
	if t, err := time.Parse(time.RFC3339, s.Asked); err == nil && now.Sub(t) > OwnerStepStaleAfter {
		return OwnerStepStalePrefix + "filed " + itoa(int(now.Sub(t).Hours()/24)) + " days ago (older than 14 days)"
	}
	if !lastActivity.IsZero() && now.Sub(lastActivity) > OwnerStepStaleAfter {
		return OwnerStepStalePrefix + "no commits or chat in " + s.Project + " for " +
			itoa(int(now.Sub(lastActivity).Hours()/24)) + " days (inactive project)"
	}
	return ""
}
