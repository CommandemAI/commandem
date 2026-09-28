package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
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
