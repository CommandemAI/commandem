package bridgefeedback

import (
	"encoding/json"
	"os"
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
	feedback, err := FromManifest(m, "candidate:one", Useful, time.Date(2026, 9, 27, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(feedback)
	if feedback.Outcome != Useful || feedback.ManifestRevision == "" || feedback.ID == "" ||
		strings.Contains(string(b), "private transcript text") || strings.Contains(string(b), "related") {
		t.Fatalf("feedback = %s", b)
	}

	m.Entries[0].State = "selected"
	if _, err := FromManifest(m, "", Distracting, time.Time{}); err == nil {
		t.Fatal("prospective review was accepted as delivered feedback")
	}
	m = deliveredManifest()
	if _, err := FromManifest(m, "candidate:missing", Stale, time.Time{}); err == nil {
		t.Fatal("undelivered candidate was accepted")
	}
}

func TestRecordKeepsBridgeOutcomesSeparateAndLatestWins(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	m := deliveredManifest()
	first, err := FromManifest(m, "", Useful, time.Date(2026, 9, 27, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := Record(first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.Outcome = Stale
	second.CreatedAt = second.CreatedAt.Add(time.Minute)
	if err := Record(second); err != nil {
		t.Fatal(err)
	}
	ratings, events, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if events != 2 || len(ratings) != 1 || ratings[0].Outcome != Stale {
		t.Fatalf("events=%d ratings=%+v", events, ratings)
	}
	summary, err := Inspect()
	if err != nil || summary.Events != 2 || summary.Ratings != 1 || summary.Stale != 1 || summary.Useful != 0 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	info, err := os.Stat(path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("ledger mode=%v err=%v", info, err)
	}
	b, err := os.ReadFile(path())
	if err != nil || strings.Contains(string(b), "private transcript text") || strings.Contains(string(b), "related") {
		t.Fatalf("ledger=%q err=%v", b, err)
	}
}

func TestParseOutcomeRejectsDismissal(t *testing.T) {
	for _, value := range []string{"dismissed", "unrelated", "", "bad"} {
		if _, err := ParseOutcome(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}
