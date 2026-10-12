package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/relationshipfeedback"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
)

func writeDeliveredBridgeManifest(t *testing.T, owner string, delivered bool) {
	t.Helper()
	m := contextmanifest.New(owner, "provider-session", 1, "codex", "gpt", "high", "Commandem", "work", 128)
	m.Transition = &contextmanifest.TransitionRef{TransitionID: "transition:test", PlanRevision: "sha256:plan",
		PreviewRevision: "sha256:preview", PayloadRevision: "sha256:payload", MatrixRevision: "sha256:matrix"}
	state := "selected"
	if delivered {
		state = "delivered"
	}
	entry := contextmanifest.IdentityEntry(state, "session", "candidate:test", "sha256:source",
		"Commandem", "work", "allowed", "matrix", "", 42, nil, nil)
	entry.Provider = "claude"
	m.Entries = append(m.Entries, entry)
	if _, err := contextmanifest.Write(m); err != nil {
		t.Fatal(err)
	}
}

func TestTransitionFeedbackRecordsOnlyDeliveredBridgeOutcome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	writeDeliveredBridgeManifest(t, "run-delivered", true)

	code, output := execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-delivered", "--manifest-turn", "1", "--rating", "useful")
	if code != 0 {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var result struct {
		Recorded             bool                    `json:"recorded"`
		Feedback             bridgefeedback.Feedback `json:"feedback"`
		Summary              bridgefeedback.Summary  `json:"summary"`
		RelationshipTraining string                  `json:"relationship_training"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode: %v output=%s", err, output)
	}
	if !result.Recorded || result.Feedback.Outcome != bridgefeedback.Useful || result.Summary.Ratings != 1 ||
		result.RelationshipTraining != "separate" {
		t.Fatalf("result=%+v", result)
	}
	if _, err := os.Stat(filepath.Join(home, "support", "matrix_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("bridge outcome touched relationship ledger: %v", err)
	}
	ledger, err := os.ReadFile(filepath.Join(home, "support", "matrix_bridge_feedback.jsonl"))
	if err != nil || strings.Contains(string(ledger), "related") || strings.Contains(string(ledger), "content") {
		t.Fatalf("bridge ledger=%q err=%v", ledger, err)
	}

	code, output = execVerb(t, "transition", "feedback-status", "--json")
	var status struct {
		Summary              bridgefeedback.Summary `json:"summary"`
		RelationshipTraining string                 `json:"relationship_training"`
	}
	if err := json.Unmarshal([]byte(output), &status); code != 0 || err != nil || status.Summary.Useful != 1 || status.RelationshipTraining != "separate" {
		t.Fatalf("status code=%d output=%s", code, output)
	}
}

func TestTransitionFeedbackRejectsPreviewDismissalAndRelationshipVocabulary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	writeDeliveredBridgeManifest(t, "run-preview", false)

	code, output := execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-preview", "--manifest-turn", "1", "--rating", "distracting")
	if code != 1 || !strings.Contains(output, "feedback_not_delivered") {
		t.Fatalf("preview code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-preview", "--manifest-turn", "1", "--rating", "unrelated")
	if code != 2 || !strings.Contains(output, "invalid_feedback_rating") {
		t.Fatalf("relationship vocabulary code=%d output=%s", code, output)
	}
	if _, err := os.Stat(filepath.Join(home, "support", "matrix_bridge_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("rejected feedback wrote a ledger: %v", err)
	}
}

func TestTransitionFeedbackRecordsRelationshipIndependentlyOfBridgeOutcome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	writeDeliveredBridgeManifest(t, "run-relationship", true)

	// Record ONLY a relationship judgment, no --rating at all.
	code, output := execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-relationship", "--manifest-turn", "1", "--relationship", "related")
	if code != 0 {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var result struct {
		Recorded             bool                          `json:"recorded"`
		Feedback             *bridgefeedback.Feedback      `json:"feedback"`
		Summary              *bridgefeedback.Summary       `json:"summary"`
		RelationshipFeedback relationshipfeedback.Feedback `json:"relationship_feedback"`
		RelationshipSummary  relationshipfeedback.Summary  `json:"relationship_summary"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode: %v output=%s", err, output)
	}
	if !result.Recorded || result.Feedback != nil || result.Summary != nil {
		t.Fatalf("bridge-outcome fields must be absent when only --relationship is given: %+v", result)
	}
	if result.RelationshipFeedback.Outcome != relationshipfeedback.Related || result.RelationshipSummary.Ratings != 1 {
		t.Fatalf("result=%+v", result)
	}
	if _, err := os.Stat(filepath.Join(home, "support", "matrix_bridge_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("relationship-only feedback touched the bridge outcome ledger: %v", err)
	}
	relLedger, err := os.ReadFile(filepath.Join(home, "support", "matrix_relationship_feedback.jsonl"))
	if err != nil || strings.Contains(string(relLedger), "useful") || strings.Contains(string(relLedger), "content") {
		t.Fatalf("relationship ledger=%q err=%v", relLedger, err)
	}

	// Now record BOTH in one call for a second, independent manifest.
	writeDeliveredBridgeManifest(t, "run-both", true)
	code, output = execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-both", "--manifest-turn", "1", "--rating", "distracting", "--relationship", "unrelated")
	if code != 0 {
		t.Fatalf("both code=%d output=%s", code, output)
	}
	var both struct {
		Feedback             bridgefeedback.Feedback       `json:"feedback"`
		RelationshipFeedback relationshipfeedback.Feedback `json:"relationship_feedback"`
	}
	if err := json.Unmarshal([]byte(output), &both); err != nil {
		t.Fatalf("decode both: %v output=%s", err, output)
	}
	if both.Feedback.Outcome != bridgefeedback.Distracting || both.RelationshipFeedback.Outcome != relationshipfeedback.Unrelated {
		t.Fatalf("both=%+v", both)
	}

	// Rejects: bridge-outcome vocabulary is not valid for --relationship, and
	// the relationship vocabulary is not valid for --rating (already covered
	// above); giving neither flag is rejected too.
	code, output = execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-both", "--manifest-turn", "1", "--relationship", "useful")
	if code != 2 || !strings.Contains(output, "invalid_feedback_relationship") {
		t.Fatalf("bridge vocabulary in --relationship code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-both", "--manifest-turn", "1")
	if code != 2 || !strings.Contains(output, "invalid_feedback_request") {
		t.Fatalf("neither flag code=%d output=%s", code, output)
	}
}

func TestTransitionFeedbackStatusJoinsAllThreeCountersWithoutConflatingThem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	writeDeliveredBridgeManifest(t, "run-status-a", true)
	writeDeliveredBridgeManifest(t, "run-status-b", true)

	if code, output := execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-status-a", "--manifest-turn", "1", "--rating", "useful"); code != 0 {
		t.Fatalf("seed bridge rating code=%d output=%s", code, output)
	}
	if code, output := execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-status-b", "--manifest-turn", "1", "--relationship", "related"); code != 0 {
		t.Fatalf("seed relationship rating code=%d output=%s", code, output)
	}

	code, output := execVerb(t, "transition", "feedback-status", "--json")
	if code != 0 {
		t.Fatalf("status code=%d output=%s", code, output)
	}
	var status struct {
		Summary                 bridgefeedback.Summary            `json:"summary"`
		RelationshipTraining    string                            `json:"relationship_training"`
		RelationshipSummary     relationshipfeedback.Summary      `json:"relationship_summary"`
		RelationshipLabelCorpus sessiongraph.TrainingCorpusStatus `json:"relationship_label_corpus"`
	}
	if err := json.Unmarshal([]byte(output), &status); err != nil {
		t.Fatalf("decode: %v output=%s", err, output)
	}
	if status.Summary.Ratings != 1 || status.Summary.Useful != 1 {
		t.Fatalf("bridge outcome summary wrong: %+v", status.Summary)
	}
	if status.RelationshipSummary.Ratings != 1 || status.RelationshipSummary.Related != 1 {
		t.Fatalf("relationship summary wrong: %+v", status.RelationshipSummary)
	}
	if status.RelationshipTraining != "separate" {
		t.Fatalf("relationship_training marker changed: %q", status.RelationshipTraining)
	}
	// Mission 592's training corpus is untouched by either bridge signal:
	// neither transition_feedback call ever writes matrix_feedback.jsonl.
	if status.RelationshipLabelCorpus.Labels != 0 {
		t.Fatalf("bridge/relationship feedback leaked into the Mission 592 training corpus: %+v", status.RelationshipLabelCorpus)
	}
	if _, err := os.Stat(filepath.Join(home, "support", "matrix_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("Mission 592 training corpus file was created by bridge/relationship feedback: %v", err)
	}
}

