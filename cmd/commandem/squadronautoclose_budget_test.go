package main

import (
	"testing"
	"time"
)

// The budget is a ceiling on the checks, so its clock starts at the first check,
// not when the pass is set up: work between the two (a slow lsof in the same
// process, a loaded host) must not eat it.
func TestSquadronBudgetStartsAtTheFirstCheck(t *testing.T) {
	b := newSquadronBudget()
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
