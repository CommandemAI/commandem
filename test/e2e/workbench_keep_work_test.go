package e2e

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

type keptWorkbenchResult struct {
	Removed    bool   `json:"removed"`
	KeptBranch string `json:"kept_branch"`
	KeptHead   string `json:"kept_head"`
}

func TestWorkbenchKeepWorkPreservesHistoryIndexAndWorkingFiles(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	writeF(t, filepath.Join(wt, ".gitignore"), "private-cache\n")
	writeF(t, filepath.Join(wt, "ahead.txt"), "ahead commit\n")
	gitIn(t, wt, "add", ".gitignore", "ahead.txt")
	gitIn(t, wt, "commit", "-m", "ahead history")
	ahead := keepGit(t, wt, "rev-parse", "HEAD")
	trunk := keepGit(t, f.repo, "rev-parse", "main")
	gitIn(t, f.repo, "branch", "keep/codex-1-foreign", trunk)
	writeF(t, filepath.Join(wt, "layer.txt"), "staged version\n")
	gitIn(t, wt, "add", "layer.txt")
	writeF(t, filepath.Join(wt, "layer.txt"), "working version\n")
	writeF(t, filepath.Join(wt, "untracked.txt"), "untracked work\n")
	writeF(t, filepath.Join(wt, "private-cache"), "ignored fixture value\n")
	writeKeepLease(t, f, "codex-1", time.Now().Add(-time.Hour))

	out, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work", "--json")
	if code != 0 {
		t.Fatalf("keep rm = %d: %s%s", code, out, stderr)
	}
	var report struct {
		Workbench keptWorkbenchResult `json:"workbench"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("keep rm JSON = %v: %s", err, out)
	}
	kept := report.Workbench
	if !kept.Removed || !strings.HasPrefix(kept.KeptBranch, "keep/codex-1-") ||
		kept.KeptHead != keepGit(t, f.repo, "rev-parse", "refs/heads/"+kept.KeptBranch) {
		t.Fatalf("invalid kept work result: %+v", kept)
	}
	checks := map[string]string{
		kept.KeptHead + ":layer.txt":     "working version",
		kept.KeptHead + "^:layer.txt":    "staged version",
		kept.KeptHead + ":ahead.txt":     "ahead commit",
		kept.KeptHead + ":untracked.txt": "untracked work",
	}
	for object, want := range checks {
		if got := keepGit(t, f.repo, "show", object); got != want {
			t.Errorf("retained %s = %q; want %q", object, got, want)
		}
	}
	gitIn(t, f.repo, "merge-base", "--is-ancestor", ahead, kept.KeptHead)
	if out, err := exec.Command("git", "-C", f.repo, "cat-file", "-e", kept.KeptHead+":private-cache").CombinedOutput(); err == nil {
		t.Errorf("ignored fixture entered the kept commit: %s", out)
	}
	if _, err := os.Lstat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree remains after verified keep: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(f.state, "workbenches", "lease-fixture", "codex-1.json")); !os.IsNotExist(err) {
		t.Fatalf("matching lease remains after removal: %v", err)
	}
	if got := keepGit(t, f.repo, "rev-parse", "refs/heads/keep/codex-1-foreign"); got != trunk {
		t.Fatalf("foreign keep ref changed: %s", got)
	}
	if out, err := exec.Command("git", "-C", f.repo, "show-ref", "--verify", "refs/heads/agent/codex-1").CombinedOutput(); err == nil {
		t.Fatalf("original ref not removed after verified keep: %s", out)
	}
}

func TestWorkbenchKeepWorkRefusesHookFailureAndBusyDirectory(t *testing.T) {
	t.Run("failing commit hook leaves files and refs", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		head := keepGit(t, wt, "rev-parse", "HEAD")
		hook := filepath.Join(f.repo, ".git", "hooks", "pre-commit")
		writeF(t, hook, "#!/bin/sh\nprintf 'fixture keep hook refused\\n' >&2\nexit 19\n")
		if err := os.Chmod(hook, 0o700); err != nil {
			t.Fatal(err)
		}
		work := filepath.Join(wt, "retained.txt")
		writeF(t, work, "must survive\n")
		out, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work")
		if code == 0 || !strings.Contains(stderr, "fixture keep hook refused") {
			t.Fatalf("failed-hook rm = %d: %s%s", code, out, stderr)
		}
		assertKeepWorkUnchanged(t, f, work, head)
	})
	t.Run("foreign keep namespace prevents snapshot and removal", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		head := keepGit(t, wt, "rev-parse", "HEAD")
		gitIn(t, f.repo, "branch", "keep", head)
		work := filepath.Join(wt, "retained.txt")
		writeF(t, work, "must survive\n")
		out, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work")
		if code == 0 || !strings.Contains(stderr, "cannot create keep branch") {
			t.Fatalf("failed-keep-ref rm = %d: %s%s", code, out, stderr)
		}
		if got := keepGit(t, f.repo, "rev-parse", "refs/heads/keep"); got != head {
			t.Fatalf("foreign namespace ref changed: %s", got)
		}
		if got := keepGit(t, wt, "rev-parse", "HEAD"); got != head {
			t.Fatalf("workbench head changed before keep ref could be created: %s", got)
		}
		if data, err := os.ReadFile(work); err != nil || string(data) != "must survive\n" {
			t.Fatalf("work lost after failed ref creation: %q %v", data, err)
		}
	})
	t.Run("busy cwd prevents snapshot and removal", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		head := keepGit(t, wt, "rev-parse", "HEAD")
		work := filepath.Join(wt, "retained.txt")
		writeF(t, work, "must survive\n")
		hold := exec.Command("sh", "-c", "printf 'bound\\n'; exec cat")
		hold.Dir = wt
		stdin, err := hold.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := hold.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := hold.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stdin.Close(); hold.Wait() })
		if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "bound\n" {
			t.Fatalf("cwd holder not ready: %q %v", line, err)
		}
		out, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work")
		if code == 0 || !strings.Contains(stderr, "cwd of a running process") {
			t.Fatalf("busy rm = %d: %s%s", code, out, stderr)
		}
		assertKeepWorkUnchanged(t, f, work, head)
	})
}

func TestWorkbenchKeepWorkPrunePlansAndApplies(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	// Local Git display preferences must not hide unsaved files from keep-work.
	gitIn(t, f.repo, "config", "status.showUntrackedFiles", "no")
	work := filepath.Join(wt, "untracked.txt")
	writeF(t, work, "prune must preserve\n")
	run := func(extra ...string) (keptWorkbenchResult, bool) {
		t.Helper()
		args := append([]string{"workbench", "prune", "lease-fixture", "--keep-work", "--older-than=0s", "--json"}, extra...)
		out, stderr, code := f.run(t, "", nil, args...)
		if code != 0 {
			t.Fatalf("keep prune = %d: %s%s", code, out, stderr)
		}
		var report struct {
			Workbenches []struct {
				keptWorkbenchResult
				Eligible bool `json:"eligible"`
				KeepWork bool `json:"keep_work"`
			} `json:"workbenches"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Workbenches) != 1 {
			t.Fatalf("keep prune JSON = %v: %s", err, out)
		}
		row := report.Workbenches[0]
		return row.keptWorkbenchResult, row.Eligible && row.KeepWork
	}
	preview, planned := run()
	if !planned || preview.Removed || preview.KeptBranch != "" {
		t.Fatalf("dry-run planned = %t, row %+v", planned, preview)
	}
	if _, err := os.Lstat(work); err != nil {
		t.Fatalf("dry-run changed worktree: %v", err)
	}
	kept, planned := run("--apply")
	if !planned || !kept.Removed || kept.KeptHead == "" || keepGit(t, f.repo, "show", kept.KeptHead+":untracked.txt") != "prune must preserve" {
		t.Fatalf("applied prune planned = %t, row %+v", planned, kept)
	}
	if _, err := os.Lstat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree remains after applied prune: %v", err)
	}
}

