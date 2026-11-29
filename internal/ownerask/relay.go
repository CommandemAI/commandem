package ownerask

// Relay of an owner's answer to the lane that raised the step (Mission
// m-e35424b8). When the Admiral resolves a step, the lane that asked for it is
// not in the conversation, so the answer is sent back as an ordinary announce
// note to that lane. The record lives in the answers sidecar next to the answer
// itself, so a restart never loses it and never sends it twice.
//
// Two rules carry the safety: the lane address is re-resolved from the lane
// ledger immediately before EACH send (an app relaunch changes addresses, and a
// stale one can still be accepted while delivering to a different lane), and an
// address whose ledger row belongs to another session is never used.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/rules"
)

// Relay tuning. MaxRelayAttempts bounds sends across runs; the answer stays
// listed as undelivered after that (T11 keeps firing) rather than going quiet.
const (
	MaxRelayAttempts = 6
	// StagedStaleAfter is how long a staged note may wait for the app to pick
	// it up before it is withdrawn and sent again to a re-resolved lane.
	StagedStaleAfter = 10 * time.Minute
)

// Relay statuses.
const (
	RelayStaged    = "staged"
	RelayDelivered = "delivered"
	RelayFailed    = "failed"
	RelayGaveUp    = "gave_up"
)

// RelayEntry is the self-contained record of one answer to send back. It is
// captured when the answer is detected, so it survives the step being closed
// and removed from the roadmap.
type RelayEntry struct {
	Project string `json:"project"`
	TaskID  string `json:"task_id"`
	Title   string `json:"title"`
	Kind    string `json:"kind,omitempty"`
	// Lane and SessionID name the originating chat as recorded when the
	// Admiral asked the step.
	Lane       string `json:"lane,omitempty"`
	SessionID  string `json:"session_id,omitempty"`
	AnsweredAt string `json:"answered_at,omitempty"`
	// Answer is the redacted reply, empty outside standard privacy.
	Answer        string `json:"answer,omitempty"`
	Attempts      int    `json:"attempts,omitempty"`
	LastAttemptAt string `json:"last_attempt_at,omitempty"`
	// SentTo is the live address the note was last staged for (re-resolved).
	SentTo      string `json:"sent_to,omitempty"`
	AnnounceID  string `json:"announce_id,omitempty"`
	StagedAt    string `json:"staged_at,omitempty"`
	DeliveredAt string `json:"delivered_at,omitempty"`
	// HandledBy, HandledAt and HandledNote record a relay settled out of band
	// (the owner or a lane told the asker another way); additive.
	HandledBy   string `json:"handled_by,omitempty"`
	HandledAt   string `json:"handled_at,omitempty"`
	HandledNote string `json:"handled_note,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

// ResolveLane re-resolves a recorded relay session against the current ledger.
// An address-only record predates session capture and can only reach its exact
// address when that row's process identity is still valid.
func ResolveLane(addr, sessionID string, snap chatlanes.Snapshot, processMatches func(int, string) bool) (string, string, error) {
	addr, sessionID = strings.TrimSpace(addr), strings.TrimSpace(sessionID)
	project := func(lane chatlanes.Entry) string {
		if lane.Project == nil {
			return ""
		}
		return *lane.Project
	}
	if sessionID != "" {
		lane, ok := laneid.Resolve(sessionID, snap.Lanes, processMatches)
		if ok {
			return *lane.Address, project(lane), nil
		}
		return "", "", fmt.Errorf("unresolved: session %s has no live lane that can be resolved uniquely in the lane ledger (recorded address %s)", sessionID, orDash(addr))
	}
	for _, lane := range snap.Lanes {
		if lane.Address != nil && strings.EqualFold(*lane.Address, addr) &&
			announce.ValidLaneAddress(*lane.Address) && laneid.MatchesProcess(lane, processMatches) {
			return *lane.Address, project(lane), nil
		}
	}
	return "", "", fmt.Errorf("unresolved: the lane that asked (%s) is not live in the lane ledger and no session id was recorded for it", orDash(addr))
}

func orDash(s string) string {
	if s == "" {
		return "no address recorded"
	}
	return s
}

// RelayMessage is the note the lane receives.
func RelayMessage(e RelayEntry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The owner answered your owner step through the Admiral.\nStep: %s (%s, %s)\n", strings.TrimSpace(e.Title), e.Project, e.TaskID)
	if strings.TrimSpace(e.Answer) != "" {
		fmt.Fprintf(&b, "Answer: %s\n", strings.TrimSpace(e.Answer))
	} else {
		b.WriteString("Answer: the reply text is withheld by the privacy mode; ask the owner if you need it.\n")
	}
	if e.Kind == rules.StepKindDecision {
		b.WriteString("The step is closed. Carry on with the answer.")
	} else {
		b.WriteString("The step stays open until the owner confirms it is done.")
	}
	return b.String()
}

// RelayDeps injects every side effect so the flow is testable.
type RelayDeps struct {
	Now            func() time.Time
	ProcessMatches func(int, string) bool
	Lanes          func() chatlanes.Snapshot
	Stage          func(announce.Record) error
	Routed         func(id string) bool // the app consumed the note
	Staged         func(id string) bool // the note is still waiting in the mailbox
	Unstage        func(id string)
	NewID          func() string
}

// RelayResult is one entry's outcome of a run.
type RelayResult struct {
	Status string
	Error  string
}

// RunRelayEntry advances one entry by at most one send (with one retry when the
// send fails). It mutates e; the caller persists it.
func RunRelayEntry(d RelayDeps, e *RelayEntry) RelayResult {
	now := d.Now().UTC()
	if e.DeliveredAt != "" {
		return RelayResult{Status: RelayDelivered}
	}
	if e.AnnounceID != "" {
		switch {
		case d.Routed(e.AnnounceID):
			e.DeliveredAt, e.LastError = now.Format(time.RFC3339), ""
			return RelayResult{Status: RelayDelivered}
		case d.Staged(e.AnnounceID):
			if at, err := time.Parse(time.RFC3339, e.StagedAt); err == nil && now.Sub(at) < StagedStaleAfter {
				return RelayResult{Status: RelayStaged}
			}
			d.Unstage(e.AnnounceID)
			e.LastError = "the staged note was not picked up in time; sent again"
			e.AnnounceID, e.StagedAt = "", ""
		default:
			e.AnnounceID, e.StagedAt = "", "" // vanished without a receipt: send again
		}
	}
	if e.Attempts >= MaxRelayAttempts {
		return RelayResult{Status: RelayGaveUp, Error: e.LastError}
	}
	var lastErr error
	for try := 0; try < 2 && e.Attempts < MaxRelayAttempts; try++ {
		e.Attempts++
		e.LastAttemptAt = now.Format(time.RFC3339)
		// Re-resolve before EACH send.
		addr, project, err := ResolveLane(e.Lane, e.SessionID, d.Lanes(), d.ProcessMatches)
		if err == nil {
			if project == "" {
				project = e.Project
			}
			rec := announce.Record{ID: d.NewID(), Project: project, Message: RelayMessage(*e), CreatedAt: now, To: addr}
			if err = d.Stage(rec); err == nil {
				e.SentTo = addr
				e.AnnounceID, e.StagedAt, e.LastError = rec.ID, now.Format(time.RFC3339), ""
				return RelayResult{Status: RelayStaged}
			}
		}
		lastErr = err
		e.LastError = err.Error()
	}
	if lastErr == nil {
		lastErr = errors.New("no attempt left")
	}
	return RelayResult{Status: RelayFailed, Error: lastErr.Error()}
}

// UndeliveredAnswered lists answered steps whose relay has not been delivered
// within grace of the answer (the data behind trigger T11), in step-id order.
func UndeliveredAnswered(f AnswersFile, now time.Time, grace time.Duration) []rules.AdmAnsweredStep {
	var out []rules.AdmAnsweredStep
	for id, e := range f.Answers {
		r := e.Relay
		if r == nil || r.DeliveredAt != "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, r.AnsweredAt)
		if err != nil || now.Sub(at) < grace {
			continue
		}
		out = append(out, rules.AdmAnsweredStep{Project: r.Project, StepID: id, Title: r.Title, Lane: r.Lane, AnsweredAt: at})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StepID < out[j].StepID })
	return out
}

// MarkHandled settles an undelivered relay out of band. It returns the step id
// and the updated record, or an error when no step matches id (a step id or a
// task id) or the step was never answered. It is idempotent: handling a
// handled relay keeps the first record.
func MarkHandled(id, by, note string, now time.Time) (string, RelayEntry, error) {
	var stepID string
	var out RelayEntry
	var found, answered bool
	var reason string
	err := MutateAnswers(func(f *AnswersFile) bool {
		for k, e := range f.Answers {
			if k != id && !strings.HasSuffix(k, ":"+id) {
				continue
			}
			found = true
			reason = e.Note
			if reason == "" {
				reason = "not_answered"
				if e.Answered && e.Relay == nil {
					reason = "answered_without_relay"
				}
			}
			if !e.Answered || e.Relay == nil {
				continue
			}
			answered = true
			stepID = k
			if e.Relay.HandledAt == "" {
				e.Relay.HandledBy, e.Relay.HandledAt, e.Relay.HandledNote = by, now.UTC().Format(time.RFC3339), note
				if e.Relay.DeliveredAt == "" {
					e.Relay.DeliveredAt = e.Relay.HandledAt
				}
				f.Answers[k] = e
			}
			out = *e.Relay
			return true
		}
		return false
	})
	switch {
	case err != nil:
		return "", RelayEntry{}, err
	case found && !answered:
		return "", RelayEntry{}, fmt.Errorf("owner step %q has no answered Admiral relay (answer status: %s); no relay to settle", id, reason)
	case !found:
		return "", RelayEntry{}, fmt.Errorf("owner step %q was never answered through the Admiral, so there is no relay to settle", id)
	}
	return stepID, out, nil
}
