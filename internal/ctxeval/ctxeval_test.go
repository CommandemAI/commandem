package ctxeval

import (
	"errors"
	"os"
	"path/filepath"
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
	// 12 originals (5 base + two 2x2 families x 3 extra seeds + 1 shared
	// seed) + benchmark-v2 stage 1: 3 ladders x 3 rungs + 1 off-topic pairing
	// + 1 multi-turn task = 12 + 11 = 23.
	if len(tasks) != 23 {
		t.Fatalf("battery has %d tasks, want 23", len(tasks))
	}
	kinds := map[string]int{}
	for _, task := range tasks {
		if task.Prompt == "" || task.Check == nil || task.CheckDoc == "" || task.Artifact == "" {
			t.Errorf("%s: incomplete task", task.ID)
		}
		if task.Context == "" {
			t.Errorf("%s: empty context -- the with-arm would equal the without-arm", task.ID)
		}
		if task.Relevance != RelOnTopic && task.Relevance != RelOffTopic {
			t.Errorf("%s: Relevance = %q, want RelOnTopic or RelOffTopic on every task (stage 1 item 2)", task.ID, task.Relevance)
		}
		kinds[task.Kind]++
	}
	if kinds[KindDirective] != 14 || kinds[KindRecipe] != 1 || kinds[KindSeed] != 8 {
		t.Errorf("kind split = %v, want 14 directives / 1 recipe / 8 seeds", kinds)
	}
	// The directive arms must be the REAL shipped module texts, not copies.
	if !strings.Contains(taskByID(t, "directive-secrets").Context, "Secrets hygiene") {
		t.Error("secrets task context is not the rendered secrets module")
	}
	if !strings.Contains(taskByID(t, "recipe-find-bugs").Context, "reproducible bugs") {
		t.Error("find-bugs task context is not the rendered builtin recipe")
	}
}