func TestWorkbenchPruneRespectsVerifiedLiveLease(t *testing.T) {
	f, gone := newWorkbenchListFixture(t)
	if out, stderr, code := f.run(t, "", nil, "workbench", "new", "codex-2", "lease-fixture"); code != 0 {
		t.Fatalf("new second workbench = %d: %s%s", code, out, stderr)
	}
	pid := os.Getpid()
	birth := workbench.ProcessStart(pid)
	if birth == "" {
		t.Skip("cannot observe test process identity")
	}
	for _, slot := range []string{"codex-1", "codex-2"} {
		writeKeepLease(t, f, slot, time.Now().Add(-72*time.Hour))
	}
	f.ledger(t, map[string]any{"session_id": "session-codex-2", "pid": pid, "lstart": birth, "state": "busy"})
	out, stderr, code := f.run(t, "", nil, "workbench", "prune", "lease-fixture", "--older-than=0s", "--apply", "--json")
	if code != 0 || !strings.Contains(out, "recorded owner has a live chat session") {
		t.Fatalf("prune plan did not retain live lease (%d): %s%s", code, out, stderr)
	}
	if _, err := os.Lstat(gone); !os.IsNotExist(err) {
		t.Fatalf("clean landed workbench without live owner was retained: %v", err)
	}
	active := workbench.DirFor(f.repo, "lease-fixture", "codex-2")
	if _, err := os.Lstat(active); err != nil {
		t.Fatalf("verified live workbench was removed: %v", err)
	}
}

