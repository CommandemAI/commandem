package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runSquadronAutoClose(t *testing.T, f takeLeaseFixture, args ...string) string {
	t.Helper()
	started := time.Now()
	out, stderr, code := f.run(t, "", nil, args...)
	if code != 0 {
		t.Fatalf("%v = %d after %s (load %s): %s%s", args, code, time.Since(started).Round(time.Millisecond), loadAvgString(), out, stderr)
	}
	return out
}

func assertSquadronAutoClose(t *testing.T, f squadronWorkbenchFixture, open bool, blocker string) {
	t.Helper()
	path := filepath.Join(f.state, "squadrons", f.id+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "show", f.id, "--json")
	var result struct {
		Squadron struct {
			Open     bool `json:"open"`
			Blockers []struct {
				Member string `json:"member"`
				Reason string `json:"reason"`
			} `json:"auto_close_blockers"`
		} `json:"squadron"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.Squadron.Open != open {
		t.Errorf("show open = %t, want %t: %s", result.Squadron.Open, open, out)
	}
	if blocker != "" {
		got := result.Squadron.Blockers
		if len(got) != 1 || got[0].Member != "builder" || !strings.Contains(got[0].Reason, blocker) {
			t.Errorf("blockers = %+v, want builder (%s)", got, blocker)
		}
		out = runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "show", f.id)
		if !strings.Contains(out, "auto-close waiting for builder:") || !strings.Contains(out, blocker) {
			t.Errorf("show text does not explain why builder keeps the squadron open: %s", out)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("show modified the stored squadron: %v", err)
	}
}

func addSquadronCloseCommit(t *testing.T, f squadronWorkbenchFixture) {
	t.Helper()
	writeF(t, filepath.Join(f.wt, "member-work.txt"), "member work")
	gitIn(t, f.wt, "add", "member-work.txt")
	gitIn(t, f.wt, "commit", "-m", "fixture member work")
}

func TestSquadronAutoCloseAfterMainLands(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, true, "active")

	addSquadronCloseCommit(t, f)
	runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "leave", "--squadron", f.id, "--as", "builder", "--done")
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, true, "not on main or a keep branch")

	gitIn(t, f.repo, "merge", "--ff-only", "agent/codex-1")
	assertSquadronAutoClose(t, f, true, "")
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, false, "")

	out := runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "ls", "lease-fixture", "--json")
	if strings.Contains(out, f.id) {
		t.Fatalf("closed squadron is still in the open listing: %s", out)
	}
}

func TestSquadronAutoCloseNeedsReachableKeepBranch(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	addSquadronCloseCommit(t, f)
	runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "leave", "--squadron", f.id, "--as", "builder", "--done")

	gitIn(t, f.repo, "tag", "keep/tag-only", "agent/codex-1")
	gitIn(t, f.repo, "branch", "keep/old-base-only", "main")
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, true, "not on main or a keep branch")

	// The synthetic session exits before the same keep guard used in production.
	announceLanesBinaryWrite(t, filepath.Join(f.state, "chat_processes.json"), "[]")
	// Keeping an additional file puts the recorded departure head behind the keep tip.
	writeF(t, filepath.Join(f.wt, "kept-followup.txt"), "follow-up work")
	if _, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work", "--json"); code != 0 {
		t.Fatalf("keep work: %d %s", code, stderr)
	}
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, false, "")
}

func TestSquadronAutoCloseRequiresEveryMemberHead(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	run := func(args ...string) string { return runSquadronAutoClose(t, f.takeLeaseFixture, args...) }
	missing := filepath.Join(f.repo, "missing-member-worktree")
	run("squadron", "join", "--squadron", f.id, "--as", "missing", "--dir", missing, "--task", "Second member")
	run("squadron", "leave", "--squadron", f.id, "--as", "builder", "--done")
	run("squadron", "leave", "--squadron", f.id, "--as", "missing", "--done")
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	out := run("squadron", "show", f.id)
	if !strings.Contains(out, "auto-close waiting for missing:") || !strings.Contains(out, "head is unverified") {
		t.Errorf("missing worktree should keep the board open and identify the member: %s", out)
	}
}

func TestSquadronAutoCloseLandedLeaseAfterDeparture(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "leave", "--squadron", f.id, "--as", "builder", "--stopped", "fixture ended")
	assertSquadronAutoClose(t, f, false, "")
}

func TestSquadronAutoClosePreservesUnfinishedQueue(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	writeF(t, filepath.Join(f.repo, "commandem.toml"), `name = "lease-fixture"
[[mission]]
id = "m-1234abcd"
title = "Fixture queue"
status = "now"
[[mission.task]]
title = "Still waiting"
`)
	run := func(args ...string) string { return runSquadronAutoClose(t, f.takeLeaseFixture, args...) }
	run("squadron", "link", f.id, "--mission", "m-1234abcd")
	run("squadron", "queue", f.id, "--resume")
	run("squadron", "queue", f.id, "--pause")
	run("squadron", "leave", "--squadron", f.id, "--as", "builder", "--done")
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, true, "")
	if out := run("squadron", "show", f.id); !strings.Contains(out, "auto-close waiting for unfinished planned tasks") {
		t.Errorf("should explain why the paused queue stays accessible: %s", out)
	}
}

func TestSquadronAutoCloseRejectsReusedSlot(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	replacement := f.lease
	replacement.Owner.MemberID = "new-worker"
	f.writeLease(t, replacement)
	if out, stderr, code := f.beat(t, nil, "--status", "done"); code != 0 {
		t.Fatalf("beat done: %d %s%s", code, out, stderr)
	}
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, true, "no longer matches the member")
}
