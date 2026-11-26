package admiral

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestSquadronGateHistoryWakesOnRegression(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture runs a POSIX shell gate")
	}
	ctx := context.Background()
	root := t.TempDir()
	repo, dir := filepath.Join(root, "repo"), filepath.Join(root, "member")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(repo, "init", "-qb", "main")
	git(repo, "commit", "--allow-empty", "-qm", "base")
	git(repo, "worktree", "add", "-qb", "member", dir)
	commit := func(state string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "check-input"), []byte(state+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		git(dir, "add", "check-input")
		git(dir, "commit", "-qm", state)
		return git(dir, "rev-parse", "HEAD")
	}
	st := squadron.OpenAt(filepath.Join(root, "squadrons"))
	board := squadron.New("Fixture job", "Fixture", now)
	for _, in := range []squadron.JoinInput{
		{ID: "leader", Leader: true},
		{ID: "member", RunID: "observed-run", Dir: dir, Branch: "member"},
	} {
		if _, err := board.Join(in, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Create(board); err != nil {
		t.Fatal(err)
	}
	ref := "refs/commandem/pass/" + board.ID + "/member"
	const gate = `case "$(cat check-input)" in green*) exit 0;; unavailable) exit 127;; *) exit 1;; esac`
	when := now
	observe := func(command string, wantPass bool) {
		t.Helper()
		before, err := squadron.CaptureGateHead(ctx, dir, "member")
		if err != nil {
			t.Fatal(err)
		}
		process := exec.Command("sh", "-c", command)
		process.Dir = dir
		gateErr := process.Run()
		if (gateErr == nil) != wantPass {
			t.Fatalf("fixture gate result = %v, want pass=%t", gateErr, wantPass)
		}
		when = when.Add(time.Minute)
		if err := st.RecordGateHead(ctx, board.ID, "member", "observed-run", dir, repo, command, before, gateErr, when); err != nil {
			t.Fatal(err)
		}
	}
	member := func() *squadron.Member {
		t.Helper()
		current, err := st.Load(board.ID)
		if err != nil {
			t.Fatal(err)
		}
		return current.Member("member")
	}
	sources := func() Sources {
		s := okSources(root)
		s.Now = func() time.Time { return when }
		s.GateRegressions = func() ([]rules.AdmGateRegression, error) {
			boards, _, err := st.ListReadOnly()
			return GateRegressions(boards), err
		}
		return s
	}
	watch := &Watch{Dir: filepath.Join(root, StateDirName), Sources: sources, Now: func() time.Time { return when }}

	commit("red before any pass")
	observe(gate, false)
	if m := member(); m.LastPassHead != "" || m.GateRegression != nil {
		t.Fatalf("initial fail became a regression: %+v", m)
	}
	pass1 := commit("green one")
	observe(gate, true)
	pass2 := commit("green two")
	observe(gate, true)
	if m := member(); m.LastPassHead != pass2 || m.GateRegression != nil || git(repo, "rev-parse", ref) != pass2 || pass1 == pass2 {
		t.Fatalf("pass followed by pass must only advance the last passing head: %+v", m)
	}
	if tick, err := watch.Tick(); err != nil || tick.Wake != nil || tick.Firing != 0 {
		t.Fatalf("pass followed by pass woke the Admiral: %+v %v", tick, err)
	}

	commit("unavailable")
	observe(gate, false)
	if m := member(); m.LastPassHead != pass2 || m.GateRegression != nil {
		t.Fatalf("infrastructure error became a regression: %+v", m)
	}
	fail := commit("red after pass")
	observe("exit 1", false)
	if m := member(); m.LastPassHead != pass2 || m.GateRegression != nil {
		t.Fatalf("another gate regressed the original gate: %+v", m)
	}
	observe(gate, false)
	if m := member(); m.LastPassHead != pass2 || m.GateRegression == nil || m.GateRegression.Head != fail || git(repo, "rev-parse", ref) != pass2 {
		t.Fatalf("rejection lost the passing evidence: %+v", m)
	}
	if git(dir, "rev-parse", "HEAD") != fail {
		t.Fatal("recording changed the member branch")
	}
	tick, err := watch.Tick()
	if err != nil || tick.Wake == nil || len(tick.Wake.Escalations) != 1 {
		t.Fatalf("same gate at a later failing head did not wake the Admiral: %+v %v", tick, err)
	}
	firing := tick.Wake.Escalations[0]
	if firing.Trigger != rules.TriggerRegressedAfterPass || firing.Subject != "member" ||
		!strings.Contains(firing.Evidence, pass2+".."+fail) || !strings.Contains(firing.Evidence, "check-input") ||
		!strings.Contains(firing.Evidence, "leader leader") {
		t.Fatalf("regression wake is missing actionable evidence: %+v", firing)
	}
	observe(gate, false)
	if tick, err := watch.Tick(); err != nil || tick.Wake != nil || tick.Firing != 1 {
		t.Fatalf("same failure did not deduplicate: %+v %v", tick, err)
	}
	if _, err := watch.Mute(rules.TriggerRegressedAfterPass, time.Minute); err != nil {
		t.Fatalf("regression trigger could not be muted: %v", err)
	}
	if tick, err := watch.Tick(); err != nil || tick.Wake != nil || tick.Firing != 0 {
		t.Fatalf("muted regression still fired: %+v %v", tick, err)
	}
	recovery := commit("green recovery")
	observe(gate, true)
	if m := member(); m.LastPassHead != recovery || m.GateRegression != nil || git(repo, "rev-parse", ref) != recovery {
		t.Fatalf("recovery retained the regression: %+v", m)
	}
	if tick, err := watch.Tick(); err != nil || tick.Wake != nil || tick.Firing != 0 {
		t.Fatalf("the escalation did not clear: %+v %v", tick, err)
	}
}
