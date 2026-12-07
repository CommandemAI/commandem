package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// The budget is a ceiling on the checks, so its clock starts at the first check,
// not when the pass is set up: work between the two (a slow lsof in the same
// process, a loaded host) must not eat it.
func TestSquadronBudgetStartsAtTheFirstCheck(t *testing.T) {
	b := newSquadronBudget(0)
	defer b.Done()
	time.Sleep(300 * time.Millisecond)
	deadline, ok := b.Context().Deadline()
	if !ok {
		t.Fatal("the budget must have a deadline")
	}
	if left := time.Until(deadline); left < squadronCloseBudget-100*time.Millisecond {
		t.Fatalf("budget has %v left at its first use, want about %v: the clock started before the first check", left, squadronCloseBudget)
	}
}

// Every member of a pass costs sequential git calls, so the budget grows with
// the member count (capped), instead of starving the later members of a large
// board. An injected slow git stands in for a loaded host; no real load.
func TestSquadronBudgetScalesWithMembersUnderSlowGit(t *testing.T) {
	bin := t.TempDir()
	common := t.TempDir()
	// A git that is slow and answers just enough for the common-dir check to
	// pass, so each member costs sequential calls before its branch check fails.
	script := "#!/bin/sh\nsleep 0.05\ncase \"$*\" in\n  *--show-prefix*) exit 0;;\n  *--git-common-dir*) echo '" + common + "'; exit 0;;\n  *) exit 1;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	oldBase, oldAllow := squadronCloseBase, squadronCloseMemberAllowance
	squadronCloseBase, squadronCloseMemberAllowance = 400*time.Millisecond, 300*time.Millisecond
	defer func() { squadronCloseBase, squadronCloseMemberAllowance = oldBase, oldAllow }()

	const members = 8 // 8 members x about 150ms of git is 1.2s: past the 0.4s base, inside the scaled 2.8s
	board := &squadron.Squadron{ID: "sq-slowgit", Project: "P"}
	for i := 0; i < members; i++ {
		board.Members = append(board.Members, squadron.Member{ID: "m" + string(rune('a'+i)), Status: squadron.StatusDone, WorkbenchDir: t.TempDir()})
	}
	budget := newSquadronBudget(len(board.Members))
	defer budget.Done()
	probe := squadron.NewAutoCloseProbe(budget.Context(), t.TempDir(), nil, nil)
	for _, m := range board.Members {
		if reason := probe.Reason(m); strings.Contains(reason, "time budget") {
			t.Fatalf("member %s ran out of the pass budget on a slow host: %s", m.ID, reason)
		}
	}
	// Control: a budget sized for one member is exhausted by the same walk.
	short := newSquadronBudget(1)
	defer short.Done()
	shortProbe := squadron.NewAutoCloseProbe(short.Context(), t.TempDir(), nil, nil)
	exhausted := false
	for _, m := range board.Members {
		if strings.Contains(shortProbe.Reason(m), "time budget") {
			exhausted = true
		}
	}
	if !exhausted {
		t.Fatal("control failed: the single-member budget should run out over eight members of slow git")
	}
}

func TestSquadronBudgetForIsMonotonicAndCapped(t *testing.T) {
	if squadronBudgetFor(0) != squadronCloseBudget {
		t.Fatalf("zero members must keep the base budget, got %v", squadronBudgetFor(0))
	}
	if squadronBudgetFor(47) <= squadronBudgetFor(4) {
		t.Fatal("a larger board must not get a smaller budget")
	}
	if squadronBudgetFor(100000) > squadronCloseBudgetMax {
		t.Fatalf("budget must be capped at %v, got %v", squadronCloseBudgetMax, squadronBudgetFor(100000))
	}
}
