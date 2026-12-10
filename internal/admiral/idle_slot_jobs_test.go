package admiral

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestIdleSlotJobOwnersUsesExactRequesterOrUniqueWorkbench(t *testing.T) {
	root := t.TempDir()
	birth := "verified start"
	pid := int64(123)
	row := func(project, address string) chatlanes.Entry {
		return chatlanes.Entry{Project: &project, Address: &address, PID: &pid, Lstart: &birth}
	}
	lanes := []chatlanes.Entry{
		row("Project", "claude@vm"),
		row("Bench", "codex@queued"),
		row("BenchShared", "claude@shared1"),
		row("BenchShared", "claude@shared2"),
		row("Project", "codex@idle"),
		row("Project", "claude@bench-vm"),
	}
	boardDir := filepath.Join(root, "board-workbench")
	session := "current-session"
	lanes[len(lanes)-1].SessionID = &session
	board := &squadron.Squadron{Members: []squadron.Member{
		{ChatAddress: "claude@bench-vm", SessionID: session, WorkbenchDir: boardDir},
		{ChatAddress: "codex@idle", SessionID: "old-session", WorkbenchDir: boardDir},
	}}
	workbenches := map[string]string{
		"Bench": filepath.Join(root, "bench"), "BenchShared": filepath.Join(root, "shared"),
	}
	jobs := []buildslot.Job{
		{State: buildslot.JobRunning, NotifyAddress: "claude@vm", NotifyProject: "Project"},
		{State: buildslot.JobQueued, CWD: filepath.Join(workbenches["Bench"], "menubar")},
		{State: buildslot.JobRunning, CWD: workbenches["BenchShared"]},
		{State: buildslot.JobDone, NotifyAddress: "codex@idle", NotifyProject: "Project"},
		{State: buildslot.JobRunning, NotifyAddress: "codex@idle", NotifyProject: "Other"},
		{State: buildslot.JobRunning, CWD: workbenches["Bench"] + "-other"},
		{State: buildslot.JobRunning, CWD: boardDir},
	}
	owners := IdleSlotJobOwners(jobs, lanes, []*squadron.Squadron{board}, workbenches, func(int, string) bool { return true })
	want := map[string]bool{"claude@vm": true, "codex@queued": true, "claude@bench-vm": true}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("job owners = %v, want %v", owners, want)
	}
}
