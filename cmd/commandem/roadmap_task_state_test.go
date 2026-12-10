package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestRoadmapRefusesRepeatedTaskStateWithoutWriting(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	for _, title := range []string{"First task", "Second task"} {
		if code, _, errOut := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha, "--add-task", title); code != 0 {
			t.Fatalf("add task: exit %d, %s", code, errOut)
		}
	}
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	root := newRootCmd()
	root.SetArgs([]string{"roadmap", "stepalpha", "--set", "1", "--expect-id", alpha,
		"--task-state", "1=done", "--task-state", "2=skip"})
	repeatErr := root.Execute()
	cfg, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	tasks := cfg.Missions[0].Tasks
	if repeatErr == nil || !strings.Contains(repeatErr.Error(), "--task-state may be specified only once") ||
		tasks[0].TaskState() != registry.TaskStatePending || tasks[1].TaskState() != registry.TaskStatePending {
		t.Fatalf("expected repeat refusal without a partial write, got states %s/%s and error %v",
			tasks[0].TaskState(), tasks[1].TaskState(), repeatErr)
	}
	if code, _, errOut := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--task-state", "1=done"); code != 0 {
		t.Fatalf("one flag must still work: exit %d, %s", code, errOut)
	}
	cfg, err = registry.LoadManifest(dir)
	if err != nil || cfg.Missions[0].Tasks[0].TaskState() != registry.TaskStateDone {
		t.Fatalf("single edit did not persist: %v", err)
	}

}