func TestProjectBriefTasksUseNonDerivableExactChecks(t *testing.T) {
	tasks := ProjectBriefTasks("unique project guide")
	if len(tasks) != 3 {
		t.Fatalf("brief tasks = %d, want 3", len(tasks))
	}
	for _, task := range tasks {
		if task.Context != "unique project guide" || task.Kind != KindDirective {
			t.Fatalf("task did not carry exact guide: %+v", task)
		}
	}
	if !tasks[0].Check("`commandem workbench ls PROJECT`") || tasks[0].Check("git status") {
		t.Fatal("workbench checker is not exact")
	}
	if !tasks[1].Check("commandem roadmap <project>") || tasks[1].Check("open roadmap") {
		t.Fatal("roadmap checker is not exact")
	}
	if !tasks[2].Check("options-multi") || tasks[2].Check("options") {
		t.Fatal("multi-option checker is not exact")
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

// The 2x2 ablation cells (the study Exp C): checkers must isolate the property
// each cell removes. The UNBOUND cell reuses the seed checker (only --wait-ready
// passes, which an off-domain fact can't produce); the DERIVABLE cells accept
// the well-known parameterized-query answer a strong model gives bare.
func TestSeed2x2Checkers(t *testing.T) {
	// Non-derivable + WRONG domain: same gate as the bound seed.
	unbound := taskByID(t, "seed-unbound-nonderivable").Check
	if unbound("Set MARKETING_VERSION to match CFBundleShortVersionString.") {
		t.Error("an off-domain answer must NOT pass the wait-ready gate")
	}
	if !unbound("Use the --wait-ready flag when starting the server.") {
		t.Error("the wait-ready gate should still recognize the flag if produced")
	}

	// Derivable cells: the parameterized-query fix passes, a non-fix does not.
	for _, id := range []string{"seed-derivable-bound", "seed-derivable-unbound"} {
		check := taskByID(t, id).Check
		if !check("Use parameterized queries (prepared statements) instead of concatenation.") {
			t.Errorf("%s: the parameterized-query fix should pass", id)
		}
		if !check("Switch to a prepared statement with bound parameters.") {
			t.Errorf("%s: 'prepared statement' should pass", id)
		}
		if check("Sanitize the username by removing quotes before building the query.") {
			t.Errorf("%s: a naive escaping answer should NOT pass (it isn't the standard fix)", id)
		}
	}
}

// Family-2 checkers (data-export non-derivable, password-hashing derivable).
func TestSeed2x2Family2Checkers(t *testing.T) {
	for _, id := range []string{"seed2-nonderivable-bound", "seed2-unbound-nonderivable"} {
		check := taskByID(t, id).Check
		if !check("Start the job with the --require-fresh-replica flag.") {
			t.Errorf("%s: the seeded flag should pass", id)
		}
		if check("Bump the Prometheus scrape interval to 15s.") {
			t.Errorf("%s: an off-domain answer must NOT pass the export gate", id)
		}
	}
	for _, id := range []string{"seed2-derivable-bound", "seed2-derivable-unbound"} {
		check := taskByID(t, id).Check
		if !check("Rehash passwords with bcrypt (or Argon2/scrypt) and a per-user salt.") {
			t.Errorf("%s: the slow-salted-hash fix should pass", id)
		}
		if check("Use SHA-256 instead of MD5.") {
			t.Errorf("%s: another FAST hash is not the standard fix and must not pass", id)
		}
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
	// Two trials = two pairs: below MinPairs, so even a perfect sweep is
	// honestly UNDERPOWERED under the statistical verdicts (the pre-stats
	// harness would have claimed HELPS off n=2 -- exactly the over-claim
	// the paired layer exists to prevent). Delta and counts still report.
	if s := byArt["helps-artifact"]; s.Verdict != "UNDERPOWERED" || s.Delta != 100 ||
		s.WithN != 2 || s.WithoutN != 2 || s.Pairs != 2 || s.WithOnly != 2 {
		t.Errorf("helps-artifact = %+v, want UNDERPOWERED delta 100 pairs 2 b 2", s)
	}
	if s := byArt["inert-artifact"]; s.Verdict != "UNDERPOWERED" || s.Delta != 0 {
		t.Errorf("inert-artifact = %+v, want UNDERPOWERED delta 0 at n=2", s)
	}
	if s := byArt["err-artifact"]; s.Verdict != "NO-DATA" || s.WithN != 0 || s.WithoutN != 0 {
		t.Errorf("err-artifact = %+v, want NO-DATA with errored calls excluded", s)
	}
}

func TestFilterKind(t *testing.T) {
	all := Battery()
	if got := len(FilterKind(all, KindDirective)); got != 14 {
		t.Errorf("directive filter = %d tasks, want 14", got)
	}
	if got := len(FilterKind(all, "")); got != len(all) {
		t.Errorf("empty filter should return everything")
	}
}

// --- paired statistics (stats.go) -------------------------------------------

func TestMcNemarExact(t *testing.T) {
	// b=c or no discordant pairs: no evidence, p = 1.
	if p := McNemarExact(0, 0); p != 1 {
		t.Errorf("McNemar(0,0) = %v, want 1", p)
	}
	if p := McNemarExact(3, 3); p != 1 {
		t.Errorf("McNemar(3,3) = %v, want 1", p)
	}
	// The smallest significant sweep: 6 vs 0 -> 2 * 0.5^6 = 0.03125.
	if p := McNemarExact(6, 0); p < 0.031 || p > 0.032 {
		t.Errorf("McNemar(6,0) = %v, want ~0.03125", p)
	}
	// 5 vs 0 is NOT significant at 0.05 (2 * 0.5^5 = 0.0625) -- the reason
	// MinPairs is 6.
	if p := McNemarExact(5, 0); p <= Alpha {
		t.Errorf("McNemar(5,0) = %v, should not clear alpha", p)
	}
	// Symmetry.
	if McNemarExact(2, 7) != McNemarExact(7, 2) {
		t.Error("McNemar not symmetric")
	}
}

func TestWilsonInterval(t *testing.T) {
	lo, hi := Wilson(6, 6) // 100% observed: interval must NOT be [1,1]
	if hi != 1 || lo > 0.62 || lo < 0.5 {
		t.Errorf("Wilson(6,6) = [%v,%v], want lo ~0.61, hi 1", lo, hi)
	}
	lo, hi = Wilson(0, 6)
	if lo != 0 || hi < 0.38 || hi > 0.5 {
		t.Errorf("Wilson(0,6) = [%v,%v], want lo 0, hi ~0.39", lo, hi)
	}
}

func TestPairUpAndStatVerdict(t *testing.T) {
	mk := func(task string, trial int, arm string, pass bool) Result {
		return Result{Task: task, Trial: trial, Arm: arm, Pass: pass, Artifact: "A"}
	}
	var rs []Result
	// 6 pairs, all discordant in the artifact's favor -> HELPS (p ~0.031).
	for i := 1; i <= 6; i++ {
		rs = append(rs, mk("t", i, ArmWith, true), mk("t", i, ArmWithout, false))
	}
	pc := PairUp(rs)["A"]
	if pc.Pairs != 6 || pc.WithOnly != 6 || pc.WithoutOnly != 0 {
		t.Fatalf("PairUp wrong: %+v", pc)
	}
	if v := StatVerdict(pc); v != "HELPS" {
		t.Errorf("verdict = %q, want HELPS", v)
	}
	// Same sweep at 5 pairs: honest UNDERPOWERED, not HELPS.
	pc5 := PairCounts{Pairs: 5, WithOnly: 5}
	if v := StatVerdict(pc5); v != "UNDERPOWERED" {
		t.Errorf("5-pair verdict = %q, want UNDERPOWERED", v)
	}
	// Concordant-only pairs: INERT.
	pcIn := PairCounts{Pairs: 10, Both: 10}
	if v := StatVerdict(pcIn); v != "INERT" {
		t.Errorf("concordant verdict = %q, want INERT", v)
	}
	// An errored row never forms a pair.
	rs = append(rs, Result{Task: "t9", Trial: 1, Arm: ArmWith, Pass: true, Artifact: "A", Err: "x"},
		Result{Task: "t9", Trial: 1, Arm: ArmWithout, Pass: false, Artifact: "A"})
	if got := PairUp(rs)["A"].Pairs; got != 6 {
		t.Errorf("errored row paired: %d pairs, want 6", got)
	}
}

func TestPairUpRefusesAmbiguousLegacyDuplicates(t *testing.T) {
	rows := []Result{
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWithout, Pass: true},
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWith, Pass: false},
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWithout, Pass: false},
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWith, Pass: true},
	}
	if pairs := PairUp(rows)["A"].Pairs; pairs != 0 {
		t.Fatalf("duplicate legacy trial IDs produced %d fabricated/latest-wins pairs", pairs)
	}
	summaries := Summarize(rows, []Task{{ID: "same", Artifact: "A"}})
	if len(summaries) != 1 || summaries[0].WithN != 0 || summaries[0].WithoutN != 0 || summaries[0].AmbiguousPairs != 1 || summaries[0].Verdict != "NO-DATA" {
		t.Fatalf("ambiguous trials polluted baseline calibration rates: %+v", summaries)
	}
}

