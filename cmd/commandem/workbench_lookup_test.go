package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func lookupFixtureGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=fixture", "GIT_COMMITTER_NAME=fixture",
		"GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("fixture Git %v: %v\n%s", args, err, output)
	}
}

func lookupFixtureRepo(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "primary repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	lookupFixtureGit(t, repo, "init", "-q", "-b", "main")
	lookupFixtureCommit(t, repo, "base.txt")
	target := filepath.Join(root, "selected worktree")
	lookupFixtureGit(t, repo, "worktree", "add", "-q", target, "-b", "agent/codex-target")
	for _, peer := range []string{"peer-one", "peer-two", "codex-target-extra"} {
		lookupFixtureGit(t, repo, "worktree", "add", "-q", filepath.Join(root, peer), "-b", "agent/"+peer)
	}
	return repo, target
}

func lookupFixtureCommit(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("local fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lookupFixtureGit(t, dir, "add", name)
	lookupFixtureGit(t, dir, "commit", "-q", "-m", "test: add local fixture")
}

func lookupTrace(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "git-trace.jsonl")
	t.Setenv("GIT_TRACE2_EVENT", path)
	t.Setenv("GIT_OPTIONAL_LOCKS", "0")
	return path
}

func lookupGitCalls(t *testing.T, path string) int {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	calls := 0
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var event struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event.Event == "start" {
			calls++
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return calls
}

func TestWorkbenchLookupTargetDoesNotEnumeratePeers(t *testing.T) {
	repo, target := lookupFixtureRepo(t)
	trace := lookupTrace(t)
	state, code := workbenchState(repo, "Codex Target")
	if code != 0 || state == nil || state.Dir != target || state.Agent != "codex-target" || state.Branch != "agent/codex-target" || state.Trunk != "main" {
		t.Fatalf("wrong selected workbench: state=%+v code=%d", state, code)
	}
	if calls := lookupGitCalls(t, trace); calls != 4 {
		t.Fatalf("target resolution launched %d Git processes, want 4 without observing unrelated workbenches", calls)
	}
}

func TestWorkbenchLookupFullListRetainsFanout(t *testing.T) {
	repo, _ := lookupFixtureRepo(t)
	trace := lookupTrace(t)
	states, err := workbench.List(repo)
	if err != nil || len(states) != 4 {
		t.Fatalf("full listing: count=%d error=%v", len(states), err)
	}
	if calls := lookupGitCalls(t, trace); calls != 10 {
		t.Fatalf("full listing launched %d Git processes, want 10", calls)
	}
}

// TestWorkbenchListJSONReportsMissingEntryAndPath: `workbench ls --json`
// must surface a workbench whose directory was removed out from under git
// (List's Missing field) as "missing":true WITH its path still populated,
// so a caller (the menubar, or a human) can suggest `git worktree prune`
// without a second lookup -- and it must do so alongside the still-healthy
// peers, not instead of them.
func TestWorkbenchListJSONReportsMissingEntryAndPath(t *testing.T) {
	repo, target := lookupFixtureRepo(t)
	goneDir := filepath.Join(filepath.Dir(target), "codex-target-extra")
	if err := os.RemoveAll(goneDir); err != nil {
		t.Fatal(err)
	}

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := workbenchList("Primary", repo, true)
	w.Close()
	os.Stdout = old
	var buf strings.Builder
	io.Copy(&buf, r)

	if code != 0 {
		t.Fatalf("workbenchList exited %d, want 0 (one missing entry must not fail the verb)", code)
	}
	type listEntry struct {
		Agent   string `json:"agent"`
		Dir     string `json:"dir"`
		Missing bool   `json:"missing"`
	}
	var payload struct {
		Workbenches []listEntry `json:"workbenches"`
	}
	if err := json.Unmarshal([]byte(buf.String()), &payload); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	byAgent := map[string]listEntry{}
	for _, item := range payload.Workbenches {
		byAgent[item.Agent] = item
	}
	if len(byAgent) != 4 {
		t.Fatalf("want all 4 workbenches reported (3 healthy + 1 missing), got %+v", payload.Workbenches)
	}
	gone, ok := byAgent["codex-target-extra"]
	if !ok || !gone.Missing || gone.Dir != goneDir {
		t.Fatalf("missing entry must report missing=true with its path, got %+v (present=%v)", gone, ok)
	}
	healthy, ok := byAgent["codex-target"]
	if !ok || healthy.Missing || healthy.Dir != target {
		t.Fatalf("a healthy peer must still be reported, unaffected, got %+v (present=%v)", healthy, ok)
	}
}

func TestWorkbenchLookupDirtyAndDivergedTargetsPreserveSafety(t *testing.T) {
	t.Run("dirty", func(t *testing.T) {
		repo, target := lookupFixtureRepo(t)
		if err := os.WriteFile(filepath.Join(target, "uncommitted.txt"), []byte("preserve me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		state, code := workbenchState(repo, "codex-target")
		if code != 0 || state == nil || !state.Dirty {
			t.Fatalf("dirty target was not observed: %+v / %d", state, code)
		}
		if _, err := workbench.DecideLand(*state); err == nil {
			t.Fatal("dirty target must still refuse landing")
		}
	})
	t.Run("diverged", func(t *testing.T) {
		repo, target := lookupFixtureRepo(t)
		lookupFixtureCommit(t, target, "agent.txt")
		lookupFixtureCommit(t, repo, "primary.txt")
		state, code := workbenchState(repo, "codex-target")
		if code != 0 || state == nil || state.Dirty || state.Ahead != 1 || state.Behind != 1 {
			t.Fatalf("diverged target was not observed: %+v / %d", state, code)
		}
		action, err := workbench.DecideLand(*state)
		if err != nil || !action.Rebase || !action.FF || action.NoOp {
			t.Fatalf("existing divergence decisions changed: %+v / %v", action, err)
		}
	})
}

func TestWorkbenchLookupUsesExplicitRepository(t *testing.T) {
	first, firstTarget := lookupFixtureRepo(t)
	second, secondTarget := lookupFixtureRepo(t)
	for _, fixture := range []struct{ repo, target string }{{first, firstTarget}, {second, secondTarget}} {
		state, code := workbenchState(fixture.repo, "codex-target")
		if code != 0 || state == nil || state.Dir != fixture.target {
			t.Fatalf("target came from another repository: %+v / %d", state, code)
		}
	}
}

func TestWorkbenchLookupProjectIdentityUsesOnlySelectedTarget(t *testing.T) {
	repo, target := lookupFixtureRepo(t)
	base := registry.ProjectConfig{Name: "Fixture project", WorkingDir: repo,
		Agent: "original-agent", IconEmoji: "fixture", Tags: []string{"preserved", "local"}}
	want := base
	want.Name = workbench.ProjectFor(base.Name, "Codex Target")
	want.WorkingDir = target
	want.Agent = "Codex Target"
	trace := lookupTrace(t)
	got, err := agentWorkbenchConfig(base, "Codex Target")
	if err != nil || got == nil || !reflect.DeepEqual(*got, want) || base.Agent != "original-agent" {
		t.Fatalf("base/workbench identity changed: %+v, %v; want %+v", got, err, want)
	}
	if calls := lookupGitCalls(t, trace); calls != 4 {
		t.Fatalf("agent config launched %d Git processes, want only four selected-target calls", calls)
	}
}

func lookupStderr(t *testing.T, action func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	previous := os.Stderr
	os.Stderr = writer
	defer func() { os.Stderr = previous }()
	action()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestWorkbenchLookupMissingTargetPreservesDiagnostics(t *testing.T) {
	repo, _ := lookupFixtureRepo(t)
	trace := lookupTrace(t)
	output := lookupStderr(t, func() {
		state, code := workbenchState(repo, "missing")
		if state != nil || code != 1 {
			t.Fatalf("missing target became success: %+v / %d", state, code)
		}
	})
	if output != "commandem: no workbench for \"missing\"; create it with `commandem workbench new missing`.\n" {
		t.Fatalf("missing-target diagnostic changed: %q", output)
	}
	if calls := lookupGitCalls(t, trace); calls != 2 {
		t.Fatalf("absent target launched %d Git processes, want metadata and trunk only", calls)
	}
	_, err := agentWorkbenchConfig(registry.ProjectConfig{Name: "Fixture", WorkingDir: repo}, "missing")
	if err == nil || err.Error() != "no workbench for \"missing\"; create it with `commandem workbench new missing Fixture`" {
		t.Fatalf("agent configuration missing-target diagnostic changed: %v", err)
	}
}

func TestWorkbenchLookupMetadataErrorIsNotAbsence(t *testing.T) {
	output := lookupStderr(t, func() {
		state, code := workbenchState(t.TempDir(), "codex-target")
		if state != nil || code != 1 {
			t.Fatalf("metadata error became success: %+v / %d", state, code)
		}
	})
	if !strings.Contains(output, "commandem: git worktree list --porcelain:") || strings.Contains(output, "no workbench for") {
		t.Fatalf("metadata error was misreported as absence: %q", output)
	}
}

// TestWorkbenchBaseOutsideProjectNamesPositionalForm pins the diagnostic
// workbenchBase prints when cwd isn't inside any registered project. Project
// scoping is a trailing positional everywhere in this CLI (never --project,
// the convention TestFlagNamingConventions enforces) -- the message must not
// tell the user to pass a flag that doesn't exist.
func TestWorkbenchBaseOutsideProjectNamesPositionalForm(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	output := lookupStderr(t, func() {
		base, code := workbenchBase("")
		if base != nil || code != 2 {
			t.Fatalf("expected a miss outside any registered project: base=%+v code=%d", base, code)
		}
	})
	if strings.Contains(output, "--project") {
		t.Fatalf("diagnostic still tells the user to pass a nonexistent --project flag: %q", output)
	}
	want := "commandem: not inside a registered project; pass the project as an argument, e.g. `commandem workbench ls <project>`.\n"
	if output != want {
		t.Fatalf("diagnostic = %q, want %q", output, want)
	}
}
