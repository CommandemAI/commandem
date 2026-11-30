package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/workbench"
)

// The list and land wiring may move, but the verb's bytes and exit status are
// a compatibility contract. Normalize fixture-specific paths and timestamps.
func TestWorkbenchOutputGolden(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "fixture")
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	dir := wbpruneWorktree(repo, "fixture", "codex")
	at := time.Now()
	timeText := at.Local().Format("15:04:05")
	check := func(wantCode int, want string, args ...string) {
		t.Helper()
		code, out := execVerb(t, append([]string{"workbench"}, args...)...)
		encodedDir, err := json.Marshal(dir)
		if err != nil {
			t.Fatal(err)
		}
		out = strings.NewReplacer(string(encodedDir), `"<DIR>"`, dir, "<DIR>",
			filepath.ToSlash(dir), "<DIR>", timeText, "<TIME>").Replace(out)
		if code != wantCode || out != want {
			t.Errorf("workbench %v: exit %d, want %d\noutput:\n%s\nwant:\n%s", args, code, wantCode, out, want)
		}
	}

	check(0, "No agent workbenches. Create one with `commandem workbench new <agent>`.\n", "ls", "fixture")
	check(0, "{\n  \"project\": \"fixture\",\n  \"workbenches\": []\n}\n", "ls", "fixture", "--json")
	if code, out := execVerb(t, "workbench", "new", "codex", "fixture"); code != 0 {
		t.Fatalf("new codex: %d %s", code, out)
	}
	// `new` writes a lease now; this golden models a legacy lease-less slot.
	if code, out := execVerb(t, "workbench", "take", "--release", "codex", "fixture"); code != 0 {
		t.Fatalf("release codex: %d %s", code, out)
	}
	if err := reservationStore("fixture").Save([]workbench.Reservation{{Slot: "codex", PID: 42, At: at}}); err != nil {
		t.Fatal(err)
	}
	if _, err := workbenchEnvStore().Ensure("fixture", "codex", dir, 2); err != nil {
		t.Fatal(err)
	}

	// Owner decision 2026-11-30: a clean lease-less slot is free (landed);
	// the owner stays unknown because none is recorded.
	check(0, "codex          agent/codex      in sync with main; reserved by pid 42 since <TIME>\n"+
		"               <DIR>\n"+
		"               ports 41000-41001\n"+
		"               owner: unknown  state: landed\n", "ls", "fixture")
	check(0, `{
  "project": "fixture",
  "workbenches": [
    {
      "agent": "codex",
      "branch": "agent/codex",
      "dir": "<DIR>",
      "trunk": "main",
      "dirty": false,
      "ahead": 0,
      "behind": 0,
      "summary": "in sync with main",
      "reserved": "reserved by pid 42 since <TIME>",
      "ports": {
        "start": 41000,
        "count": 2
      },
      "owner": null,
      "task": "",
      "state": "landed",
      "age_seconds": null
    }
  ]
}
`, "list", "fixture", "--json")

	const inSync = "commandem: agent/codex is already in sync with main; nothing to land.\n"
	check(0, inSync, "land", "codex", "fixture", "--push")
	scratch := filepath.Join(dir, "scratch.txt")
	if err := os.WriteFile(scratch, []byte("unfinished\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(1, "commandem: agent/codex has uncommitted changes; commit them in <DIR> first (land never stashes your work)\n",
		"land", "codex", "fixture", "--rm")
	if err := os.Remove(scratch); err != nil {
		t.Fatal(err)
	}
	check(0, inSync+"commandem: removed workbench \"fixture-codex\" (agent/codex) after landing.\n",
		"land", "codex", "fixture", "--rm")
	check(1, "commandem: no workbench for \"codex\"; create it with `commandem workbench new codex`.\n",
		"land", "codex", "fixture")
}
