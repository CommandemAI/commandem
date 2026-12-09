package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// The chat floor grants the chat's own roadmap lock and the lock of every
// registered project that shares this repository's git common dir. It must
// not consult `git worktree list`: a chat can plant a fake
// .git/worktrees/*/gitdir entry and make that list name a path that is not
// a registered project. Mission evidence stays out of the floor, including
// the evidence index lock. An unrelated repository's lock and policy.toml
// stay refused, even when that repository is registered.
func TestClaudeChatFloorGrantsRegisteredRoadmapLocks(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, supportDir := floorTestEnv(t)
	primary := filepath.Join(home, "Code", "proj")
	slot := filepath.Join(home, "Code", "worktrees", "proj-a")
	foreign := filepath.Join(home, "Code", "other")
	forged := filepath.Join(home, "Code", "forged")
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

	// Plant a worktree git will list and a chat could create. It is not a
	// registered project, so its roadmap lock must stay refused.
	meta := filepath.Join(primary, ".git", "worktrees", "forged")
	if err := os.MkdirAll(meta, 0o700); err != nil {
		t.Fatal(err)
	}
	sha, err := exec.Command("git", "-C", primary, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"gitdir":    filepath.Join(forged, ".git") + "\n",
		"commondir": "../..\n",
		"HEAD":      string(sha),
	} {
		if err := os.WriteFile(filepath.Join(meta, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := exec.Command("git", "-C", primary, "worktree", "list", "--porcelain").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(listed), "worktree "+forged+"\n") {
		t.Fatalf("planted worktree was not visible to git worktree list:\n%s", listed)
	}

	register := func(name, dir string) {
		t.Helper()
		projects := filepath.Join(supportDir, "projects")
		if err := os.MkdirAll(projects, 0o700); err != nil {
			t.Fatal(err)
		}
		body := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n"
		if err := os.WriteFile(filepath.Join(projects, name+".toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	register("primary", primary)
	register("slot", slot)
	register("foreign", foreign)

	lockOf := func(dir string) string {
		t.Helper()
		lock, err := registry.RoadmapLockTarget(dir)
		if err != nil {
			t.Fatal(err)
		}
		return lock + ".lck"
	}
	own, slotLock, foreignLock, forgedLock := lockOf(primary), lockOf(slot), lockOf(foreign), lockOf(forged)
	if own == slotLock || own == foreignLock || own == forgedLock || slotLock == forgedLock {
		t.Fatalf("lock hashes collided: own %s slot %s foreign %s forged %s", own, slotLock, foreignLock, forgedLock)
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
		t.Errorf("primary chat floor refused the registered worktree lock %s: %v", slotLock, err)
	}
	if err := primaryFloor.write(foreignLock); err == nil {
		t.Errorf("floor granted an unrelated repository lock %s", foreignLock)
	}
	if err := primaryFloor.write(forgedLock); err == nil {
		t.Errorf("floor granted a forged worktree lock %s", forgedLock)
	}
	workbenchFloor := floor(slot)
	if err := workbenchFloor.write(own); err != nil {
		t.Errorf("workbench chat floor refused the primary roadmap lock %s: %v", own, err)
	}

	missionID := filepath.Join(supportDir, "missions", "m-001abced")
	evidenceLock := filepath.Join(missionID, "evidence", "index.json.lck")
	if err := os.MkdirAll(filepath.Dir(evidenceLock), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := floorCovers(primaryFloor.p, missionID); err == nil {
		t.Errorf("floor grants mkdir of the mission directory %s", missionID)
	}
	if err := primaryFloor.write(evidenceLock); err == nil {
		t.Errorf("floor granted the mission evidence lock %s", evidenceLock)
	}
	if err := primaryFloor.write(filepath.Join(supportDir, "policy.toml")); err == nil {
		t.Error("floor granted policy.toml")
	}
}
