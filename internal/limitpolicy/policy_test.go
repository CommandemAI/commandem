package limitpolicy

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestResolveFieldPrecedenceAndWindow(t *testing.T) {
	yes, no := true, false
	r, err := Resolve(
		support.LimitsConfig{OnExhausted: "failover", WaitMax: "8h", Then: "queue", Notify: &yes, Failover: []string{"account:all"}, Windows: map[string]string{"seven_day": "failover"}},
		support.LimitsConfig{OnExhausted: "wait", WaitMax: "4h", Notify: &no, Failover: []string{"account:project"}, Windows: map[string]string{"five_hour": "wait"}},
		Session{OnExhausted: "stop"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if r.OnExhausted != Stop || r.Sources["on_exhausted"] != "session" {
		t.Fatalf("action/source = %s/%s", r.OnExhausted, r.Sources["on_exhausted"])
	}
	if r.WaitMax != "4h" || r.Sources["wait_max"] != "project" || r.Notify {
		t.Fatalf("field merge = %#v", r)
	}
	if got, src := r.ActionFor(FiveHour); got != Wait || src != "project" {
		t.Fatalf("5h = %s/%s", got, src)
	}
	if got, src := r.ActionFor(SevenDay); got != Failover || src != "all" {
		t.Fatalf("7d = %s/%s", got, src)
	}
	if len(r.Revision) != 71 {
		t.Fatalf("revision = %q", r.Revision)
	}
}

func TestResolveRejectsInvalidPolicy(t *testing.T) {
	_, err := Resolve(support.LimitsConfig{OnExhausted: "guess"}, support.LimitsConfig{}, Session{})
	if err == nil {
		t.Fatal("expected invalid action")
	}
}

// TestSessionChainNarrowsOnly pins the authorization direction of the frozen
// rule. The declared chain in a project's committed config is where an
// identity is AUTHORIZED; one flag on one invocation is not. A session may
// therefore drop links (reach fewer Profiles than authorized) but never add
// one, and never resequence them -- order is part of the authorization,
// since the chain states which identity is tried after which.
func TestSessionChainNarrowsOnly(t *testing.T) {
	project := support.LimitsConfig{
		OnExhausted: "failover",
		Failover:    []string{"account:work", "model:sonnet", "agent:codex@work"},
	}

	// No session chain: the declared chain applies untouched.
	inherited, err := Resolve(support.LimitsConfig{}, project, Session{})
	if err != nil {
		t.Fatal(err)
	}
	if len(inherited.Failover) != 3 || inherited.Sources["failover"] != "project" {
		t.Fatalf("inherited = %v (%s)", inherited.Failover, inherited.Sources["failover"])
	}

	// Narrowing: an ordered subsequence is accepted and attributed.
	narrowed, err := Resolve(support.LimitsConfig{}, project,
		Session{Failover: []string{"account:work", "agent:codex@work"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(narrowed.Failover) != 2 || narrowed.Failover[1] != "agent:codex@work" {
		t.Fatalf("narrowed = %v", narrowed.Failover)
	}
	if narrowed.Sources["failover"] != "session" {
		t.Fatalf("source = %q, want session", narrowed.Sources["failover"])
	}
	if narrowed.Revision == inherited.Revision {
		t.Fatal("a narrowed chain must produce a different frozen revision")
	}

	// Empty (but non-nil): failover disabled for this run, the narrowest choice.
	off, err := Resolve(support.LimitsConfig{}, project, Session{Failover: []string{}})
	if err != nil || len(off.Failover) != 0 {
		t.Fatalf("empty session chain = %v, %v", off.Failover, err)
	}

	// Widening: an undeclared link is refused outright.
	if _, err := Resolve(support.LimitsConfig{}, project,
		Session{Failover: []string{"account:work", "account:personal"}}); err == nil {
		t.Fatal("an undeclared link was accepted: a session widened the authorized chain")
	} else if !strings.Contains(err.Error(), "narrow") {
		t.Fatalf("refusal does not explain the rule: %v", err)
	}

	// Reordering is widening in disguise and is refused too.
	if _, err := Resolve(support.LimitsConfig{}, project,
		Session{Failover: []string{"agent:codex@work", "account:work"}}); err == nil {
		t.Fatal("a resequenced chain was accepted")
	}
}

// Owner decision 2026-09-27: queuing across 5-hour windows is ON by default.
func TestBuiltInDefaultWaitsForTheReset(t *testing.T) {
	r, err := Resolve(support.LimitsConfig{}, support.LimitsConfig{}, Session{})
	if err != nil {
		t.Fatal(err)
	}
	if r.OnExhausted != Wait || r.Sources["on_exhausted"] != "built-in" {
		t.Fatalf("built-in on_exhausted = %s/%s, want wait/built-in", r.OnExhausted, r.Sources["on_exhausted"])
	}
	if r.WaitMax != "6h" || r.Then != Stop {
		t.Fatalf("built-in wait_max/then = %s/%s", r.WaitMax, r.Then)
	}
	if got, _ := r.ActionFor(FiveHour); got != Wait {
		t.Fatalf("5h default = %s, want wait", got)
	}
}
