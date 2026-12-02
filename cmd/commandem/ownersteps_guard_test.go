package main

import (
	"strings"
	"testing"
)

func guardFixture(t *testing.T) string {
	t.Helper()
	alpha, _ := ownerStepFixture(t)
	ownerStepGuardOff = false
	return alpha
}

func guardAsk(t *testing.T, alpha string, args ...string) (int, string, string) {
	t.Helper()
	base := []string{"roadmap", "stepalpha", "--set", "1", "--expect-id", alpha}
	return ownedReminderCLI(t, append(base, args...)...)
}

func TestOwnerStepGuardRefusesAskWithNoNote(t *testing.T) {
	alpha := guardFixture(t)
	code, out, stderr := guardAsk(t, alpha, "--add-task", "Pick one", "--task-state", "ask")
	if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, "needs a note") || !strings.Contains(stderr, "--task-note") {
		t.Fatalf("want refusal naming the missing note: code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestOwnerStepGuardRefusesDecisionWithoutOptions(t *testing.T) {
	alpha := guardFixture(t)
	code, out, stderr := guardAsk(t, alpha, "--add-task", "Pick one", "--task-state", "ask", "--step-kind", "decision", "--task-note", "Which store do you want?")
	if code == 0 || out != "" || !strings.Contains(stderr, "options block") {
		t.Fatalf("want refusal naming the missing options: code=%d out=%q stderr=%q", code, out, stderr)
	}
	code, _, stderr = guardAsk(t, alpha, "--add-task", "Pick one", "--task-state", "ask", "--step-kind", "decision", "--task-note", "Pick.\n```options\nonly one\n```")
	if code == 0 {
		t.Fatalf("one option must be refused: %s", stderr)
	}
}

func TestOwnerStepGuardAcceptsDecisionWithOptions(t *testing.T) {
	alpha := guardFixture(t)
	code, _, stderr := guardAsk(t, alpha, "--add-task", "Pick one", "--task-state", "ask", "--step-kind", "decision",
		"--task-note", "Which store?\n```options\nPostgres\nSQLite\n```")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got := listOwnerSteps(t); got.Count != 1 {
		t.Fatalf("want 1 step, got %d", got.Count)
	}
}

func TestOwnerStepGuardAcceptsTaskKindWithNoteOnly(t *testing.T) {
	alpha := guardFixture(t)
	code, _, stderr := guardAsk(t, alpha, "--add-task", "Sign in", "--task-state", "ask", "--step-kind", "task", "--task-note", "Sign in to the console, then say done.")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	code, _, stderr = guardAsk(t, alpha, "--add-task", "Sign in again", "--task-state", "ask", "--step-kind", "task")
	if code == 0 || !strings.Contains(stderr, "needs a note") {
		t.Fatalf("task kind without a note must be refused: %d %s", code, stderr)
	}
}

func TestOwnerStepGuardSetsNoteOnExistingTaskAndGuardsTransition(t *testing.T) {
	alpha := guardFixture(t)
	if code, _, stderr := guardAsk(t, alpha, "--add-task", "Pick one"); code != 0 {
		t.Fatalf("plain task: %d %s", code, stderr)
	}
	// 1 is the fixture's plain task? the fixture Mission has none, so task 1.
	if code, _, stderr := guardAsk(t, alpha, "--task-state", "1=ask"); code == 0 || !strings.Contains(stderr, "needs a note") {
		t.Fatalf("transition into ask without a note must be refused: %d %s", code, stderr)
	}
	if code, _, stderr := guardAsk(t, alpha, "--task-note", "1=Which?\n```options\nA\nB\n```"); code != 0 {
		t.Fatalf("set note: %d %s", code, stderr)
	}
	if code, _, stderr := guardAsk(t, alpha, "--task-state", "1=ask"); code != 0 {
		t.Fatalf("transition with note: %d %s", code, stderr)
	}
	got := listOwnerSteps(t)
	if got.Count != 1 || !strings.Contains(got.OwnerSteps[0].Note, "```options") {
		t.Fatalf("note not stored: %+v", got)
	}
	if code, _, stderr := guardAsk(t, alpha, "--task-note", "9=x"); code == 0 {
		t.Fatalf("out-of-range task must fail: %s", stderr)
	}
}

func TestOwnerStepGuardTransitionsDefaultToTask(t *testing.T) {
	for _, transition := range []struct {
		name string
		args []string
	}{
		{name: "set", args: []string{"--task-state", "1=ask"}},
		{name: "cycle", args: []string{"--cycle-task", "1"}},
	} {
		t.Run(transition.name, func(t *testing.T) {
			alpha := guardFixture(t)
			if code, _, stderr := guardAsk(t, alpha, "--add-task", "Confirm the writer is ready"); code != 0 {
				t.Fatalf("add task: exit %d: %s", code, stderr)
			}
			if code, _, stderr := guardAsk(t, alpha, "--task-state", "1=done"); code != 0 {
				t.Fatalf("mark task done: exit %d: %s", code, stderr)
			}
			args := append([]string{"--task-note", "1=Confirm the writer is ready to ship."}, transition.args...)
			if code, _, stderr := guardAsk(t, alpha, args...); code != 0 {
				t.Fatalf("a task needs only an action note: exit %d: %s", code, stderr)
			}
			if got := listOwnerSteps(t); got.Count != 1 {
				t.Fatalf("want one owner step, got %d", got.Count)
			}
		})
	}
}

func TestOwnerStepGuardLeavesNonAskTasksAlone(t *testing.T) {
	alpha := guardFixture(t)
	if code, _, stderr := guardAsk(t, alpha, "--add-task", "Write docs"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if code, _, stderr := guardAsk(t, alpha, "--task-state", "1=done"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if code, _, stderr := guardAsk(t, alpha, "--add-task", "Another", "--task-note", "plain note"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
}
