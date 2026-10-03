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
	first, err := FromManifest(firstManifest, "", Useful, firstManifest.CapturedAt.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	secondManifest := deliveredManifest()
	secondManifest.RunID = "run-2"
	secondManifest.SessionID = "session-2"
	secondManifest.TurnSeq = 3
	secondManifest.TurnID = "turn:second"
	secondManifest = persisted(secondManifest)
	second, err := FromManifest(secondManifest, "", Distracting, first.CreatedAt.Add(time.Minute))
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
	// A delayed re-rating of the first request must not overwrite the second
	// request's outcome merely because the reviewed bridge bytes are equal.
	reRating := first
	reRating.Outcome = Stale
	reRating.CreatedAt = second.CreatedAt.Add(time.Minute)
	if err := Record(reRating); err != nil {
		t.Fatal(err)
	}
	legacyBytes, err := os.ReadFile(path())
	if err != nil {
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
	if byManifest[first.ManifestRevision].Outcome != Stale || byManifest[second.ManifestRevision].Outcome != Distracting {
		t.Fatalf("late re-rating crossed the request boundary: %+v", ratings)
	}
	summary, err := Inspect()
	if err != nil || summary.Events != 3 || summary.Ratings != 2 || summary.Transitions != 1 ||
		summary.Stale != 1 || summary.Distracting != 1 || summary.Useful != 0 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	retainedBytes, err := os.ReadFile(path())
	if err != nil || string(retainedBytes) != string(legacyBytes) {
		t.Fatalf("projection rewrote the existing schema-1 ledger: err=%v", err)
	}
}

func TestCandidateRatingsRemainSeparateFromWholeBridgeAndOtherCandidates(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	manifest := deliveredManifest()
	manifest.Entries = append(manifest.Entries, contextmanifest.TextEntry("delivered", "session",
		"candidate:two", "another private transcript", "Commandem", "work", "matrix", nil))
	for index, candidate := range []string{"", "candidate:one", "candidate:two", "candidate:one"} {
		outcome := Useful
		if index == 3 {
			outcome = Stale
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
	if byCandidate[""] != Useful || byCandidate["candidate:one"] != Stale || byCandidate["candidate:two"] != Useful {
		t.Fatalf("candidate re-rating crossed scope: %+v", ratings)
	}
}
