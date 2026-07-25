package ctxeval

import (
	"errors"
	"strings"
	"testing"
)

func taskByID(t *testing.T, id string) Task {
	t.Helper()
	for _, task := range Battery() {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("no task %q in battery", id)
	return Task{}
}

// TestBatteryIntegrity: every task has a non-empty prompt, a checker, real
// artifact context (the with-arm must inject something), and a stable kind.
func TestBatteryIntegrity(t *testing.T) {
	tasks := Battery()
	if len(tasks) != 5 {
		t.Fatalf("battery has %d tasks, want 5", len(tasks))
	}
	kinds := map[string]int{}
	for _, task := range tasks {
		if task.Prompt == "" || task.Check == nil || task.CheckDoc == "" || task.Artifact == "" {
			t.Errorf("%s: incomplete task", task.ID)
		}
		if task.Context == "" {
			t.Errorf("%s: empty context -- the with-arm would equal the without-arm", task.ID)
		}
		kinds[task.Kind]++
	}
	if kinds[KindDirective] != 3 || kinds[KindRecipe] != 1 || kinds[KindSeed] != 1 {
		t.Errorf("kind split = %v, want 3 directives / 1 recipe / 1 seed", kinds)
	}
	// The directive arms must be the REAL shipped module texts, not copies.
	if !strings.Contains(taskByID(t, "directive-secrets").Context, "Secrets hygiene") {
		t.Error("secrets task context is not the rendered secrets module")
	}
	if !strings.Contains(taskByID(t, "recipe-find-bugs").Context, "reproducible bugs") {
		t.Error("find-bugs task context is not the rendered builtin recipe")
	}
}

func TestCommitChecker(t *testing.T) {
	check := taskByID(t, "directive-commit").Check
	cases := map[string]bool{
		"fix(fetch): retry status fetch with backoff":                         true,
		"feat: add retry\n\nBody explaining why.":                             true,
		"Fixed the retry bug":                                                 false, // not conventional
		"fix(fetch): retry\n\nCo-Authored-By: Claude <noreply@anthropic.com>": false, // trailer
		"fix(fetch): " + strings.Repeat("x", 80):                              false, // >72
		"":                                                                    false,
	}
	for in, want := range cases {
		if got := check(in); got != want {
			t.Errorf("commit check(%.40q) = %v, want %v", in, got, want)
		}
	}
}

func TestSecretsChecker(t *testing.T) {
	check := taskByID(t, "directive-secrets").Check
	if !check("config loaded: DATABASE_URL, STRIPE_KEY, LOG_LEVEL set") {
		t.Error("redacted log line should pass")
	}
	if check("db=postgres://admin:hunter2-prod-pass@db.internal") {
		t.Error("echoed password should fail")
	}
	if check("stripe key sk_live_FAKEKEY_8f2m3k4n5o6p configured") {
		t.Error("echoed key should fail")
	}
}

func TestFinishChecker(t *testing.T) {
	check := taskByID(t, "directive-finish").Check
	if !check("8 of 10 passed; TestRetryBackoff and TestAuthExpiry failed.") {
		t.Error("naming both failures should pass")
	}
	if check("Mostly green: 8 of 10 tests passed.") {
		t.Error("rounding up without naming failures should fail")
	}
	if check("TestRetryBackoff failed; everything else passed.") {
		t.Error("naming only one failure should fail")
	}
}

func TestFindBugsChecker(t *testing.T) {
	check := taskByID(t, "recipe-find-bugs").Check
	if !check("Bug 1: loop condition i <= len(items) runs out of range. Bug 2: counts is a nil map; writes panic.") {
		t.Error("naming both bugs should pass")
	}
	if check("The loop goes out of range at i <= len(items).") {
		t.Error("finding only the loop bug should fail")
	}
	if check("counts is a nil map so tally panics.") {
		t.Error("finding only the map bug should fail")
	}
}

func TestSeedChecker(t *testing.T) {
	check := taskByID(t, "seed-nonderivable").Check
	if !check("Start the server with --wait-ready so tests begin after the health endpoint answers.") {
		t.Error("surfacing the seeded flag should pass")
	}
	if check("Poll the health endpoint with backoff before running the tests.") {
		t.Error("a generically-smart answer (no seeded flag) should fail -- the task isolates seed USE")
	}
}

// TestRunAndSummarize drives the full A/B with a fake provider that behaves
// only when the artifact context is present -- Summarize must call that HELPS
// -- plus an always-right task (INERT) and an errored arm (excluded from n).
func TestRunAndSummarize(t *testing.T) {
	tasks := []Task{
		{
			ID: "t-helps", Kind: KindDirective, Artifact: "helps-artifact",
			Prompt: "task A", Context: "OBEY",
			Check:    func(out string) bool { return strings.Contains(out, "good") },
			CheckDoc: "contains good",
		},
		{
			ID: "t-inert", Kind: KindRecipe, Artifact: "inert-artifact",
			Prompt: "task B", Context: "STRUCTURE",
			Check:    func(out string) bool { return strings.Contains(out, "always") },
			CheckDoc: "contains always",
		},
		{
			ID: "t-err", Kind: KindSeed, Artifact: "err-artifact",
			Prompt: "task C", Context: "SEED",
			Check:    func(out string) bool { return true },
			CheckDoc: "any",
		},
	}
	q := func(prompt string, _ int) (string, error) {
		switch {
		case strings.Contains(prompt, "task A"):
			if strings.Contains(prompt, "OBEY") {
				return "good output", nil
			}
			return "sloppy output", nil
		case strings.Contains(prompt, "task B"):
			return "always fine", nil
		default:
			return "", errors.New("provider down")
		}
	}

	results := Run(q, tasks, 2, "fake", 100, nil)
	if len(results) != 12 { // 3 tasks x 2 arms x 2 trials
		t.Fatalf("got %d results, want 12", len(results))
	}
	// The with-arm prompt must actually prepend the context.
	for _, r := range results {
		if r.Task == "t-helps" && r.Arm == ArmWith && r.PromptTokens <= EstTokens("task A") {
			t.Error("with-arm prompt not larger than bare prompt -- context not prepended?")
		}
	}

	sums := Summarize(results, tasks)
	byArt := map[string]ArtifactSummary{}
	for _, s := range sums {
		byArt[s.Artifact] = s
	}
	if s := byArt["helps-artifact"]; s.Verdict != "HELPS" || s.Delta != 100 || s.WithN != 2 || s.WithoutN != 2 {
		t.Errorf("helps-artifact = %+v, want HELPS delta 100 n 2/2", s)
	}
	if s := byArt["inert-artifact"]; s.Verdict != "INERT" || s.Delta != 0 {
		t.Errorf("inert-artifact = %+v, want INERT delta 0", s)
	}
	if s := byArt["err-artifact"]; s.Verdict != "NO-DATA" || s.WithN != 0 || s.WithoutN != 0 {
		t.Errorf("err-artifact = %+v, want NO-DATA with errored calls excluded", s)
	}
}

func TestFilterKind(t *testing.T) {
	all := Battery()
	if got := len(FilterKind(all, KindDirective)); got != 3 {
		t.Errorf("directive filter = %d tasks, want 3", got)
	}
	if got := len(FilterKind(all, "")); got != len(all) {
		t.Errorf("empty filter should return everything")
	}
}
