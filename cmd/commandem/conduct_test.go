package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/conductor"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestParseAssignments(t *testing.T) {
	targets := map[string]registry.ProjectConfig{
		"alpha": {Name: "alpha"},
		"beta":  {Name: "beta"},
	}

	// Happy path: order preserved, whitespace trimmed.
	plans, err := parseAssignments([]string{"alpha=do a", " beta = do b "}, targets)
	if err != nil {
		t.Fatalf("happy path err: %v", err)
	}
	if len(plans) != 2 ||
		plans[0] != (conductor.SubPlan{Project: "alpha", Task: "do a"}) ||
		plans[1] != (conductor.SubPlan{Project: "beta", Task: "do b"}) {
		t.Errorf("plans = %+v", plans)
	}

	// Task is everything after the FIRST '=' (tasks may contain '=').
	plans, err = parseAssignments([]string{"alpha=set FOO=bar in .env"}, targets)
	if err != nil {
		t.Fatalf("task-with-equals err: %v", err)
	}
	if plans[0].Task != "set FOO=bar in .env" {
		t.Errorf("task = %q, want the full post-first-'=' text", plans[0].Task)
	}

	// Unknown project (not in the resolved + health-gated set) is a usage
	// error whose message starts with the pinned "--assign project" form.
	if _, err = parseAssignments([]string{"gamma=do c"}, targets); err == nil ||
		!strings.HasPrefix(err.Error(), "--assign project \"gamma\"") {
		t.Errorf("unknown project err = %v", err)
	}

	// Empty task.
	if _, err = parseAssignments([]string{"alpha="}, targets); err == nil ||
		!strings.Contains(err.Error(), "empty task") {
		t.Errorf("empty task err = %v", err)
	}

	// Duplicate project.
	if _, err = parseAssignments([]string{"alpha=do a", "alpha=do again"}, targets); err == nil ||
		!strings.Contains(err.Error(), "more than once") {
		t.Errorf("duplicate err = %v", err)
	}

	// Malformed: no '=' at all, or an empty project.
	if _, err = parseAssignments([]string{"alpha do a"}, targets); err == nil ||
		!strings.Contains(err.Error(), "<project>=<task>") {
		t.Errorf("no-equals err = %v", err)
	}
	if _, err = parseAssignments([]string{"=do a"}, targets); err == nil {
		t.Error("empty project accepted")
	}
}

func TestConductorBrief(t *testing.T) {
	p := registry.ProjectConfig{
		Name:           "alpha",
		CheckCommand:   "go test ./...",
		ProcessPattern: "python train",
		Tags:           []string{"go", "cli"},
	}
	b := conductorBrief(p)
	if b.Name != "alpha" {
		t.Fatalf("Name = %q, want alpha", b.Name)
	}
	if want := "periodic checks; long-running; tags: go, cli"; b.Context != want {
		t.Errorf("Context = %q, want %q", b.Context, want)
	}
	// A bare registration yields an empty context, not filler.
	if got := conductorBrief(registry.ProjectConfig{Name: "bare"}).Context; got != "" {
		t.Errorf("bare Context = %q, want empty", got)
	}
}

func TestConductOutcomes(t *testing.T) {
	plans := []conductor.SubPlan{
		{Project: "alpha", Task: "do a"},
		{Project: "beta", Task: "do b"},
		{Project: "gamma", Task: "do c"},
	}
	results := []orchestrate.SubResult{
		{ID: 1, Task: "do a", Reason: "done", Branch: "conduct-alpha-x", DiffStat: "2 files changed"},
		{ID: 2, Task: "do b", Reason: "error", Err: "boom", Note: "changes kept in worktree /tmp/w"},
	}
	out := conductOutcomes(plans, results)
	if len(out) != 3 {
		t.Fatalf("len = %d, want 3", len(out))
	}
	if out[0].Project != "alpha" || out[0].Task != "do a" || out[0].Reason != "done" ||
		out[0].Branch != "conduct-alpha-x" || out[0].DiffStat != "2 files changed" || out[0].Err != "" {
		t.Errorf("outcome[0] = %+v", out[0])
	}
	// The non-fatal note rides on the reason (Outcome has no note field).
	if out[1].Err != "boom" || out[1].Reason != "error; changes kept in worktree /tmp/w" {
		t.Errorf("outcome[1] = %+v", out[1])
	}
	// A missing result degrades to a skipped outcome (defensive).
	if out[2].Reason != "skipped" || out[2].Task != "do c" || out[2].Err != "" {
		t.Errorf("outcome[2] = %+v", out[2])
	}
}

// The integration-summary leg of phase 305: a finished conduct's synthesis
// lands on the message board (the home Messages section renders it), because
// the app's --detach dispatch means stdout goes to a log nobody reads.
func TestPostSynthesisToBoard(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	postSynthesisToBoard("tighten every README", 3, "All three branches merged clean.")
	st, err := board.Open()
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := st.List(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].From != "conductor" || msgs[0].Kind != board.KindStatus {
		t.Fatalf("board = %+v", msgs)
	}
	for _, want := range []string{"tighten every README", "3 project(s)", "merged clean"} {
		if !strings.Contains(msgs[0].Body, want) {
			t.Fatalf("body %q missing %q", msgs[0].Body, want)
		}
	}
	// An empty synthesis posts nothing (a skipped Integrate is not news).
	postSynthesisToBoard("goal", 1, "")
	if msgs, _ := st.List(10); len(msgs) != 1 {
		t.Fatalf("empty review must not post, got %d", len(msgs))
	}
}

// Phase 264: a help request stages a plan-only run (kind=help) + a board
// note -- and starts NOTHING (the enqueue safety class).
func TestAssistStagesHelpRunAndBoardNote(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	dir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "needy", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "assist", "needy", "the tests hang on CI and I cannot reproduce it"); code != 0 {
		t.Fatalf("assist exited %d: %s", code, out)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	runs := st.ListRuns()
	if len(runs) != 1 || runs[0].Kind != "help" || runs[0].Phase != agents.Queued ||
		runs[0].Mode != "plan" || !strings.Contains(runs[0].Task, "cannot reproduce") {
		t.Fatalf("runs = %+v", runs)
	}
	bd, err := board.Open()
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := bd.List(5)
	if len(msgs) != 1 || msgs[0].From != "needy" || !strings.Contains(msgs[0].Body, "HELP REQUESTED") {
		t.Fatalf("board = %+v", msgs)
	}
}
