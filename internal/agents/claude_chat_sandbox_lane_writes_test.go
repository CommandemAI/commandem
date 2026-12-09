package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Since the chat floor stopped granting the whole support directory
// (7e04489e6), two writes inside a chat fail. The roadmap verb locks
// RoadmapLockTarget of the named project's registered directory, while the
// floor grants only the chat workspace's lock file, so a primary chat cannot
// open a linked worktree's lock and a workbench chat cannot open the
// primary's. Landing review receipts mkdir missions/<id>/evidence and lock
// index.json.lck there, and that tree is not in the lane-store grant list.
// orchestration/evidence is a different directory. An unrelated repository's
// lock and policy.toml must stay refused, or the check cannot tell a widened
// floor from the support root coming back.
func TestClaudeChatFloorGrantsMissionEvidenceAndRepoRoadmapLocks(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, support := floorTestEnv(t)
	primary := filepath.Join(home, "Code", "proj")
	slot := filepath.Join(home, "Code", "worktrees", "proj-a")
	foreign := filepath.Join(home, "Code", "other")
	for _, dir := range []string{primary, foreign} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git(primary, "init", "-q", "-b", "main")
	git(primary, "commit", "-q", "--allow-empty", "-m", "init")
	git(primary, "worktree", "add", "-q", "-b", "agent/a", slot)
	git(foreign, "init", "-q", "-b", "main")

	lockOf := func(dir string) string {
		t.Helper()
		lock, err := registry.RoadmapLockTarget(dir)
		if err != nil {
			t.Fatal(err)
		}
		return lock + ".lck"
	}
	own, slotLock, foreignLock := lockOf(primary), lockOf(slot), lockOf(foreign)
	if own == slotLock || own == foreignLock {
		t.Fatalf("lock hashes collided: own %s slot %s foreign %s", own, slotLock, foreignLock)
	}

	floor := func(work string) floorProbe {
		t.Helper()
		return newFloorProbe(t, prepareFloor(t, ChatOpts{WorkingDir: work, Mode: "default"}))
	}
	primaryFloor := floor(primary)
	if err := primaryFloor.write(own); err != nil {
		t.Errorf("floor refused its own roadmap lock %s: %v", own, err)
	}
	if err := primaryFloor.write(slotLock); err != nil {
		t.Errorf("primary chat floor refused the linked worktree lock %s: %v", slotLock, err)
	}
	if err := primaryFloor.write(foreignLock); err == nil {
		t.Errorf("floor granted an unrelated repository lock %s", foreignLock)
	}
	workbenchFloor := floor(slot)
	if err := workbenchFloor.write(own); err != nil {
		t.Errorf("workbench chat floor refused the primary roadmap lock %s: %v", own, err)
	}

	missionID := filepath.Join(support, "missions", "m-001abced")
	evidenceLock := filepath.Join(missionID, "evidence", "index.json.lck")
	if err := os.MkdirAll(filepath.Dir(evidenceLock), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := floorCovers(primaryFloor.p, missionID); err != nil {
		t.Errorf("floor does not grant mkdir of the mission directory: %v", err)
	}
	if err := primaryFloor.write(evidenceLock); err != nil {
		t.Errorf("floor refused the mission evidence lock %s: %v", evidenceLock, err)
	}
	if err := primaryFloor.write(filepath.Join(support, "policy.toml")); err == nil {
		t.Error("floor granted policy.toml")
	}
}
