// Package bridgefeedback records explicit outcome ratings for Matrix context
// that Commandem can prove crossed a provider request boundary. It is
// deliberately separate from sessiongraph's related/unrelated training labels:
// a bridge can be distracting even when its source sessions are related, and a
// useful bridge is not ground-truth relationship evidence.
package bridgefeedback

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	Useful      Outcome = "useful"
	Distracting Outcome = "distracting"
	Stale       Outcome = "stale"
)

func ParseOutcome(value string) (Outcome, error) {
	outcome := Outcome(strings.ToLower(strings.TrimSpace(value)))
	switch outcome {
	case Useful, Distracting, Stale:
		return outcome, nil
	default:
		return "", errors.New("bridge feedback rating must be useful, distracting, or stale")
	}
}

// Feedback contains only content-free evidence. CandidateID is optional: an
// empty value rates the delivered bridge as a whole, while a populated value
// rates one exact delivered Matrix entry.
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
	Useful      int            `json:"useful"`
	Distracting int            `json:"distracting"`
	Stale       int            `json:"stale"`
	ByOutcome   map[string]int `json:"by_outcome"`
}

func path() string { return support.Path("matrix_bridge_feedback.jsonl") }

// FromManifest validates that a bridge was actually delivered. A reviewed
// preview has selected/considered entries and no runtime identity; it cannot
// produce feedback. This prevents dismissal or review-time removal from being
// misread as a negative outcome.
func FromManifest(manifest contextmanifest.Manifest, candidateID string, outcome Outcome, now time.Time) (Feedback, error) {
	normalizedOutcome, err := ParseOutcome(string(outcome))
	if err != nil {
		return Feedback{}, err
	}
	outcome = normalizedOutcome
	if manifest.SchemaVersion != contextmanifest.SchemaVersion || manifest.Transition == nil {
		return Feedback{}, errors.New("bridge feedback needs a delivered transition context manifest")
	}
	transition := manifest.Transition
	if transition.TransitionID == "" || transition.PlanRevision == "" || transition.PreviewRevision == "" ||
		transition.PayloadRevision == "" || transition.MatrixRevision == "" {
		return Feedback{}, errors.New("bridge feedback needs complete transition revisions")
	}
	if manifest.CapturedAt.IsZero() || manifest.TurnSeq < 1 || (manifest.RunID == "" && manifest.SessionID == "") {
		return Feedback{}, errors.New("bridge feedback needs request-boundary runtime identity")
	}
	delivered := false
	candidateDelivered := candidateID == ""
	for _, entry := range manifest.Entries {
		if entry.State != "delivered" || entry.Precedence != "matrix" {
			continue
		}
		delivered = true
		if entry.Identity == candidateID {
			candidateDelivered = true
		}
	}
	if !delivered {
		return Feedback{}, errors.New("bridge feedback needs at least one delivered Matrix entry")
	}
	if !candidateDelivered {
		return Feedback{}, errors.New("candidate was not delivered in the referenced bridge")
	}
	manifestRevision, err := revision(manifest)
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
		return errors.New("bridge feedback support directory unavailable")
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

// Load returns the effective latest rating per delivered manifest/candidate and the
// total valid append-only event count. Malformed/torn lines are ignored; they
// can never become a rating or a relationship label.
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
		string(Useful): 0, string(Distracting): 0, string(Stale): 0,
	}}
	transitions := map[string]bool{}
	for _, rating := range ratings {
		transitions[rating.TransitionID] = true
		summary.ByOutcome[string(rating.Outcome)]++
		switch rating.Outcome {
		case Useful:
			summary.Useful++
		case Distracting:
			summary.Distracting++
		case Stale:
			summary.Stale++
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
		return errors.New("bridge feedback is missing required provenance")
	}
	normalized, err := ParseOutcome(string(feedback.Outcome))
	if err != nil {
		return err
	}
	if normalized != feedback.Outcome {
		return errors.New("bridge feedback outcome is not canonical")
	}
	if feedback.ID != feedbackID(feedback) {
		return errors.New("bridge feedback identity does not match its provenance")
	}
	return nil
}

func revision(manifest contextmanifest.Manifest) (string, error) {
	b, err := json.Marshal(manifest)
	if err != nil {
		return "", fmt.Errorf("encode context manifest: %w", err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func feedbackID(feedback Feedback) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{feedback.TransitionID, feedback.PayloadRevision,
		feedback.ManifestRevision, feedback.CandidateID}, "\x00")))
	return "bridge-feedback:" + hex.EncodeToString(sum[:8])
}

func ratingKey(feedback Feedback) string {
	// A reviewed transition can be delivered under different runtime owners.
	// Equal bridge bytes do not make those requests the same observation. Keep
	// re-ratings local to the exact manifest already bound by feedbackID.
	return feedback.TransitionID + "\x00" + feedback.PayloadRevision + "\x00" + feedback.ManifestRevision + "\x00" + feedback.CandidateID
}
