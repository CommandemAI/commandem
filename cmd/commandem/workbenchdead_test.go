package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// deadWorkbenchFixture creates a base repo with two workbenches and deletes
// both folders with a plain rm -rf (the real-world cause).
func deadWorkbenchFixture(t *testing.T, name string) (repo string, dirs []string) {
	t.Helper()
	wbpruneHome(t)
	repo = wbpruneRepo(t, name)
	for _, agent := range []string{"one", "two"} {
		if code, out := execVerb(t, "workbench", "new", agent, name); code != 0 {
			t.Fatalf("new %s: %d %s", agent, code, out)
		}
		d := wbpruneWorktree(repo, name, agent)
		dirs = append(dirs, d)
	}
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	return repo, dirs
}

func TestWorkbenchPruneDeadEntriesDryRunThenApply(t *testing.T) {
	repo, _ := deadWorkbenchFixture(t, "gamma")

	code, out := execVerb(t, "workbench", "prune", "gamma", "--json")
	if code != 0 {
		t.Fatalf("prune --json: %d %s", code, out)
	}
	var res struct {
		Dead struct {
			Count         int `json:"count"`
			Removed       int `json:"removed"`
			AdminPrunable int `json:"admin_prunable"`
		} `json:"dead_workbenches"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if res.Dead.Count != 2 || res.Dead.AdminPrunable != 2 || res.Dead.Removed != 0 {
		t.Fatalf("dry-run dead report = %+v\n%s", res.Dead, out)
	}
	if _, projects := execVerb(t, "projects", "--include-workbenches"); !strings.Contains(projects, "gamma-one") {
		t.Fatalf("dry-run removed a registry entry:\n%s", projects)
	}

	code, out = execVerb(t, "workbench", "prune", "gamma", "--apply", "--json")
	if code != 0 {
		t.Fatalf("prune --apply: %d %s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Dead.Removed != 2 {
		t.Fatalf("apply dead report = %+v err=%v\n%s", res.Dead, err, out)
	}
	if _, projects := execVerb(t, "projects", "--include-workbenches"); strings.Contains(projects, "gamma-one") || strings.Contains(projects, "gamma-two") {
		t.Fatalf("dead registry entries survived:\n%s", projects)
	}
	if b, _ := exec.Command("git", "-C", repo, "worktree", "list").CombinedOutput(); strings.Contains(string(b), "worktrees") {
		t.Fatalf("git worktree record survived:\n%s", b)
	}
	// Branches are kept.
	if b, _ := exec.Command("git", "-C", repo, "branch", "--list", "agent/*").CombinedOutput(); !strings.Contains(string(b), "agent/one") {
		t.Fatalf("branch must be kept:\n%s", b)
	}
}

func TestDoctorReportsAndAppliesDeadWorkbenches(t *testing.T) {
	deadWorkbenchFixture(t, "delta")

	_, out := execVerb(t, "doctor", "--json")
	var res struct {
		Dead struct {
			Count int `json:"count"`
		} `json:"dead_workbenches"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &res); err != nil || res.Dead.Count != 2 {
		t.Fatalf("doctor json dead = %+v err=%v\n%s", res.Dead, err, out)
	}
	execVerb(t, "doctor", "--apply")
	if _, projects := execVerb(t, "projects", "--include-workbenches"); strings.Contains(projects, "delta-one") {
		t.Fatalf("doctor --apply left dead entry:\n%s", projects)
	}
}

func TestWorkbenchRmCleansEntryWhenFolderAlreadyDeleted(t *testing.T) {
	repo, _ := deadWorkbenchFixture(t, "eps")
	if code, out := execVerb(t, "workbench", "rm", "one", "eps"); code != 0 {
		t.Fatalf("rm with gone folder: %d %s", code, out)
	}
	if _, projects := execVerb(t, "projects", "--include-workbenches"); strings.Contains(projects, "eps-one") {
		t.Fatalf("entry survived rm:\n%s", projects)
	}
	// Second rm: git no longer knows it, entry already gone -> still an error
	// is fine, but a re-registered dead entry with no git record is cleaned.
	_ = repo
	if code, out := execVerb(t, "workbench", "prune", "eps", "--apply"); code != 0 {
		t.Fatalf("prune after rm: %d %s", code, out)
	}
	// two (still dead) cleaned by prune; rm of an already-pruned one cleans a
	// lone registry entry.
	if _, projects := execVerb(t, "projects", "--include-workbenches"); strings.Contains(projects, "eps-two") {
		t.Fatalf("eps-two survived prune:\n%s", projects)
	}
}
