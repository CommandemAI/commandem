package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func takeJSON(t *testing.T, provider, project string) (int, map[string]any) {
	t.Helper()
	code, out := execVerb(t, "workbench", "take", provider, project, "--json")
	var res struct {
		Take map[string]any `json:"take"`
	}
	if code == 0 {
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("take json: %v\n%s", err, out)
		}
	}
	return code, res.Take
}

func TestWorkbenchTakeCreatesUpToPoolThenReuses(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "pool")
	if code, out := execVerb(t, "prefs", "--set", "workbench_pool_size", "2"); code != 0 {
		t.Fatalf("prefs: %d %s", code, out)
	}

	code, a := takeJSON(t, "claude", "pool")
	if code != 0 || a["agent"] != "claude-1" || a["created"] != true {
		t.Fatalf("first take = %d %+v", code, a)
	}
	// Slot 1 is free again (clean, landed, nobody inside): reuse, no new slot.
	code, b := takeJSON(t, "claude", "pool")
	if code != 0 || b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("second take must reuse claude-1: %d %+v", code, b)
	}
	want, _ := filepath.EvalSymlinks(wbpruneWorktree(repo, "pool", "claude-1"))
	got, _ := filepath.EvalSymlinks(b["dir"].(string))
	if got != want {
		t.Fatalf("dir = %v want %s", b["dir"], want)
	}

	// Dirty slot 1 -> take creates slot 2.
	if err := os.WriteFile(filepath.Join(b["dir"].(string), "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, c := takeJSON(t, "claude", "pool")
	if code != 0 || c["agent"] != "claude-2" || c["created"] != true {
		t.Fatalf("third take = %d %+v", code, c)
	}
	// Dirty slot 2 as well -> pool exhausted, refused, nothing created.
	if err := os.WriteFile(filepath.Join(c["dir"].(string), "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "workbench", "take", "claude", "pool")
	if code == 0 || !strings.Contains(out, "uncommitted") {
		t.Fatalf("exhausted pool must refuse with reasons: %d %s", code, out)
	}
	if _, err := os.Stat(wbpruneWorktree(repo, "pool", "claude-3")); err == nil {
		t.Fatal("pool cap exceeded")
	}
	// Another provider has its own pool.
	if code, d := takeJSON(t, "codex", "pool"); code != 0 || d["agent"] != "codex-1" {
		t.Fatalf("codex take = %d %+v", code, d)
	}
}

func TestWorkbenchTakeBringsFreeSlotToTrunkAndSkipsUnlanded(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "trunky")
	_, a := takeJSON(t, "claude", "trunky")
	dir := a["dir"].(string)

	// Trunk advances while the slot sits idle.
	if err := os.WriteFile(filepath.Join(repo, "next.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, repo, nil, "add", "-A")
	wbpruneGit(t, repo, nil, "commit", "-q", "-m", "next")
	code, b := takeJSON(t, "claude", "trunky")
	if code != 0 || b["agent"] != "claude-1" {
		t.Fatalf("take = %d %+v", code, b)
	}
	if _, err := os.Stat(filepath.Join(dir, "next.txt")); err != nil {
		t.Fatalf("free slot was not brought to trunk: %v", err)
	}

	// An unlanded commit makes the slot not free; take goes to claude-2.
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("m"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, dir, nil, "add", "-A")
	wbpruneGit(t, dir, nil, "commit", "-q", "-m", "mine")
	code, c := takeJSON(t, "claude", "trunky")
	if code != 0 || c["agent"] != "claude-2" {
		t.Fatalf("take with unlanded slot 1 = %d %+v", code, c)
	}
}
