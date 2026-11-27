package attnfeedback

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 26, 18, 19, 0, 0, time.UTC) // a Thursday

func TestRecordAppendsAndRedacts(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	secret := "sk-ant-api03-" + strings.Repeat("a1B2c3D4", 6)
	ex, err := Record(path, Example{TurnID: "t1", Agent: "claude", Project: "p",
		Label: LabelFalseFlag, Text: "Use key " + secret + " for the call. Want me to go on?"}, PrivacyStandard, t0)
	if err != nil {
		t.Fatal(err)
	}
	if ex.Rule == "" {
		t.Fatalf("rule not derived from the text: %+v", ex)
	}
	if _, err := Record(path, Example{TurnID: "t2", Label: LabelMissedAsk, Text: "Ship it?"}, "", t0); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), secret) {
		t.Fatalf("secret reached the corpus file:\n%s", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", fi.Mode().Perm())
	}
	got, err := Load(path)
	if err != nil || len(got) != 2 || !got[0].TextStored || got[0].V != Schema {
		t.Fatalf("Load = %+v, %v", got, err)
	}
}

func TestRecordPrivateChatsStoreNoText(t *testing.T) {
	for _, mode := range []string{PrivacyIncognito, PrivacyStrict} {
		path := filepath.Join(t.TempDir(), FileName)
		ex, err := Record(path, Example{TurnID: "t", Label: LabelFalseFlag,
			Text: "private words. Which one?"}, mode, t0)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), "private words") || ex.TextStored || ex.Text != "" {
			t.Fatalf("%s chat stored text: %s", mode, b)
		}
		if ex.Rule == "" || ex.Label != LabelFalseFlag {
			t.Fatalf("%s: label and rule should still be kept: %+v", mode, ex)
		}
	}
}

func TestRecordValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if _, err := Record(path, Example{TurnID: "t", Label: "nope"}, "", t0); err == nil {
		t.Fatal("bad label accepted")
	}
	if _, err := Record(path, Example{Label: LabelMissedAsk}, "", t0); err == nil {
		t.Fatal("missing turn id accepted")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused record created the file")
	}
}

func TestLoadSkipsMalformedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte("not json\n{\"turn_id\":\"a\",\"label\":\"false_flag\"}\n{\"turn_id\":\"b\",\"label\":\"weird\"}\n"), 0o600)
	got, err := Load(path)
	if err != nil || len(got) != 1 || got[0].TurnID != "a" {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	if got, err := Load(filepath.Join(t.TempDir(), "none")); err != nil || got != nil {
		t.Fatalf("missing file = %+v, %v", got, err)
	}
}

func TestWeeklyCountsDistinctTurnsPerRule(t *testing.T) {
	d := func(days int) time.Time { return t0.AddDate(0, 0, -days) }
	exs := []Example{
		{TurnID: "a", Label: LabelFalseFlag, Rule: "awaiting_decision", At: d(0)},
		{TurnID: "a", Label: LabelFalseFlag, Rule: "awaiting_decision", At: d(0)}, // same turn twice
		{TurnID: "b", Label: LabelFalseFlag, Rule: "awaiting_decision", At: d(1)},
		{TurnID: "c", Label: LabelFalseFlag, Rule: "options", At: d(2)},
		{TurnID: "d", Label: LabelFalseFlag, Rule: "options", At: d(9)},  // previous week
		{TurnID: "e", Label: LabelFalseFlag, Rule: "options", At: d(40)}, // outside 2 weeks
		{TurnID: "f", Label: LabelMissedAsk, Rule: "options", At: d(0)},
	}
	got := Weekly(exs, t0, 2, LabelFalseFlag)
	want := []WeekCount{
		{"2026-11-23", "awaiting_decision", LabelFalseFlag, 2},
		{"2026-11-23", "options", LabelFalseFlag, 1},
		{"2026-11-16", "options", LabelFalseFlag, 1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func loadSeed(t *testing.T) []Example {
	t.Helper()
	exs, err := Load(filepath.Join("testdata", "seed.jsonl"))
	if err != nil || len(exs) == 0 {
		t.Fatalf("seed corpus: %d examples, %v", len(exs), err)
	}
	return exs
}

// The regression gate: every checked-in example, replayed through the live
// attention rules, must keep accuracy at or above Floor. The seed corpus is
// small, so this is an advisory smoke check until stored examples grow it
// (Result.Advisory); it still fails on any single misclassified example here
// because the seed is built to be fully correct.
func TestSeedCorpusMeetsFloor(t *testing.T) {
	r := Evaluate(loadSeed(t))
	t.Logf("replayed %d, correct %d, accuracy %.3f, floor %.2f, advisory=%v", r.Replayed, r.Correct, r.Accuracy, r.Floor, r.Advisory)
	if r.Replayed < 10 {
		t.Fatalf("seed replays only %d examples", r.Replayed)
	}
	if !r.Pass() || len(r.Misses) > 0 {
		t.Fatalf("attention rules misclassify owner-labeled examples: %+v", r.Misses)
	}
}

// A gate that cannot fail proves nothing: flip every label and the same
// replay must fall far below the floor.
func TestFloorGateCanFail(t *testing.T) {
	exs := loadSeed(t)
	for i := range exs {
		if exs[i].Label == LabelFalseFlag {
			exs[i].Label = LabelMissedAsk
		} else {
			exs[i].Label = LabelFalseFlag
		}
	}
	if r := Evaluate(exs); r.Pass() {
		t.Fatalf("inverted corpus still passes: %+v", r)
	}
}

func TestEvaluateSkipsTextlessExamples(t *testing.T) {
	r := Evaluate([]Example{{TurnID: "x", Label: LabelFalseFlag}, {TurnID: "y", Label: LabelMissedAsk, Text: "Ship it?", TextStored: true}})
	if r.Replayed != 1 || r.Skipped != 1 || r.Correct != 1 || !r.Advisory {
		t.Fatalf("%+v", r)
	}
}

func TestAcknowledgedLatestVerdictWinsNewestFirst(t *testing.T) {
	d := func(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }
	got := Acknowledged([]Example{
		{TurnID: "a", Label: LabelFalseFlag, At: d(1)},
		{TurnID: "b", Label: LabelFalseFlag, At: d(2)},
		{TurnID: "b", Label: LabelMissedAsk, At: d(3)}, // the owner changed their mind
		{TurnID: "c", Label: LabelFalseFlag, At: d(4)},
		{TurnID: "a", Label: LabelFalseFlag, At: d(5)},
	})
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("Acknowledged = %v, want [a c]", got)
	}
}
