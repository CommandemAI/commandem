package main

import (
	"testing"
	"time"
)

func TestSquadronBudgetStartsAtTheFirstCheck(t *testing.T) {
	b := newSquadronBudget(0)
	defer b.Done()
	if b.ctx != nil {
		t.Fatal("budget context was created before the first check")
	}
	before := time.Now()
	deadline, ok := b.Context().Deadline()
	after := time.Now()
	if !ok || deadline.Before(before.Add(squadronCloseBudget)) || deadline.After(after.Add(squadronCloseBudget)) {
		t.Fatalf("first check has a deadline of %v, outside the expected start interval", deadline)
	}
}

func TestSquadronBudgetForIsMonotonicAndCapped(t *testing.T) {
	if got := squadronBudgetFor(0); got != squadronCloseBudget {
		t.Fatalf("zero members should use the base budget: %v", got)
	}
	// Count fixture work without racing real shell scheduling against a
	// wall-clock deadline. The subprocess-expiry behavior has separate
	// cancellation and delayed-probe tests.
	const members = 8
	base, perMember := 400*time.Millisecond, 300*time.Millisecond
	oldBase, oldAllowance := squadronCloseBase, squadronCloseMemberAllowance
	squadronCloseBase, squadronCloseMemberAllowance = base, perMember
	defer func() { squadronCloseBase, squadronCloseMemberAllowance = oldBase, oldAllowance }()
	if got, want := squadronBudgetFor(members), base+members*perMember; got != want {
		t.Fatalf("budget for %d members = %v, want %v", members, got, want)
	}
	if squadronBudgetFor(1) >= squadronBudgetFor(members) {
		t.Fatal("a larger board should get a larger budget")
	}
	if got := squadronBudgetFor(100000); got != squadronCloseBudgetMax {
		t.Fatalf("large-board budget = %v, want cap %v", got, squadronCloseBudgetMax)
	}
}
