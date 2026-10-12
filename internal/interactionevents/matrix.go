package interactionevents

import (
	"errors"
	"fmt"
	"time"
)

// The "matrix" family is a lightweight, content-free funnel signal for
// Mission 600's two independent Matrix bridge feedback questions:
//
//   - bridge_outcome_rated: was the delivered CONTENT useful (useful /
//     distracting / stale)? Authoritative evidence lives in
//     internal/bridgefeedback's matrix_bridge_feedback.jsonl.
//   - relationship_rated: was the inferred RELATIONSHIP correct (related /
//     unrelated / unsure)? Authoritative evidence lives in
//     internal/relationshipfeedback's matrix_relationship_feedback.jsonl.
//
// These events exist only so `commandem metrics`/`replay` can show coverage
// for both signals without parsing either dedicated ledger, and so the two
// stay visibly distinct funnels here too -- one Event never carries both an
// outcome that could be read as a bridge rating and one that could be read
// as a relationship judgment. Mission 592's relationship-LABEL training
// corpus (sessiongraph's matrix_feedback.jsonl) is a third, independently
// sampled surface and is never represented in this family.
var (
	MatrixStages                 = []string{"bridge_outcome_rated", "relationship_rated"}
	matrixStageSet               = stringSet(MatrixStages)
	matrixBridgeOutcomeSet       = stringSet([]string{"useful", "distracting", "stale"})
	matrixRelationshipOutcomeSet = stringSet([]string{"related", "unrelated", "unsure"})
)

func validateMatrixEvent(event Event) error {
	if !matrixStageSet[event.Stage] {
		return fmt.Errorf("unknown matrix stage %q", event.Stage)
	}
	if event.TransitionID == "" {
		return errors.New("matrix event requires transition_id")
	}
	switch event.Stage {
	case "bridge_outcome_rated":
		if !matrixBridgeOutcomeSet[event.Outcome] {
			return errors.New("bridge_outcome_rated requires outcome useful, distracting, or stale")
		}
	case "relationship_rated":
		if !matrixRelationshipOutcomeSet[event.Outcome] {
			return errors.New("relationship_rated requires outcome related, unrelated, or unsure")
		}
	}
	return nil
}

// MatrixFeedbackEnvelope is the content-free identity shared by both of
// Mission 600's bridge feedback signals. It deliberately carries no
// candidate identity or free text: the dedicated ledgers already bind a
// rating to its exact delivered manifest/candidate, so this envelope only
// needs enough identity for funnel coverage and metrics.
type MatrixFeedbackEnvelope struct {
	TransitionID string
	RunID        string
	SessionID    string
	ProjectID    string
	Provider     string
	Account      string
	Producer     string
}

// MatrixFeedbackEvent validates and projects one rating into the shared
// content-free interaction journal schema.
func MatrixFeedbackEvent(envelope MatrixFeedbackEnvelope, stage, outcome string, observedAt time.Time) (Event, error) {
	if envelope.TransitionID == "" || envelope.Producer == "" {
		return Event{}, errors.New("matrix feedback event requires transition_id and producer")
	}
	accountID, accountKind := "", ""
	if envelope.Account != "" {
		var err error
		accountID, err = PseudonymizeAccount(envelope.Account)
		if err != nil {
			return Event{}, fmt.Errorf("pseudonymize matrix feedback account: %w", err)
		}
		accountKind = "hmac-sha256-v1"
	}
	event := Event{
		SchemaVersion: SchemaVersion, ID: NewID(), Family: "matrix", Stage: stage, Outcome: outcome,
		ObservedAt: observedAt, RunID: envelope.RunID, SessionID: envelope.SessionID,
		ProjectID: envelope.ProjectID, TransitionID: envelope.TransitionID, Provider: envelope.Provider,
		AccountID: accountID, AccountIDKind: accountKind, Producer: envelope.Producer, Redaction: "content-free",
	}
	if err := validateMatrixEvent(event); err != nil {
		return Event{}, err
	}
	if err := event.Validate(); err != nil {
		return Event{}, err
	}
	return event, nil
}

// AppendMatrixFeedback is the shared producer seam for both signals. It is
// best-effort at call sites, exactly like RecordGoNotification: a failure to
// append the lightweight coverage event never blocks or invalidates the
// authoritative ledger write that already happened.
func AppendMatrixFeedback(journal Journal, envelope MatrixFeedbackEnvelope, stage, outcome string, observedAt time.Time) (bool, error) {
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	event, err := MatrixFeedbackEvent(envelope, stage, outcome, observedAt)
	if err != nil {
		return false, err
	}
	return journal.Append(event, false)
}

type MatrixMetrics struct {
	BridgeOutcomeRatings  int            `json:"bridge_outcome_ratings"`
	BridgeUseful          int            `json:"bridge_useful"`
	BridgeDistracting     int            `json:"bridge_distracting"`
	BridgeStale           int            `json:"bridge_stale"`
	RelationshipRatings   int            `json:"relationship_ratings"`
	RelationshipRelated   int            `json:"relationship_related"`
	RelationshipUnrelated int            `json:"relationship_unrelated"`
	RelationshipUnsure    int            `json:"relationship_unsure"`
	Transitions           int            `json:"transitions"`
	ByOutcome             map[string]int `json:"by_outcome"`
}

func buildMatrixMetrics(events []Event) *MatrixMetrics {
	if len(events) == 0 {
		return nil
	}
	metrics := &MatrixMetrics{ByOutcome: map[string]int{}}
	transitions := map[string]bool{}
	seen := map[string]bool{}
	for _, event := range events {
		if seen[event.Key()] {
			continue
		}
		seen[event.Key()] = true
		if event.TransitionID != "" {
			transitions[event.TransitionID] = true
		}
		metrics.ByOutcome[event.Outcome]++
		switch event.Stage {
		case "bridge_outcome_rated":
			metrics.BridgeOutcomeRatings++
			switch event.Outcome {
			case "useful":
				metrics.BridgeUseful++
			case "distracting":
				metrics.BridgeDistracting++
			case "stale":
				metrics.BridgeStale++
			}
		case "relationship_rated":
			metrics.RelationshipRatings++
			switch event.Outcome {
			case "related":
				metrics.RelationshipRelated++
			case "unrelated":
				metrics.RelationshipUnrelated++
			case "unsure":
				metrics.RelationshipUnsure++
			}
		}
	}
	metrics.Transitions = len(transitions)
	return metrics
}
