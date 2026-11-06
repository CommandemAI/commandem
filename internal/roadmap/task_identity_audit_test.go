package roadmap

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditTaskBaselineRetainsIdentityAcrossRenameAndDuplicates(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(map[bool]string{false: "rename", true: "duplicate_uncheck"}[duplicate], func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			tasks := []registry.MissionTask{{Id: "t-11111111", Title: "original"}}
			if duplicate {
				tasks = []registry.MissionTask{{Id: "t-11111111", Title: "same"}, {Id: "t-22222222", Title: "same", Done: true}}
			}
			mission := registry.Mission{Id: "m-12345678", Title: "Fixture", Status: "now", Issue: 42, Tasks: tasks}
			initialBody := UpsertTaskBlock("", tasks)
			first := Reconcile(mission, IssueSide{Title: "Fixture", Body: initialBody}, RememberedRules{}).Merged
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = \"fixture\"\n"), 0600)
			if err := registry.WriteMissions(dir, []registry.Mission{first}); err != nil {
				t.Fatal(err)
			}
			cfg, err := registry.LoadManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			local := cfg.Missions[0]
			if duplicate {
				registry.SetTaskState(&local.Tasks[1], registry.TaskStatePending)
			} else {
				local.Tasks[0].Title = "renamed"
				tasks[0].Done = true
			}
			remote := UpsertTaskBlock("", tasks)
			if strings.Contains(remote, "t-11111111") || strings.Contains(remote, "t-22222222") {
				t.Fatal("local task IDs leaked into GitHub body")
			}
			merged := Reconcile(local, IssueSide{Title: "Fixture", Body: remote}, RememberedRules{}).Merged
			if duplicate {
				if merged.Tasks[1].TaskState() != registry.TaskStatePending {
					t.Fatalf("second task uncheck reverted by first task baseline: %+v", merged.Tasks)
				}
			} else {
				if !merged.Tasks[0].Done || merged.Tasks[0].Title != "renamed" || merged.Tasks[0].Id != "t-11111111" {
					t.Fatalf("rename dropped remote completion or local identity: %+v", merged.Tasks)
				}
			}
		})
	}
}
