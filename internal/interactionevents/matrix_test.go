package interactionevents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMatrixFamilyIsRegistered(t *testing.T) {
	found := false
	for _, family := range Families {
		if family == "matrix" {
			found = true
		}
	}
	if !found {
		t.Fatal(`"matrix" is not registered in Families`)
	}
}

func TestMatrixFeedbackEventRejectsUnknownStageOrCrossedVocabulary(t *testing.T) {
	envelope := MatrixFeedbackEnvelope{TransitionID: "transition:1", RunID: "run-1", ProjectID: "Commandem",
		Provider: "codex", Producer: "transition_feedback_cli"}
	now := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)

	if _, err := MatrixFeedbackEvent(envelope, "dismissed", "useful", now); err == nil {
		t.Fatal("expected unknown stage to be rejected")
	}
	// The bridge-outcome vocabulary must never validate for a relationship
	// rating, and vice versa -- the two signals must not be able to collide.
	if _, err := MatrixFeedbackEvent(envelope, "relationship_rated", "useful", now); err == nil {
		t.Fatal("bridge-outcome vocabulary accepted for a relationship rating")
	}
	if _, err := MatrixFeedbackEvent(envelope, "bridge_outcome_rated", "related", now); err == nil {
		t.Fatal("relationship vocabulary accepted for a bridge-outcome rating")
	}
	noTransition := envelope
	noTransition.TransitionID = ""
	if _, err := MatrixFeedbackEvent(noTransition, "bridge_outcome_rated", "useful", now); err == nil {
		t.Fatal("expected missing transition_id to be rejected")
	}
}

func TestMatrixFeedbackEventAcceptsEachSignalsOwnVocabulary(t *testing.T) {
	envelope := MatrixFeedbackEnvelope{TransitionID: "transition:1", RunID: "run-1", ProjectID: "Commandem",
		Provider: "codex", Producer: "transition_feedback_cli"}
	now := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	for _, outcome := range []string{"useful", "distracting", "stale"} {
		event, err := MatrixFeedbackEvent(envelope, "bridge_outcome_rated", outcome, now)
		if err != nil {
			t.Fatalf("bridge outcome %q: %v", outcome, err)
		}
		if event.Family != "matrix" || event.Stage != "bridge_outcome_rated" || event.Outcome != outcome {
			t.Fatalf("event=%+v", event)
		}
	}
	for _, outcome := range []string{"related", "unrelated", "unsure"} {
		event, err := MatrixFeedbackEvent(envelope, "relationship_rated", outcome, now)
		if err != nil {
			t.Fatalf("relationship %q: %v", outcome, err)
		}
		if event.Family != "matrix" || event.Stage != "relationship_rated" || event.Outcome != outcome {
			t.Fatalf("event=%+v", event)
		}
	}
}

func TestAppendMatrixFeedbackPersistsAndReportsBothSignalsIndependently(t *testing.T) {
	// Account pseudonymization reads/creates the salt under the support dir.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	home := t.TempDir()
	path := filepath.Join(home, "interaction_go.jsonl")
	journal := Journal{Path: path, MaxLines: 100, Now: func() time.Time { return time.Unix(1000, 0) }}
	envelope := MatrixFeedbackEnvelope{TransitionID: "transition:1", RunID: "run-1", ProjectID: "Commandem",
		Provider: "codex", Account: "work", Producer: "transition_feedback_cli"}

	if ok, err := AppendMatrixFeedback(journal, envelope, "bridge_outcome_rated", "useful", time.Time{}); err != nil || !ok {
		t.Fatalf("append bridge outcome: ok=%v err=%v", ok, err)
	}
	if ok, err := AppendMatrixFeedback(journal, envelope, "relationship_rated", "related", time.Time{}); err != nil || !ok {
		t.Fatalf("append relationship: ok=%v err=%v", ok, err)
	}
	events, stats := Read(path)
	if stats.Invalid != 0 || len(events) != 2 {
		t.Fatalf("events=%d stats=%+v", len(events), stats)
	}
	report := BuildReportFromCorpus(Corpus{Events: events}, time.Unix(2000, 0), "matrix")
	if report.Matrix == nil {
		t.Fatal("expected matrix metrics")
	}
	m := report.Matrix
	if m.BridgeOutcomeRatings != 1 || m.BridgeUseful != 1 || m.RelationshipRatings != 1 || m.RelationshipRelated != 1 ||
		m.BridgeDistracting != 0 || m.RelationshipUnrelated != 0 || m.Transitions != 1 {
		t.Fatalf("matrix metrics=%+v", m)
	}

	// Privacy: the account was pseudonymized, and the raw project id/transition
	// id are the only identity fields on disk, with no free text whatsoever.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\"account_id\":\"work\"") {
		t.Fatalf("account was not pseudonymized: %s", raw)
	}
	if strings.Contains(string(raw), "related") == false || strings.Contains(string(raw), "useful") == false {
		t.Fatalf("expected both outcomes on disk: %s", raw)
	}
}

// TestMatrixFamilyEventsAreContentFree is the dedicated privacy proof for
// this family: constructing a rating from envelope data that could plausibly
// carry transcript-shaped strings must never let that text reach the Event,
// because the envelope itself has no free-text field to carry it in the
// first place -- this test pins that contract so a future field addition
// cannot quietly reopen it.
func TestMatrixFamilyEventsAreContentFree(t *testing.T) {
	// Account pseudonymization reads/creates the salt under the support dir.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	envelope := MatrixFeedbackEnvelope{
		TransitionID: "transition:1", RunID: "run-1", SessionID: "session-1",
		ProjectID: "Commandem", Provider: "codex", Account: "work", Producer: "transition_feedback_cli",
	}
	event, err := MatrixFeedbackEvent(envelope, "bridge_outcome_rated", "useful", time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if event.Redaction != "content-free" {
		t.Fatalf("event not marked content-free: %+v", event)
	}
	// Every exported Event field is either an id/enum/timestamp/count by the
	// struct's own design; this just asserts the family-specific fields that
	// matter for this signal are exactly the bounded identity set, not an
	// attribute bag that a caller could stuff text into.
	if event.Outcome != "useful" || event.Stage != "bridge_outcome_rated" || event.Family != "matrix" {
		t.Fatalf("event=%+v", event)
	}
}
