package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/roadmapsyncstate"
)

const pruneGHFixtureEnv = "COMMANDEM_617_SNAPSHOT_GH_FIXTURE"

// The copied test executable behaves as gh only under BOTH the private fixture
// environment and exact executable basename. It bypasses TestMain after writing
// only the explicitly isolated test support root. No shell or real gh is used.
func init() {
	base := filepath.Base(os.Args[0])
	if os.Getenv(pruneGHFixtureEnv) != "1" || (base != "gh" && base != "gh.exe") {
		return
	}
	expected := []string{"issue", "view", "7", "--json", "state,title,body"}
	args := os.Args[1:]
	witness, err := os.OpenFile(os.Getenv("COMMANDEM_617_GH_WITNESS"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(90)
	}
	if err := json.NewEncoder(witness).Encode(args); err != nil {
		witness.Close()
		os.Exit(91)
	}
	if err := witness.Close(); err != nil {
		os.Exit(92)
	}
	if !reflect.DeepEqual(args, expected) {
		os.Exit(93) // Includes every edit/close/additional command.
	}
	key := "m-00000001:task_state:captured"
	if os.Getenv("COMMANDEM_617_GH_CHOICE") == "new" {
		key = "m-00000001:task_state:new"
	}
	if err := roadmapsyncstate.RememberConflict("P", key, roadmap.ConflictSideGitHub); err != nil {
		os.Exit(94)
	}
	fmt.Println(`{"state":"OPEN","title":"T","body":""}`)
	os.Exit(0)
}

func TestRoadmapSyncPruneUsesOriginallyObservedChoices(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "gh"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), bytes, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"new", "changed"} {
		t.Run(change, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv(noAutoSyncEnv, "1")
			t.Setenv("PATH", bin)
			t.Setenv(pruneGHFixtureEnv, "1")
			t.Setenv("COMMANDEM_617_GH_CHOICE", change)
			witness := filepath.Join(t.TempDir(), "gh-argv.jsonl")
			t.Setenv("COMMANDEM_617_GH_WITNESS", witness)
			wd := t.TempDir()
			manifest := filepath.Join(wd, registry.ManifestName)
			if err := os.WriteFile(manifest, []byte("name = \"P\"\nforge = \"none\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			m := registry.Mission{Id: "m-00000001", Title: "T", Status: "now", Issue: 7,
				SyncBaseline: &registry.MissionSyncBaseline{Title: "T", Status: "now"}}
			m.SyncHash = roadmap.MissionFingerprint(m)
			if err := registry.WriteRoadmap(wd, registry.Roadmap{Missions: []registry.Mission{m}}); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			const key = "m-00000001:task_state:captured"
			const otherKey = "m-00000002:task_state:other"
			if err := roadmapsyncstate.RememberConflict("P", key, roadmap.ConflictSideApp); err != nil {
				t.Fatal(err)
			}
			if err := roadmapsyncstate.RememberConflict("P", otherKey, roadmap.ConflictSideApp); err != nil {
				t.Fatal(err)
			}
			if err := roadmapsyncstate.RememberConflict("Q", key, roadmap.ConflictSideApp); err != nil {
				t.Fatal(err)
			}
			if err := roadmapsyncstate.RememberKind("P", roadmap.ConflictTaskState, roadmap.ConflictSideGitHub); err != nil {
				t.Fatal(err)
			}
			code, summary := runRoadmapSyncSummary(wd, "P", roadmapSyncFull)
			if code != 0 || summary.Linked != 1 || summary.Synced != 0 || summary.Failed != 0 {
				t.Fatalf("quiet read outcome: code=%d summary=%+v", code, summary)
			}
			calls, err := os.ReadFile(witness)
			if err != nil {
				t.Fatal(err)
			}
			var args []string
			if err := json.Unmarshal(calls, &args); err != nil {
				t.Fatalf("want exactly one complete view witness: %v", err)
			}
			if !reflect.DeepEqual(args, []string{"issue", "view", "7", "--json", "state,title,body"}) {
				t.Fatalf("unexpected gh command: %v", args)
			}
			rules := roadmapsyncstate.LoadRules("P")
			if change == "new" {
				if _, ok := rules.ByConflict[key]; ok {
					t.Error("old observed unchanged choice was not pruned")
				}
				if rules.ByConflict["m-00000001:task_state:new"] != roadmap.ConflictSideGitHub {
					t.Error("caller pruned a choice created during actual gh view")
				}
			} else if rules.ByConflict[key] != roadmap.ConflictSideGitHub {
				t.Error("caller pruned a changed choice created during actual gh view")
			}
			if rules.ByConflict[otherKey] != roadmap.ConflictSideApp ||
				rules.ByKind[roadmap.ConflictTaskState] != roadmap.ConflictSideGitHub ||
				roadmapsyncstate.LoadRules("Q").ByConflict[key] != roadmap.ConflictSideApp {
				t.Error("unrelated mission/project/kind choice changed")
			}
			after, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Error("quiet known-baseline read rewrote manifest")
			}
		})
	}
}
