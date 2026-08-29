package sweep

import "testing"

// The regex checker must EXECUTE the extracted pattern and require every case
// right -- including the anchoring the negative cases force. It must also dig a
// regex out of prose / fenced blocks (models rarely output a bare pattern).
func TestRegexChecker(t *testing.T) {
	zip := taskByID(t, "re-digits5").Check

	// A correctly anchored answer passes, in several wrappers.
	for _, good := range []string{
		`^\d{5}$`,
		"```\n^\\d{5}$\n```",
		"Answer: `^\\d{5}$`",
		"The regex is /^\\d{5}$/",
	} {
		if !zip(good) {
			t.Errorf("anchored 5-digit regex should pass, wrapper=%q", good)
		}
	}

	// An UNANCHORED pattern wrongly matches "123456" (substring) -> must fail,
	// which is the whole point of the negative cases.
	if zip(`\d{5}`) {
		t.Error("unanchored \\d{5} must fail: it matches inside a 6-digit string")
	}
	// Nonsense / non-compiling / empty -> fail, no panic.
	for _, bad := range []string{"", "not a regex at all", "(unclosed"} {
		if zip(bad) {
			t.Errorf("bad output should fail: %q", bad)
		}
	}
}

func TestIPv4Checker(t *testing.T) {
	check := taskByID(t, "re-ipv4").Check
	// A real 0-255 octet regex passes; a loose \d{1,3} one fails on 256.
	if !check(`^((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$`) {
		t.Error("a correct IPv4 octet-range regex should pass")
	}
	if check(`^(\d{1,3}\.){3}\d{1,3}$`) {
		t.Error("a loose \\d{1,3} regex must fail (256.1.1.1 is not a valid octet)")
	}
}

func TestAnswerChecker(t *testing.T) {
	c := taskByID(t, "ans-http-404").Check
	if !c("The status code is 404 Not Found.") || c("It's a 200.") {
		t.Error("answer checker should require the 404 substring")
	}
}

func taskByID(t *testing.T, id string) Task {
	t.Helper()
	for _, task := range Tasks() {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("no task %q", id)
	return Task{}
}

// --- analysis --------------------------------------------------------------

var ladder = []TierSpec{{"apple", 0}, {"local", 0}, {"gemini", 0.1}, {"claude", 3.0}}

func trial(task, tier string, pass bool) Trial { return Trial{task, tier, pass} }

// Headroom EXISTS: cheap tiers solve easy tasks, only claude solves the hard
// one -> the oracle routes most tasks to a free tier and saves a lot, and the
// hard task is borderline.
func TestAnalyzeHeadroomExists(t *testing.T) {
	var trs []Trial
	// 3 easy tasks: everyone passes.
	for _, task := range []string{"e1", "e2", "e3"} {
		for _, tier := range []string{"apple", "local", "gemini", "claude"} {
			trs = append(trs, trial(task, tier, true))
		}
	}
	// 2 hard tasks: only claude passes.
	for _, task := range []string{"h1", "h2"} {
		trs = append(trs, trial(task, "apple", false), trial(task, "local", false),
			trial(task, "gemini", false), trial(task, "claude", true))
	}
	rep := Analyze(trs, ladder)

	if rep.NumTasks != 5 {
		t.Fatalf("tasks = %d", rep.NumTasks)
	}
	if rep.BestSingle != "claude" {
		t.Errorf("best single should be claude (only tier solving all), got %q", rep.BestSingle)
	}
	if rep.OracleSolveRate != 1.0 {
		t.Errorf("oracle should solve every task, got %.2f", rep.OracleSolveRate)
	}
	// Oracle: 3 free-tier tasks (cost 0) + 2 claude tasks (cost 3) => avg 6/5=1.2
	// vs always-claude 3.0 => saving 60%.
	if rep.CostSavingVsBest < 0.55 || rep.CostSavingVsBest > 0.65 {
		t.Errorf("expected ~60%% cost saving, got %.2f", rep.CostSavingVsBest)
	}
	if rep.BorderlineBand != 0.4 { // 2 of 5 tasks disagree
		t.Errorf("borderline band should be 0.40 (2/5), got %.2f", rep.BorderlineBand)
	}
	if rep.Kill {
		t.Errorf("headroom exists, must NOT kill: %s", rep.KillReason)
	}
}

// No headroom: every tier solves every task -> always-cheapest is optimal,
// routing is pointless. Kill.
func TestAnalyzeNoHeadroomAllAgree(t *testing.T) {
	var trs []Trial
	for _, task := range []string{"t1", "t2", "t3", "t4"} {
		for _, tier := range []string{"apple", "gemini", "claude"} {
			trs = append(trs, trial(task, tier, true))
		}
	}
	rep := Analyze(trs, ladder)
	if !rep.Kill {
		t.Errorf("all-agree must kill (no borderline, no saving); reason=%s", rep.KillReason)
	}
	if rep.BorderlineBand != 0 {
		t.Errorf("borderline should be 0 when all agree, got %.2f", rep.BorderlineBand)
	}
	// BestSingle should be a FREE tier (all equal pass rate -> cheapest wins).
	if rep.BestSingle != "apple" {
		t.Errorf("best single on a pass-rate tie should be the cheapest (apple), got %q", rep.BestSingle)
	}
}

// Majority-over-trials: a tier passing 2 of 3 trials counts as passing.
func TestAnalyzeMajorityOverTrials(t *testing.T) {
	trs := []Trial{
		trial("x", "apple", true), trial("x", "apple", true), trial("x", "apple", false),
		trial("x", "claude", true), trial("x", "claude", true), trial("x", "claude", true),
	}
	rep := Analyze(trs, ladder)
	// apple passes (2/3) and is free -> oracle routes to apple, cost 0.
	if rep.AvgOracleCost != 0 {
		t.Errorf("oracle should route the task to free apple (2/3 majority), avg cost %.2f", rep.AvgOracleCost)
	}
}
