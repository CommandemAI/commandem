// Package playbook adjudicates Lookout wakes from an observed snapshot.
package playbook

import (
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/lanelive"
	"github.com/CommandemAI/commandem/internal/rules"
)

type Verdict string

const (
	Escalate   Verdict = "escalate"
	Dismiss    Verdict = "dismiss"
	AutoAction Verdict = "auto_action"
)

// Class is the safety classification of the underlying event. Only a known
// routine event can be dismissed. Its classification comes from source data.
type Class uint8

const (
	Unknown Class = iota
	Routine
	OwnerStep
	Failure
	Security
)

type Decision struct {
	Verdict Verdict
	Rule    string
	Reason  string
}

// Coordinator holds the recorded coordinator session and the activity from a
// fresh lanelive.Observe call for the observed session. WaitingOwner is the
// coordinator's status at observation.
type Coordinator struct {
	Project         string
	SquadronID      string
	RecordedSession string
	ObservedSession string
	Activity        lanelive.Activity
	WaitingOwner    bool
}

// Relay identifies the stored answer by its full step key and original time.
// DeliveredAt comes from a confirmed relay delivery receipt.
type Relay struct {
	Project     string
	StepID      string
	AnsweredAt  time.Time
	DeliveredAt time.Time
}

// Wake identifies a recorded escalation in a previous wake. The delivery
// cursor must cover Seq before this wake counts as acknowledged.
type Wake struct {
	EscalationID string
	Project      string
	Seq          int
	At           time.Time
}

// RepeatWindow bounds how long a prior wake can suppress the same escalation.
// An acknowledgment requires a prior wake, so a recent wake and an advanced
// delivery cursor also bound the age of the acknowledgment.
const RepeatWindow = time.Hour

type Snapshot struct {
	Now             time.Time
	Class           Class
	LaneLiveMinutes int
	RelayGrace      time.Duration // use Admiral's existing owner-step relay grace
	Coordinator     *Coordinator
	Relay           *Relay
	PriorWake       *Wake
	DeliveredSeq    int
}

// Evaluate decides whether an escalation merits a wake.
func Evaluate(e rules.AdmiralEscalation, s Snapshot) Decision {
	fallback := Decision{Verdict: Escalate, Reason: "no safe dismissal matched"}
	source, ok := strings.CutPrefix(e.ID, e.Trigger+":")
	if !ok || source == "" || s.Now.IsZero() || s.Class != Routine {
		return fallback
	}

	switch e.Trigger {
	case "T7":
		c := s.Coordinator
		if c == nil || e.Project == "" || c.Project != e.Project ||
			c.SquadronID == "" || e.SourceRef != "squadron:"+c.SquadronID+"/coordinator" ||
			e.ID != "T7:"+e.SourceRef || c.WaitingOwner ||
			c.RecordedSession == "" || c.ObservedSession != c.RecordedSession || !c.Activity.Verified ||
			c.Activity.LastTurnEnd.IsZero() || c.Activity.LastTurnEnd.After(s.Now) {
			return fallback
		}
		if recent(c.Activity.LastTurnEnd, s.Now, lanelive.Window(s.LaneLiveMinutes)) {
			minutes := int(s.Now.Sub(c.Activity.LastTurnEnd) / time.Minute)
			return Decision{Dismiss, "t7-coordinator-live", fmt.Sprintf("coordinator live, turned %dm ago", minutes)}
		}
	case "T11":
		r := s.Relay
		if r == nil || e.Project == "" || r.Project != e.Project ||
			r.StepID == "" || e.SourceRef != "step:"+r.StepID ||
			e.ID != "T11:"+e.SourceRef || r.AnsweredAt.IsZero() || !r.AnsweredAt.Equal(e.Since) ||
			r.AnsweredAt.After(s.Now) || s.RelayGrace <= 0 ||
			(!r.DeliveredAt.IsZero() && (r.DeliveredAt.Before(r.AnsweredAt) || r.DeliveredAt.After(s.Now))) {
			return fallback
		}
		if recent(r.DeliveredAt, s.Now, s.RelayGrace) {
			return Decision{Dismiss, "t11-relay-settled", "relay already delivered"}
		}
	case "T3", "T5", "T6", "T9":
		if e.Project == "" {
			return fallback
		}
	case "T10":
		// Machine load is not scoped to a project.
	default:
		// Failure triggers and unfamiliar trigger types always escalate.
		return fallback
	}

	w := s.PriorWake
	if w != nil && w.EscalationID == e.ID && w.Project == e.Project &&
		w.Seq > 0 && w.Seq <= s.DeliveredSeq && recent(w.At, s.Now, RepeatWindow) {
		return Decision{Dismiss, "escalation-repeat", fmt.Sprintf("duplicate of wake #%d", w.Seq)}
	}
	return fallback
}

func recent(at, now time.Time, window time.Duration) bool {
	return !at.IsZero() && !at.After(now) && now.Sub(at) <= window
}