// TestTransitionFeedbackMatrixInteractionEventIsContentFree is the dedicated
// privacy test for this CLI surface: both feedback signals carry a manifest
// entry whose content contains an obvious secret-shaped string, and after
// recording BOTH signals, neither the bridgefeedback/relationshipfeedback
// ledgers nor the generic interaction_go.jsonl journal may contain it -- only
// ids, enums, and timestamps may appear in any of the three files.
func TestTransitionFeedbackMatrixInteractionEventIsContentFree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	supportDir := filepath.Join(home, "support")
	t.Setenv("COMMANDEM_HOME", supportDir)
	secret := "sk-live-super-secret-transcript-fragment-0123456789"

	m := contextmanifest.New("run-privacy", "session-privacy", 1, "claude", "opus", "high", "Commandem", "work", 128)
	m.Transition = &contextmanifest.TransitionRef{TransitionID: "transition:privacy", PlanRevision: "sha256:plan",
		PreviewRevision: "sha256:preview", PayloadRevision: "sha256:payload", MatrixRevision: "sha256:matrix"}
	entry := contextmanifest.TextEntry("delivered", "session", "candidate:privacy", secret, "Commandem", "work", "matrix", nil)
	m.Entries = append(m.Entries, entry)
	if _, err := contextmanifest.Write(m); err != nil {
		t.Fatal(err)
	}

	code, output := execVerb(t, "transition", "feedback", "--json",
		"--manifest-owner", "run-privacy", "--manifest-turn", "1", "--rating", "useful", "--relationship", "related")
	if code != 0 {
		t.Fatalf("code=%d output=%s", code, output)
	}
	if strings.Contains(output, secret) {
		t.Fatalf("CLI stdout leaked manifest content: %s", output)
	}

	journalPath := support.Path("interaction_go.jsonl")
	for _, path := range []string{
		filepath.Join(supportDir, "matrix_bridge_feedback.jsonl"),
		filepath.Join(supportDir, "matrix_relationship_feedback.jsonl"),
		journalPath,
	} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if strings.Contains(string(b), secret) || strings.Contains(string(b), "transcript-fragment") {
			t.Fatalf("%s leaked manifest content: %q", path, b)
		}
	}
	events, stats := interactionevents.Read(journalPath)
	if stats.Invalid != 0 || len(events) != 2 {
		t.Fatalf("expected 2 matrix events, got %d (stats=%+v)", len(events), stats)
	}
	byStage := map[string]interactionevents.Event{}
	for _, event := range events {
		if event.Family != "matrix" {
			t.Fatalf("unexpected family on a transition-feedback event: %+v", event)
		}
		byStage[event.Stage] = event
	}
	if byStage["bridge_outcome_rated"].Outcome != "useful" || byStage["relationship_rated"].Outcome != "related" {
		t.Fatalf("matrix events=%+v", byStage)
	}
}