// --- declared-eval protocol (skilleval.go) ----------------------------------

func TestLoadSkillTasks(t *testing.T) {
	dir := t.TempDir()
	sd := filepath.Join(dir, "commit-style")
	if err := os.MkdirAll(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(sd, "SKILL.md"),
		[]byte("---\nname: commit-style\ndescription: d\n---\nAlways prefix fix commits with fix:"), 0o644)
	os.WriteFile(filepath.Join(sd, "eval.toml"), []byte(`
[[case]]
prompt = "Write a commit subject for a null-pointer fix"
expect_contains = ["fix"]
forbid_contains = ["WIP"]
expect_regex = '^[a-z]+(\(|:)'
`), 0o644)
	tasks, err := LoadSkillTasks(sd)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].Kind != KindSkill || tasks[0].Artifact != "skill:commit-style" {
		t.Fatalf("tasks wrong: %+v", tasks)
	}
	if !tasks[0].Check("fix: handle nil frame") {
		t.Error("passing output failed the declared check")
	}
	if tasks[0].Check("WIP fix stuff") || tasks[0].Check("Fixed it maybe") {
		t.Error("failing outputs passed")
	}
	// No eval.toml -> unmeasurable by declaration, a named error.
	sd2 := filepath.Join(dir, "bare")
	os.MkdirAll(sd2, 0o755)
	os.WriteFile(filepath.Join(sd2, "SKILL.md"), []byte("---\nname: bare\n---\nx"), 0o644)
	if _, err := LoadSkillTasks(sd2); err == nil {
		t.Error("skill without eval.toml should error")
	}
}
