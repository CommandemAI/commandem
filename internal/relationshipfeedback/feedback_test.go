package relationshipfeedback

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
)

func deliveredManifest() contextmanifest.Manifest {
	m := contextmanifest.New("run-1", "session-1", 2, "codex", "gpt", "high", "Commandem", "work", 100)
	m.CapturedAt = time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	m.Transition = &contextmanifest.TransitionRef{TransitionID: "transition:1", PlanRevision: "sha256:plan",
		PreviewRevision: "sha256:preview", PayloadRevision: "sha256:payload", MatrixRevision: "sha256:matrix"}
	entry := contextmanifest.TextEntry("delivered", "session", "candidate:one", "private transcript text",
		"Commandem", "work", "matrix", nil)
	m.Entries = append(m.Entries, entry)
	return m
}

func TestFromManifestRequiresDeliveredBridgeAndBindsNoContent(t *testing.T) {
	m := deliveredManifest()
	feedback, err := FromManifest(m, "candidate:one", Related, time.Date(2026, 9, 27, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(feedback)
	if feedback.Outcome != Related || feedback.ManifestRevision == "" || feedback.ID == "" ||
		strings.Contains(string(b), "private transcript text") || strings.Contains(string(b), "useful") {
		t.Fatalf("feedback = %s", b)
	}

	m.Entries[0].State = "selected"
	if _, err := FromManifest(m, "", Unrelated, time.Time{}); err == nil {
		t.Fatal("prospective review was accepted as delivered feedback")
	}
	m = deliveredManifest()
	if _, err := FromManifest(m, "candidate:missing", Unsure, time.Time{}); err == nil {
		t.Fatal("undelivered candidate was accepted")
	}
}

func TestParseOutcomeRejectsBridgeOutcomeVocabulary(t *testing.T) {
	for _, value := range []string{"useful", "distracting", "stale", "dismissed", "", "bad"} {
		if _, err := ParseOutcome(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestRecordKeepsRelationshipJudgmentsSeparateAndLatestWins(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	m := deliveredManifest()
	first, err := FromManifest(m, "", Related, time.Date(2026, 9, 27, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := Record(first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.Outcome = Unrelated
	second.CreatedAt = second.CreatedAt.Add(time.Minute)
	if err := Record(second); err != nil {
		t.Fatal(err)
	}
	ratings, events, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if events != 2 || len(ratings) != 1 || ratings[0].Outcome != Unrelated {
		t.Fatalf("events=%d ratings=%+v", events, ratings)
	}
	summary, err := Inspect()
	if err != nil || summary.Events != 2 || summary.Ratings != 1 || summary.Unrelated != 1 || summary.Related != 0 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	info, err := os.Stat(path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("ledger mode=%v err=%v", info, err)
	}
	b, err := os.ReadFile(path())
	if err != nil || strings.Contains(string(b), "private transcript text") || strings.Contains(string(b), "useful") {
		t.Fatalf("ledger=%q err=%v", b, err)
	}
}

func TestLatestRatingIsScopedToExactDeliveredManifest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	persisted := func(manifest contextmanifest.Manifest) contextmanifest.Manifest {
		t.Helper()
		if _, err := contextmanifest.Write(manifest); err != nil {
			t.Fatal(err)
		}
		loaded, _, err := contextmanifest.Read(manifest.RunID, manifest.TurnSeq)
		if err != nil {
			t.Fatal(err)
		}
		return loaded
	}
	firstManifest := deliveredManifest()
	firstManifest.TurnID = "turn:first"
	firstManifest = persisted(firstManifest)
	first, err := FromManifest(firstManifest, "", Related, firstManifest.CapturedAt.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	secondManifest := deliveredManifest()
	secondManifest.RunID = "run-2"
	secondManifest.SessionID = "session-2"
	secondManifest.TurnSeq = 3
	secondManifest.TurnID = "turn:second"
	secondManifest = persisted(secondManifest)
	second, err := FromManifest(secondManifest, "", Unrelated, first.CreatedAt.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first.ManifestRevision == second.ManifestRevision || first.ID == second.ID {
		t.Fatal("independent delivered requests must have distinct evidence identities")
	}
	for _, feedback := range []Feedback{first, second} {
		if err := Record(feedback); err != nil {
			t.Fatal(err)
		}
	}
	reRating := first
	reRating.Outcome = Unsure
	reRating.CreatedAt = second.CreatedAt.Add(time.Minute)
	if err := Record(reRating); err != nil {
		t.Fatal(err)
	}
	ratings, events, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if events != 3 || len(ratings) != 2 {
		t.Fatalf("independent deliveries collapsed: events=%d ratings=%+v", events, ratings)
	}
	byManifest := map[string]Feedback{}
	for _, rating := range ratings {
		byManifest[rating.ManifestRevision] = rating
	}
	if byManifest[first.ManifestRevision].Outcome != Unsure || byManifest[second.ManifestRevision].Outcome != Unrelated {
		t.Fatalf("late re-rating crossed the request boundary: %+v", ratings)
	}
}

func TestCandidateRatingsRemainSeparateFromWholeBridgeAndOtherCandidates(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	manifest := deliveredManifest()
	manifest.Entries = append(manifest.Entries, contextmanifest.TextEntry("delivered", "session",
		"candidate:two", "another private transcript", "Commandem", "work", "matrix", nil))
	for index, candidate := range []string{"", "candidate:one", "candidate:two", "candidate:one"} {
		outcome := Related
		if index == 3 {
			outcome = Unrelated
		}
		feedback, err := FromManifest(manifest, candidate, outcome, manifest.CapturedAt.Add(time.Duration(index+1)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if err := Record(feedback); err != nil {
			t.Fatal(err)
		}
	}
	ratings, events, err := Load()
	if err != nil || events != 4 || len(ratings) != 3 {
		t.Fatalf("events=%d ratings=%+v err=%v", events, ratings, err)
	}
	byCandidate := map[string]Outcome{}
	for _, rating := range ratings {
		byCandidate[rating.CandidateID] = rating.Outcome
	}
	if byCandidate[""] != Related || byCandidate["candidate:one"] != Unrelated || byCandidate["candidate:two"] != Related {
		t.Fatalf("candidate re-rating crossed scope: %+v", ratings)
	}
}

// TestLedgerIsPhysicallySeparateFromBridgeOutcomeAndTrainingLedgers is the
// privacy/conflation guard: recording a relationship judgment must never
// touch bridgefeedback's matrix_bridge_feedback.jsonl or sessiongraph's
// matrix_feedback.jsonl (Mission 592's training corpus), and the reverse.
func TestLedgerIsPhysicallySeparateFromBridgeOutcomeAndTrainingLedgers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	m := deliveredManifest()
	feedback, err := FromManifest(m, "", Related, m.CapturedAt.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := Record(feedback); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "matrix_relationship_feedback.jsonl")); err != nil {
		t.Fatalf("expected relationship ledger at its own path: %v", err)
	}
	for _, foreign := range []string{"matrix_bridge_feedback.jsonl", "matrix_feedback.jsonl"} {
		if _, err := os.Stat(filepath.Join(home, foreign)); !os.IsNotExist(err) {
			t.Fatalf("relationship feedback touched %s: %v", foreign, err)
		}
	}
}

// TestNoFreeTextEverLeavesManifestContent is the dedicated privacy proof:
// every exported field of a recorded relationship judgment is an id, enum,
// or timestamp; manifest text content never survives into the ledger bytes
// under any outcome or candidate scoping.
func TestNoFreeTextEverLeavesManifestContent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	secret := "sk-live-should-never-be-stored-anywhere " + strings.Repeat("x", 64)
	manifest := contextmanifest.New("run-secret", "session-secret", 1, "claude", "opus", "high", "Commandem", "work", 100)
	manifest.CapturedAt = time.Now().UTC()
	manifest.Transition = &contextmanifest.TransitionRef{TransitionID: "transition:secret", PlanRevision: "sha256:plan",
		PreviewRevision: "sha256:preview", PayloadRevision: "sha256:payload", MatrixRevision: "sha256:matrix"}
	entry := contextmanifest.TextEntry("delivered", "session", "candidate:secret", secret, "Commandem", "work", "matrix", nil)
	manifest.Entries = append(manifest.Entries, entry)

	for _, outcome := range []Outcome{Related, Unrelated, Unsure} {
		feedback, err := FromManifest(manifest, "", outcome, manifest.CapturedAt.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(feedback)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "sk-live") || strings.Contains(string(b), "should-never-be-stored") {
			t.Fatalf("feedback struct leaked manifest content: %s", b)
		}
		if err := Record(feedback); err != nil {
			t.Fatal(err)
		}
	}
	ledgerBytes, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ledgerBytes), "sk-live") || strings.Contains(string(ledgerBytes), "should-never-be-stored") {
		t.Fatalf("ledger on disk leaked manifest content: %q", ledgerBytes)
	}
	// Only the fixed, known-closed field set may appear as JSON keys.
	var decoded []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(ledgerBytes)), "\n") {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		decoded = append(decoded, row)
	}
	allowed := map[string]bool{
		"schema_version": true, "id": true, "transition_id": true, "plan_revision": true,
		"preview_revision": true, "payload_revision": true, "matrix_revision": true,
		"manifest_revision": true, "run_id": true, "session_id": true, "turn_seq": true,
		"project": true, "provider": true, "account": true, "candidate_id": true,
		"outcome": true, "created_at": true,
	}
	for _, row := range decoded {
		for key := range row {
			if !allowed[key] {
				t.Fatalf("unexpected ledger field %q (not in the content-free allowlist): %v", key, row)
			}
		}
	}
}
