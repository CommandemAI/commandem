package setupstate

import (
	"testing"
	"time"
)

// TestConfirmedAuthFailuresOnlyLastRealUseAuthFailed proves the one signal
// this no-probe projection surfaces: a profile whose most recent attributed
// real use recorded an authentication failure. A healthy profile and a
// never-used (no receipt) profile both emit nothing -- this must never
// manufacture attention from "unknown".
func TestConfirmedAuthFailuresOnlyLastRealUseAuthFailed(t *testing.T) {
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	for _, agent := range []string{"claude", "codex", "gemini"} {
		t.Run(agent, func(t *testing.T) {
			profiles := []AgentProfile{testSetupProfile(agent, "work")}
			receipts := []UseEvidence{{Agent: agent, Account: "work", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true}}
			got := ConfirmedAuthFailures(profiles, receipts, now)
			if len(got) != 1 || got[0].Agent != agent || got[0].Profile != "work" {
				t.Fatalf("auth_failed profile not surfaced: %+v", got)
			}
			if got := ConfirmedAuthFailures(profiles, nil, now); len(got) != 0 {
				t.Fatalf("never-used profile manufactured attention: %+v", got)
			}
			healthy := []UseEvidence{{Agent: agent, Account: "work", AccountSource: "flag", At: now.Add(-time.Minute), Success: true}}
			if got := ConfirmedAuthFailures(profiles, healthy, now); len(got) != 0 {
				t.Fatalf("healthy last-use profile manufactured attention: %+v", got)
			}
		})
	}
}

// TestConfirmedAuthFailuresTargetsOnlyTheFailedProfile mirrors
// TestSetupRemediationLastUseTargetsOnlyFailedProfile: another profile's
// recorded failure must never leak onto an unrelated profile's row.
func TestConfirmedAuthFailuresTargetsOnlyTheFailedProfile(t *testing.T) {
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	profiles := []AgentProfile{testSetupProfile("codex", "work"), testSetupProfile("codex", "personal")}
	receipts := []UseEvidence{{Agent: "codex", Account: "personal", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true}}
	got := ConfirmedAuthFailures(profiles, receipts, now)
	if len(got) != 1 || got[0].Profile != "personal" {
		t.Fatalf("failure misattributed across profiles: %+v", got)
	}
}

// TestConfirmedAuthFailuresSkipsInheritedDefault mirrors Inventory()'s own
// rule (TestSetupInheritedDefaultNeverJoinsUnboundHome): an inherited
// default identity's physical home is ambiguous, so a receipt's bare
// "default" attribution must never be joined to it.
func TestConfirmedAuthFailuresSkipsInheritedDefault(t *testing.T) {
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	p := testSetupProfile("claude", "default")
	p.InheritedDefault = true
	receipts := []UseEvidence{{Agent: "claude", Account: "default", AccountSource: "default", At: now.Add(-time.Minute), AuthFailed: true}}
	if got := ConfirmedAuthFailures([]AgentProfile{p}, receipts, now); len(got) != 0 {
		t.Fatalf("inherited-default identity manufactured attention: %+v", got)
	}
}

// TestConfirmedAuthFailuresNeverTakesAProbe is a compile-time/signature
// guarantee as much as a runtime one: the function has no Probe dependency
// at all, so a caller (status/stream, polled every few seconds) can never
// be made to spawn a native status subprocess by calling it.
func TestConfirmedAuthFailuresNeverTakesAProbe(t *testing.T) {
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	receipts := []UseEvidence{{Agent: "codex", Account: "work", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true}}
	got := ConfirmedAuthFailures([]AgentProfile{testSetupProfile("codex", "work")}, receipts, now)
	if len(got) != 1 {
		t.Fatalf("expected one confirmed failure, got %+v", got)
	}
}

// TestConfirmedAuthFailuresSortedDeterministically: output order must not
// depend on map iteration or input order, since status prints it directly.
func TestConfirmedAuthFailuresSortedDeterministically(t *testing.T) {
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	profiles := []AgentProfile{testSetupProfile("gemini", "work"), testSetupProfile("codex", "personal"), testSetupProfile("claude", "team")}
	receipts := []UseEvidence{
		{Agent: "gemini", Account: "work", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true},
		{Agent: "codex", Account: "personal", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true},
		{Agent: "claude", Account: "team", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true},
	}
	got := ConfirmedAuthFailures(profiles, receipts, now)
	if len(got) != 3 || got[0].Agent != "claude" || got[1].Agent != "codex" || got[2].Agent != "gemini" {
		t.Fatalf("not sorted by agent then profile: %+v", got)
	}
}
