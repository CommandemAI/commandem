// Package relationshipfeedback records the user's live judgment of whether
// the relationship Matrix inferred to justify one delivered context bridge
// was actually correct ("these sessions/projects are related").
//
// It is deliberately separate from the other two Matrix feedback surfaces:
//
//   - internal/bridgefeedback records whether the delivered CONTENT was
//     useful. A bridge can be distracting even when the underlying
//     relationship was correct, and a useful bridge is not proof the
//     relationship judgment was right either -- the two questions are
//     independent, so they are recorded independently.
//   - internal/sessiongraph's matrix_feedback.jsonl is Mission 592's
//     relationship-LABEL training corpus for the Matrix link model. Those
//     labels come from a deliberately sampled, bounded review queue
//     (BuildLabelQueue) so the GNN promotion gate's 120-label/8-project/
//     3-provider/30-cross-provider thresholds reflect a controlled sample,
//     not whichever bridges happened to fire for one user on one day. This
//     package never imports or writes sessiongraph, so a live bridge
//     judgment can never bias or inflate that gate by construction -- the
//     same discipline bridgefeedback already holds relative to sessiongraph.
//
// This ledger exists so Mission 600 task 600.7's gates can read relationship
// accuracy and content usefulness as two independent signals instead of
// conflating them, per the 600 matrix context router design note (internal).
package relationshipfeedback

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion = 1
	maxEvents     = 5000
)

type Outcome string

const (
	Related   Outcome = "related"
	Unrelated Outcome = "unrelated"
	Unsure    Outcome = "unsure"
)

func ParseOutcome(value string) (Outcome, error) {
	outcome := Outcome(strings.ToLower(strings.TrimSpace(value)))
	switch outcome {
	case Related, Unrelated, Unsure:
		return outcome, nil
	default:
		return "", errors.New("relationship feedback rating must be related, unrelated, or unsure")
	}
}

// Feedback contains only content-free evidence. CandidateID is optional: an
// empty value judges the bridge's relationship as a whole, while a populated
// value judges one exact delivered Matrix entry's inferred relationship.
type Feedback struct {
	SchemaVersion    int       `json:"schema_version"`
	ID               string    `json:"id"`
	TransitionID     string    `json:"transition_id"`
	PlanRevision     string    `json:"plan_revision"`
	PreviewRevision  string    `json:"preview_revision"`
	PayloadRevision  string    `json:"payload_revision"`
	MatrixRevision   string    `json:"matrix_revision"`
	ManifestRevision string    `json:"manifest_revision"`
	RunID            string    `json:"run_id,omitempty"`
	SessionID        string    `json:"session_id,omitempty"`
	TurnSeq          int       `json:"turn_seq"`
	Project          string    `json:"project"`
	Provider         string    `json:"provider"`
	Account          string    `json:"account,omitempty"`
	CandidateID      string    `json:"candidate_id,omitempty"`
	Outcome          Outcome   `json:"outcome"`
	CreatedAt        time.Time `json:"created_at"`
}

type Summary struct {
	Events      int            `json:"events"`
	Ratings     int            `json:"ratings"`
	Transitions int            `json:"transitions"`
	Related     int            `json:"related"`
	Unrelated   int            `json:"unrelated"`
	Unsure      int            `json:"unsure"`
	ByOutcome   map[string]int `json:"by_outcome"`
}

func path() string { return support.Path("matrix_relationship_feedback.jsonl") }

