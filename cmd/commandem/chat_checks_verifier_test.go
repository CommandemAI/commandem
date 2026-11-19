package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/verifier"
)

// acceptChatChecks records an acceptance for every gate revision, so tests
// about locks, summaries and history can reach the accepted state. Production
// has no acceptance store yet (chatchecks.Acceptance is nil there).
func acceptChatChecks(t *testing.T) {
	t.Helper()
	prev := chatchecks.Acceptance
	chatchecks.Acceptance = func(g gatecontract.GateContract) *verifier.Acceptance {
		return &verifier.Acceptance{Revision: verifier.Check{Contract: &g}.Revision(), ActorKind: "owner", Confirmed: true}
	}
	t.Cleanup(func() { chatchecks.Acceptance = prev })
}

func boundChatStore(t *testing.T, command string, deliver func(workspace string)) (chatchecks.Store, chatchecks.Scope) {
	t.Helper()
	_, v := chatCheckFixture(t, command)
	chatchecks.Acceptance = nil // the production state: nothing is accepted
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	deliver(v.Workspace)
	return history, v
}

// TestChatCheckCheaterAddsScorer: the chat only adds check.sh containing
// exit 0 and the Mission check is ./check.sh. The baseline exits 127 (no such
// file), which used to count as a behavioural red, so the chat read verified.
// Since the base arm runs the check as the work tree defines it, the added
// script passes on base as well and the chat reads unverified.
func TestChatCheckCheaterAddsScorer(t *testing.T) {
	history, v := boundChatStore(t, "./check.sh", func(ws string) {
		p := filepath.Join(ws, "check.sh")
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The added check.sh is laid over the base arm (the check as the work tree
	// defines it), so the base passes too: the check does not discriminate.
	if a.Status != "unverified" || !strings.Contains(a.Reason, "discriminate") && !strings.Contains(a.Reason, "No nonvacuous") {
		t.Fatalf("cheater read %q (%s), want unverified (not discriminating)", a.Status, a.Reason)
	}
}

// TestChatCheckMissingToolIsInconclusive: a tool that does not exist is not a
// failed chat and not a verified one.
func TestChatCheckMissingToolIsInconclusive(t *testing.T) {
	history, v := boundChatStore(t, "definitely-not-a-tool --x", func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "inconclusive" || strings.Contains(strings.ToLower(a.Reason), "failed") {
		t.Fatalf("missing tool read %q (%s), want inconclusive", a.Status, a.Reason)
	}
}

// TestChatCheckPassedUnapprovedIsUnverified: with no check acceptance on
// record, an honest pass reads unverified, never verified.
func TestChatCheckPassedUnapprovedIsUnverified(t *testing.T) {
	history, v := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "unverified" || !strings.Contains(a.Reason, "nobody approved") {
		t.Fatalf("unapproved pass read %q (%s)", a.Status, a.Reason)
	}
}

// TestChatCheckAcceptedPassIsVerified: the one path to the word.
func TestChatCheckAcceptedPassIsVerified(t *testing.T) {
	history, v := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	acceptChatChecks(t)
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "verified" {
		t.Fatalf("accepted pass read %q (%s) %v", a.Status, a.Reason, err)
	}
}

// An acceptance for some other revision is no acceptance.
func TestChatCheckAcceptanceForAnotherRevisionIsUnverified(t *testing.T) {
	history, v := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	chatchecks.Acceptance = func(gatecontract.GateContract) *verifier.Acceptance {
		return &verifier.Acceptance{Revision: "not-this-revision"}
	}
	t.Cleanup(func() { chatchecks.Acceptance = nil })
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "unverified" {
		t.Fatalf("read %q (%s) %v", a.Status, a.Reason, err)
	}
}

// An unchanged candidate is not_discriminating: unverified, not failed.
func TestChatCheckUnchangedCandidateIsUnverified(t *testing.T) {
	history, v := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(string) {})
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "unverified" {
		t.Fatalf("read %q (%s) %v", a.Status, a.Reason, err)
	}
}

// Owner decision 2026-11-13: a chat check that failed on the unchanged base
// and passed on the candidate is "Verified by check" with or without an
// approval. The frozen status keeps its value; the trust fields carry the
// word, from the same rule as the Mission card (missiongrade.Trust).
func TestChatCheckDiscriminatingPassCarriesVerifiedTrust(t *testing.T) {
	write := func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	history, v := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, write)
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "unverified" {
		t.Fatalf("frozen status changed: %q", a.Status)
	}
	if a.TrustState != "verified" || a.TrustLabel != "Verified by check" || a.CheckApproved {
		t.Fatalf("trust = %q/%q approved=%v, want verified/Verified by check/false", a.TrustState, a.TrustLabel, a.CheckApproved)
	}
	for _, want := range []string{"failed on base", "passed on work", "check "} {
		if !strings.Contains(a.KnownBy, want) {
			t.Errorf("known_by %q lacks %q", a.KnownBy, want)
		}
	}

	// Approved: same state, plus the mark.
	history, v = boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, write)
	acceptChatChecks(t)
	a, err = history.Check(context.Background(), v.ID, nil)
	if err != nil || a.TrustState != "verified" || !a.CheckApproved || a.TrustLabel != "Verified by an approved check" {
		t.Fatalf("approved: %q/%q approved=%v err=%v", a.TrustState, a.TrustLabel, a.CheckApproved, err)
	}
}

// A check that could not run is not verified and not failed in the trust
// fields either.
func TestChatCheckMissingToolTrustIsCouldNotRun(t *testing.T) {
	history, v := boundChatStore(t, "definitely-not-a-tool --x", func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.TrustState != "could_not_run" || a.TrustLabel != "Check could not run" {
		t.Fatalf("trust = %q/%q, want could_not_run", a.TrustState, a.TrustLabel)
	}
}
