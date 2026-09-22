package e2e

// End-to-end checks for the app-first roadmap<->GitHub sync, driven through
// the real binary against a FAKE `gh` on PATH (harness doctrine: hermetic, no
// real network -- the fake records every invocation and serves canned issue
// state). Covers: --promote rendering [[mission.task]] items as a GitHub task
// list, --sync pulling GitHub-side checkbox edits while the Mission is untouched,
// the app-wins push when both sides changed, done -> close push-through, the
// fire-and-forget auto-sync a mutation spawns, and offline tolerance.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGH installs a fake `gh` into its own PATH dir. It appends every
// invocation to log.txt ("=== <verb> <sub>" + one ARG<...> line per arg),
// writes any --body value byte-exact to last_body, serves view.json for
// `issue view`, echoes a fixed issue URL for `issue create`, and fails every
// call when FAKE_GH_FAIL=1.
func fakeGH(t *testing.T) (dir string, env []string) {
	t.Helper()
	dir = t.TempDir()
	script := `#!/bin/sh
verb="$1 $2"
{ printf '=== %s\n' "$verb"; for a in "$@"; do printf 'ARG<%s>\n' "$a"; done; } >> "$FAKE_GH_DIR/log.txt"
prev=""
for a in "$@"; do
  if [ "$prev" = "--body" ]; then printf '%s' "$a" > "$FAKE_GH_DIR/last_body"; fi
  prev="$a"
done
if [ "$FAKE_GH_FAIL" = "1" ]; then exit 1; fi
case "$verb" in
  "issue create") echo "https://github.com/example-org/private-repo/issues/7" ;;
  "issue view") cat "$FAKE_GH_DIR/view.json" ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env = []string{
		"PATH=" + dir + ":" + os.Getenv("PATH"),
		"FAKE_GH_DIR=" + dir,
	}
	return dir, env
}

func readFileOr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// roadmapJSON decodes the slice of `roadmap <p> --json` these checks assert on.
type roadmapJSON struct {
	Missions []struct {
		Title    string `json:"title"`
		Status   string `json:"status"`
		Issue    int    `json:"issue"`
		SyncHash string `json:"sync_hash"`
		Tasks    []struct {
			Title string `json:"title"`
			Done  bool   `json:"done"`
			State string `json:"state"`
		} `json:"tasks"`
	} `json:"missions"`
}

func (c *cli) roadmapState(t *testing.T, project string) roadmapJSON {
	t.Helper()
	out, stderr, code := c.runEnv([]string{"COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}, "roadmap", project, "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var v roadmapJSON
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("parse roadmap json: %v\n%s", err, out)
	}
	return v
}

func TestRoadmapGitHubSync(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	ghDir, ghEnv := fakeGH(t)
	noAuto := append([]string{"COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}, ghEnv...)

	// Author a phase with a checklist spanning the beyond-checkbox states.
	for _, args := range [][]string{
		{"roadmap", "alpha", "--add", "Ship sync", "--status", "now"},
		{"roadmap", "alpha", "--set", "1", "--add-task", "write the parser"},
		{"roadmap", "alpha", "--set", "1", "--add-task", "ship the writer"},
		{"roadmap", "alpha", "--set", "1", "--task-state", "2=ask"},
	} {
		if _, stderr, code := c.run(args...); code != 0 {
			t.Fatalf("%v exit %d: %s", args, code, stderr)
		}
	}

	// --promote renders the tasks as a GitHub task list in the issue body and
	// stamps the sync fingerprint next to the link.
	out, stderr, code := c.runEnv(ghEnv, "roadmap", "alpha", "--promote", "1", "--yes")
	if code != 0 {
		t.Fatalf("promote exit %d: %s\n%s", code, out, stderr)
	}
	if !strings.Contains(out, "issue #7") {
		t.Fatalf("promote did not link issue #7:\n%s", out)
	}
	body := readFileOr(t, filepath.Join(ghDir, "last_body"))
	for _, want := range []string{
		"- [ ] write the parser",
		"- [ ] ship the writer <!-- commandem:ask -->",
		"Commandem roadmap Mission (status: now).",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("promoted issue body missing %q:\n%s", want, body)
		}
	}
	manifest := readFileOr(t, filepath.Join(dir, "commandem.toml"))
	if !strings.Contains(manifest, "issue = 7") || !strings.Contains(manifest, "sync_hash = ") {
		t.Errorf("manifest missing issue link or sync stamp:\n%s", manifest)
	}

	// GitHub-side checkbox edit pulls back while the phase is untouched: serve
	// the promoted body with "write the parser" checked.
	writeView := func(state, issueBody string) {
		t.Helper()
		j, _ := json.Marshal(map[string]string{"state": state, "title": "Ship sync", "body": issueBody})
		writeF(t, filepath.Join(ghDir, "view.json"), string(j))
	}
	writeView("OPEN", strings.Replace(body, "- [ ] write the parser", "- [x] write the parser", 1))
	out, stderr, code = c.runEnv(ghEnv, "roadmap", "alpha", "--sync")
	if code != 0 {
		t.Fatalf("sync exit %d: %s\n%s", code, out, stderr)
	}
	if !strings.Contains(out, "task states from #7") {
		t.Errorf("sync did not pull the checkbox edit:\n%s", out)
	}
	st := c.roadmapState(t, "alpha")
	if len(st.Missions) != 1 || len(st.Missions[0].Tasks) != 2 {
		t.Fatalf("unexpected roadmap shape: %+v", st)
	}
	if !st.Missions[0].Tasks[0].Done {
		t.Errorf("GitHub-side check not reflected locally: %+v", st.Missions[0].Tasks[0])
	}
	if st.Missions[0].Tasks[1].State != "ask" {
		t.Errorf("ask state lost in the round-trip: %+v", st.Missions[0].Tasks[1])
	}

	// App-wins conflict: the app marks task 2 done while GitHub tries to
	// uncheck task 1. The push rewrites the issue from local state.
	if _, stderr, code := c.runEnv(noAuto, "roadmap", "alpha", "--set", "1", "--task-state", "2=done"); code != 0 {
		t.Fatalf("task-state exit %d: %s", code, stderr)
	}
	writeView("OPEN", body) // GitHub side: both boxes unchecked again
	out, _, code = c.runEnv(ghEnv, "roadmap", "alpha", "--sync")
	if code != 0 || !strings.Contains(out, "pushed to #7") {
		t.Fatalf("app-wins push missing (exit %d):\n%s", code, out)
	}
	pushed := readFileOr(t, filepath.Join(ghDir, "last_body"))
	for _, want := range []string{"- [x] write the parser", "- [x] ship the writer"} {
		if !strings.Contains(pushed, want) {
			t.Errorf("pushed body missing %q (app must win):\n%s", want, pushed)
		}
	}
	st = c.roadmapState(t, "alpha")
	if !st.Missions[0].Tasks[0].Done || !st.Missions[0].Tasks[1].Done {
		t.Errorf("GitHub-side revert overrode local state: %+v", st.Missions[0].Tasks)
	}

	// Marking the phase done pushes through and closes the issue.
	if _, stderr, code := c.runEnv(noAuto, "roadmap", "alpha", "--set", "1", "--status", "done"); code != 0 {
		t.Fatalf("status done exit %d: %s", code, stderr)
	}
	out, _, code = c.runEnv(ghEnv, "roadmap", "alpha", "--sync")
	if code != 0 || !strings.Contains(out, "closed it") {
		t.Fatalf("done phase did not close the issue (exit %d):\n%s", code, out)
	}
	if !strings.Contains(readFileOr(t, filepath.Join(ghDir, "log.txt")), "=== issue close") {
		t.Error("gh issue close was never invoked")
	}

	// Offline tolerance: every gh call failing must degrade to a quiet no-op
	// (exit 0), never an error, and leave local state untouched.
	before := readFileOr(t, filepath.Join(dir, "commandem.toml"))
	out, stderr, code = c.runEnv(append([]string{"FAKE_GH_FAIL=1"}, ghEnv...), "roadmap", "alpha", "--sync")
	if code != 0 {
		t.Fatalf("offline sync must exit 0, got %d:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "skipped") || !strings.Contains(out, "Nothing synced") {
		t.Errorf("offline sync not reported honestly:\nout=%s\nstderr=%s", out, stderr)
	}
	if after := readFileOr(t, filepath.Join(dir, "commandem.toml")); after != before {
		t.Error("offline sync mutated local state")
	}
}

// A roadmap mutation opportunistically spawns a DETACHED fire-and-forget sync
// (no daemon): the parent returns immediately and a background child pushes
// the edit through to the linked issue. Proven end-to-end by watching the fake
// gh's log for the child's `issue edit`.
func TestRoadmapAutoSyncAfterMutation(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("beta")
	ghDir, ghEnv := fakeGH(t)

	for _, args := range [][]string{
		{"roadmap", "beta", "--add", "Auto phase", "--status", "now"},
		{"roadmap", "beta", "--set", "1", "--add-task", "one"},
	} {
		if _, stderr, code := c.run(args...); code != 0 {
			t.Fatalf("%v exit %d: %s", args, code, stderr)
		}
	}
	if out, stderr, code := c.runEnv(ghEnv, "roadmap", "beta", "--promote", "1", "--yes"); code != 0 {
		t.Fatalf("promote exit %d: %s\n%s", code, out, stderr)
	}
	// The issue the child will fetch: open, mirroring the promoted body.
	bodyBytes := readFileOr(t, filepath.Join(ghDir, "last_body"))
	j, _ := json.Marshal(map[string]string{"state": "OPEN", "title": "Auto phase", "body": bodyBytes})
	writeF(t, filepath.Join(ghDir, "view.json"), string(j))
	if err := os.WriteFile(filepath.Join(ghDir, "log.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	// The mutation (fake gh on PATH, auto-sync NOT disabled) must return
	// immediately and spawn the detached child.
	start := time.Now()
	if _, stderr, code := c.runEnv(ghEnv, "roadmap", "beta", "--set", "1", "--toggle-task", "1"); code != 0 {
		t.Fatalf("mutation exit %d: %s", code, stderr)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("mutation blocked on the sync (%v); it must be fire-and-forget", d)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		log, _ := os.ReadFile(filepath.Join(ghDir, "log.txt"))
		if strings.Contains(string(log), "=== issue edit") {
			if !strings.Contains(string(log), "- [x] one") {
				t.Errorf("auto-synced body did not carry the toggled task:\n%s", log)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("detached auto-sync never edited the issue; fake gh log:\n%s", log)
		}
		time.Sleep(150 * time.Millisecond)
	}
}
