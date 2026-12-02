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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// fakeGH installs a fake `gh` into its own PATH dir. It appends every
// invocation to log.txt ("=== <verb> <sub>", one ARG<...> line per arg, then
// a terminating "=== end" so a reader can tell a complete entry from one
// still being written),
// writes any --body value byte-exact to last_body, serves view.json for
// `issue view`, echoes a fixed issue URL for `issue create`, and fails every
// call when FAKE_GH_FAIL=1.
func fakeGH(t *testing.T) (dir string, env []string) {
	t.Helper()
	dir = t.TempDir()
	script := `#!/bin/sh
verb="$1 $2"
{ printf '=== %s\n' "$verb"; for a in "$@"; do printf 'ARG<%s>\n' "$a"; done; printf '=== end\n'; } >> "$FAKE_GH_DIR/log.txt"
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

type taskIDMigrationJSON struct {
	Action string `json:"action"`
	Report struct {
		TaskCount    int    `json:"task_count"`
		MissionCount int    `json:"mission_count"`
		Digest       string `json:"digest"`
		Assignments  []struct {
			MissionIndex int    `json:"mission_index"`
			MissionID    string `json:"mission_id"`
			TaskIndex    int    `json:"task_index"`
			TaskID       string `json:"task_id"`
		} `json:"assignments"`
	} `json:"report"`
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
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	ghDir, ghEnv := fakeGH(t)
	noAuto := append([]string{"COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}, ghEnv...)

	// Author a phase with a checklist spanning the beyond-checkbox states.
	for _, args := range [][]string{
		{"roadmap", "alpha", "--add", "Ship sync", "--status", "now"},
		{"roadmap", "alpha", "--set", "1", "--add-task", "write the parser"},
		{"roadmap", "alpha", "--set", "1", "--add-task", "ship the writer"},
		{"roadmap", "alpha", "--set", "1", "--task-note", "2=Confirm the writer is ready to ship."},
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
	// 2372d234 (field-level three-way merge) reworded this progress line from
	// "task states from #N" to "merged GitHub-side edits from #N"; the state
	// assertions below are what prove the checkbox edit was actually pulled.
	if !strings.Contains(out, "merged GitHub-side edits from #7") {
		t.Errorf("sync did not report pulling the checkbox edit:\n%s", out)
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

func TestRoadmapTaskIDMigrationIsDryRunFirstAndContentFree(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("TaskIDs")
	path := filepath.Join(dir, registry.ManifestName)
	// The registered display name and manifest name can differ in case.
	writeF(t, path, "name = \"taskids\"\n")
	legacy := registry.Roadmap{Missions: []registry.Mission{{
		Id: "m-1234abcd", Title: "Legacy checklist", Status: "now",
		Tasks: []registry.MissionTask{{Title: "private task text"}, {Title: "second private task"}},
	}}}
	if err := registry.WriteRoadmap(dir, legacy); err != nil {
		t.Fatal(err)
	}
	before := readFileOr(t, path)
	if _, stderr, code := c.run("roadmap", "IDs", "--migrate-task-ids", "--json"); code != 2 || !strings.Contains(stderr, "exact project name") {
		t.Fatalf("fuzzy migration target = exit %d stderr=%s", code, stderr)
	}

	workbenchManifest := filepath.Join(c.gitRepo("TaskIDs-codex-1"), registry.ManifestName)
	workbenchBefore := readFileOr(t, workbenchManifest)
	out, stderr, code := c.run("roadmap", "TaskIDs", "--migrate-task-ids", "--json")
	if code != 0 {
		t.Fatalf("preview exit %d: %s", code, stderr)
	}
	if after := readFileOr(t, path); after != before {
		t.Fatal("task-id preview wrote the manifest")
	}
	if strings.Contains(out, "private task text") || strings.Contains(out, "second private task") {
		t.Fatalf("preview leaked task text: %s", out)
	}
	var preview taskIDMigrationJSON
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Action != "preview" || preview.Report.TaskCount != 2 || preview.Report.MissionCount != 1 || len(preview.Report.Assignments) != 2 || !strings.HasPrefix(preview.Report.Digest, "sha256:") {
		t.Fatalf("preview = %+v", preview)
	}

	out, stderr, code = c.run("roadmap", "TaskIDs", "--migrate-task-ids", "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply exit %d: %s", code, stderr)
	}
	if after := readFileOr(t, workbenchManifest); after != workbenchBefore {
		t.Fatal("task-id migration wrote the workbench manifest")
	}
	var applied taskIDMigrationJSON
	if err := json.Unmarshal([]byte(out), &applied); err != nil {
		t.Fatal(err)
	}
	if applied.Action != "apply" || applied.Report.Digest != preview.Report.Digest || len(applied.Report.Assignments) != len(preview.Report.Assignments) {
		t.Fatalf("apply did not consume the exact preview: %+v", applied)
	}
	for i := range preview.Report.Assignments {
		if applied.Report.Assignments[i] != preview.Report.Assignments[i] {
			t.Fatalf("apply assignment %d = %+v, want %+v", i, applied.Report.Assignments[i], preview.Report.Assignments[i])
		}
	}
	cfg, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions[0].Tasks) != 2 || cfg.Missions[0].Tasks[0].Id != preview.Report.Assignments[0].TaskID || cfg.Missions[0].Tasks[1].Id != preview.Report.Assignments[1].TaskID {
		t.Fatalf("persisted task ids = %+v", cfg.Missions[0].Tasks)
	}

	out, stderr, code = c.run("roadmap", "TaskIDs", "--migrate-task-ids", "--json")
	if code != 0 || !strings.Contains(out, `"task_count": 0`) {
		t.Fatalf("repeat preview = exit %d stderr=%s out=%s", code, stderr, out)
	}

	firstID, secondID := cfg.Missions[0].Tasks[0].Id, cfg.Missions[0].Tasks[1].Id
	if _, stderr, code = c.run("roadmap", "TaskIDs", "--set", "1", "--add-task", "third private task", "--json"); code != 0 {
		t.Fatalf("direct task edit exit %d: %s", code, stderr)
	}
	cfg, err = registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions[0].Tasks) != 3 || cfg.Missions[0].Tasks[0].Id != firstID || cfg.Missions[0].Tasks[1].Id != secondID || !strings.HasPrefix(cfg.Missions[0].Tasks[2].Id, "t-") {
		t.Fatalf("direct task edit did not preserve/backfill identities: %+v", cfg.Missions[0].Tasks)
	}
}

// A roadmap mutation opportunistically spawns a DETACHED fire-and-forget sync
// (no daemon): the parent returns immediately and a background child pushes
// the edit through to the linked issue. Proven end-to-end by watching the fake
// gh's log for the child's `issue edit`.
func TestRoadmapAutoSyncAfterMutation(t *testing.T) {
	t.Parallel()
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
		// Each fake gh entry is written by several printf calls, so a poll can
		// land between the header and the --body ARG (seen once under the full
		// pre-push suite, 2026-10-20). Only judge a COMPLETE edit entry: one
		// whose terminating "=== end" marker has been written.
		if i := strings.Index(string(log), "=== issue edit"); i >= 0 && strings.Contains(string(log)[i:], "=== end") {
			if !strings.Contains(string(log), "- [x] one") {
				t.Errorf("auto-synced body did not carry the toggled task:\n%s", log)
			}
			// The detached child keeps writing after the edit (its sync stamp in
			// the project manifest). Returning now let t.TempDir cleanup race it
			// ("directory not empty", seen once the e2e cases ran in parallel,
			// 2026-10-20), so wait until the stamp lands and the project dir is
			// quiet before returning.
			waitForAutoSyncChildQuiet(t, filepath.Join(c.home, "Code", "beta"), deadline)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("detached auto-sync never edited the issue; fake gh log:\n%s", log)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// waitForAutoSyncChildQuiet waits until the detached sync child has written
// its stamp (synced_at) into the project manifest and the project directory
// has stopped changing, so t.TempDir cleanup never races a live writer.
func waitForAutoSyncChildQuiet(t *testing.T, dir string, deadline time.Time) {
	t.Helper()
	manifest := filepath.Join(dir, "commandem.toml")
	var lastSig string
	quietSince := time.Time{}
	for {
		data, _ := os.ReadFile(manifest)
		sig := ""
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if info, err := e.Info(); err == nil {
					sig += fmt.Sprintf("%s:%d:%d;", e.Name(), info.Size(), info.ModTime().UnixNano())
				}
			}
		}
		if strings.Contains(string(data), "synced_at") {
			if sig == lastSig {
				if !quietSince.IsZero() && time.Since(quietSince) >= 500*time.Millisecond {
					return
				}
				if quietSince.IsZero() {
					quietSince = time.Now()
				}
			} else {
				quietSince = time.Time{}
			}
		}
		lastSig = sig
		if time.Now().After(deadline.Add(10 * time.Second)) {
			t.Fatalf("detached auto-sync child never finished writing %s", manifest)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