func TestWorkbenchListLeaseStateFilters(t *testing.T) {
	f, _ := newWorkbenchListFixture(t)
	for _, slot := range []string{"codex-2", "codex-3", "codex-4"} {
		if out, stderr, code := f.run(t, "", nil, "workbench", "new", slot, "lease-fixture"); code != 0 {
			t.Fatalf("new %s = %d: %s%s", slot, code, out, stderr)
		}
	}
	now := time.Now()
	for slot, age := range map[string]time.Duration{"codex-1": time.Hour, "codex-2": time.Hour, "codex-3": 72 * time.Hour} {
		writeKeepLease(t, f, slot, now.Add(-age))
		if slot != "codex-1" {
			writeF(t, filepath.Join(workbench.DirFor(f.repo, "lease-fixture", slot), "dirty.txt"), "work\n")
		}
	}
	announceLanesBinaryWrite(t, filepath.Join(f.state, "chat_processes.json"), "[]")
	for _, tc := range []struct {
		flags []string
		want  map[string]string
	}{
		// codex-4 has no lease and is clean: free by the 2026-11-30 owner
		// decision, so it is listed as landed alongside the leased codex-1.
		{[]string{"--landed"}, map[string]string{"codex-1": "landed", "codex-4": "landed"}},
		{[]string{"--stale"}, map[string]string{"codex-2": "stale"}},
		{[]string{"--abandoned"}, map[string]string{"codex-3": "abandoned"}},
		{[]string{"--stale", "--abandoned"}, map[string]string{"codex-2": "stale", "codex-3": "abandoned"}},
	} {
		t.Run(strings.Join(tc.flags, " "), func(t *testing.T) {
			args := append([]string{"workbench", "ls", "lease-fixture", "--json"}, tc.flags...)
			out, stderr, code := f.run(t, "", nil, args...)
			if code != 0 {
				t.Fatalf("filtered ls = %d: %s%s", code, out, stderr)
			}
			var doc struct {
				Workbenches []struct{ Agent, State string } `json:"workbenches"`
			}
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, row := range doc.Workbenches {
				got[row.Agent] = row.State
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("filtered states = %v; want %v", got, tc.want)
			}
		})
	}
}

func writeKeepLease(t *testing.T, f takeLeaseFixture, slot string, taken time.Time) {
	t.Helper()
	stamp := taken.UTC().Format(time.RFC3339Nano)
	lease := wblease.Lease{
		SchemaVersion: wblease.SchemaVersion, Slot: slot, BaseProject: "lease-fixture",
		Owner: wblease.Owner{Agent: "codex", SessionID: "session-" + slot}, TakenAt: stamp, UpdatedAt: stamp,
	}
	if err := wblease.New(filepath.Join(f.state, "workbenches")).Write("lease-fixture", lease); err != nil {
		t.Fatal(err)
	}
}

func assertKeepWorkUnchanged(t *testing.T, f takeLeaseFixture, path, head string) {
	t.Helper()
	if bytes, err := os.ReadFile(path); err != nil || string(bytes) != "must survive\n" {
		t.Fatalf("retained work = %q %v", bytes, err)
	}
	if got := keepGit(t, f.repo, "rev-parse", "refs/heads/agent/codex-1"); got != head {
		t.Fatalf("original ref changed: %s; want %s", got, head)
	}
	if got := keepGit(t, f.repo, "for-each-ref", "--format=%(refname)", "refs/heads/keep"); got != "" {
		t.Fatalf("unexpected keep ref: %s", got)
	}
}

func keepGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