// FromManifest validates that a bridge was actually delivered before any
// relationship judgment can attach to it. A reviewed preview has
// selected/considered entries and no runtime identity; it cannot produce
// feedback, and dismissal is not a judgment.
func FromManifest(manifest contextmanifest.Manifest, candidateID string, outcome Outcome, now time.Time) (Feedback, error) {
	normalizedOutcome, err := ParseOutcome(string(outcome))
	if err != nil {
		return Feedback{}, err
	}
	outcome = normalizedOutcome
	transition, manifestRevision, err := contextmanifest.RequireDeliveredBridge(manifest, candidateID)
	if err != nil {
		return Feedback{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	feedback := Feedback{SchemaVersion: SchemaVersion, TransitionID: transition.TransitionID,
		PlanRevision: transition.PlanRevision, PreviewRevision: transition.PreviewRevision,
		PayloadRevision: transition.PayloadRevision, MatrixRevision: transition.MatrixRevision,
		ManifestRevision: manifestRevision, RunID: manifest.RunID, SessionID: manifest.SessionID,
		TurnSeq: manifest.TurnSeq, Project: manifest.Project, Provider: manifest.Agent,
		Account: manifest.Account, CandidateID: candidateID, Outcome: outcome, CreatedAt: now.UTC()}
	feedback.ID = feedbackID(feedback)
	return feedback, nil
}

func Record(feedback Feedback) error {
	if err := validate(feedback); err != nil {
		return err
	}
	b, err := json.Marshal(feedback)
	if err != nil {
		return err
	}
	ledger := path()
	if ledger == "" {
		return errors.New("relationship feedback support directory unavailable")
	}
	release, err := store.Lock(ledger)
	if err != nil {
		return err
	}
	defer release()
	existing, err := os.ReadFile(ledger)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := append(store.SplitLines(existing), b)
	if len(lines) > maxEvents {
		lines = lines[len(lines)-maxEvents:]
	}
	out := make([]byte, 0, len(existing)+len(b)+1)
	for _, line := range lines {
		out = append(out, line...)
		out = append(out, '\n')
	}
	return store.WriteAtomic(ledger, out, 0o600)
}

// Load returns the effective latest rating per delivered manifest/candidate and
// the total valid append-only event count. Malformed/torn lines are ignored;
// they can never become a rating.
func Load() ([]Feedback, int, error) {
	file, err := os.Open(path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	latest := map[string]Feedback{}
	events := 0
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var feedback Feedback
		if json.Unmarshal(scanner.Bytes(), &feedback) != nil || validate(feedback) != nil {
			continue
		}
		events++
		latest[ratingKey(feedback)] = feedback
	}
	if err := scanner.Err(); err != nil {
		return nil, events, err
	}
	out := make([]Feedback, 0, len(latest))
	for _, feedback := range latest {
		out = append(out, feedback)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, events, nil
}

func Inspect() (Summary, error) {
	ratings, events, err := Load()
	if err != nil {
		return Summary{}, err
	}
	summary := Summary{Events: events, Ratings: len(ratings), ByOutcome: map[string]int{
		string(Related): 0, string(Unrelated): 0, string(Unsure): 0,
	}}
	transitions := map[string]bool{}
	for _, rating := range ratings {
		transitions[rating.TransitionID] = true
		summary.ByOutcome[string(rating.Outcome)]++
		switch rating.Outcome {
		case Related:
			summary.Related++
		case Unrelated:
			summary.Unrelated++
		case Unsure:
			summary.Unsure++
		}
	}
	summary.Transitions = len(transitions)
	return summary, nil
}

func validate(feedback Feedback) error {
	if feedback.SchemaVersion != SchemaVersion || feedback.ID == "" || feedback.TransitionID == "" ||
		feedback.PlanRevision == "" || feedback.PreviewRevision == "" || feedback.PayloadRevision == "" ||
		feedback.MatrixRevision == "" || feedback.ManifestRevision == "" || feedback.TurnSeq < 1 ||
		(feedback.RunID == "" && feedback.SessionID == "") || feedback.Project == "" || feedback.Provider == "" ||
		feedback.CreatedAt.IsZero() {
		return errors.New("relationship feedback is missing required provenance")
	}
	normalized, err := ParseOutcome(string(feedback.Outcome))
	if err != nil {
		return err
	}
	if normalized != feedback.Outcome {
		return errors.New("relationship feedback outcome is not canonical")
	}
	if feedback.ID != feedbackID(feedback) {
		return errors.New("relationship feedback identity does not match its provenance")
	}
	return nil
}

func feedbackID(feedback Feedback) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{feedback.TransitionID, feedback.PayloadRevision,
		feedback.ManifestRevision, feedback.CandidateID}, "\x00")))
	return "relationship-feedback:" + hex.EncodeToString(sum[:8])
}

func ratingKey(feedback Feedback) string {
	// A reviewed transition can be delivered under different runtime owners.
	// Equal bridge bytes do not make those requests the same observation. Keep
	// re-ratings local to the exact manifest already bound by feedbackID.
	return feedback.TransitionID + "\x00" + feedback.PayloadRevision + "\x00" + feedback.ManifestRevision + "\x00" + feedback.CandidateID
}
