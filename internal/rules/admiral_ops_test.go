package rules

import (
	"strings"
	"testing"
	"time"
)

func opsTriggers(t *testing.T, s AdmiralSnapshot) map[string]AdmiralEscalation {
	t.Helper()
	out := map[string]AdmiralEscalation{}
	for _, e := range EvaluateAdmiral(s) {
		out[e.ID] = e
	}
	return out
}

// Each fleet-metrics trigger fires just past its threshold and stays silent
// just short of it (planted case plus control), and nil Ops skips them all.
func TestOpsTriggersFireAtThresholdOnly(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	min := time.Minute
	cases := []struct {
		name   string
		ops    OpsSnapshot
		wantID string
		fire   bool
	}{
		{"T14 stalled", OpsSnapshot{ReadyHeads: 2, LiveLanes: 1, LastLanding: now.Add(-AdmiralLandingStall - min)}, "T14:ops:landings", true},
		{"T14 recent landing", OpsSnapshot{ReadyHeads: 2, LiveLanes: 1, LastLanding: now.Add(-AdmiralLandingStall + min)}, "T14:ops:landings", false},
		{"T14 nothing ready", OpsSnapshot{ReadyHeads: 0, LiveLanes: 1, LastLanding: now.Add(-5 * time.Hour)}, "T14:ops:landings", false},
		{"T16 on pace", OpsSnapshot{Accounts: []OpsAccount{{Provider: "codex", Account: "reg", UsedPct: 80, ResetsAt: now.Add(10 * time.Hour), RatePerHour: 3}}}, "T16:ops:pace:codex/reg", true},
		{"T16 under pace", OpsSnapshot{Accounts: []OpsAccount{{Provider: "codex", Account: "reg", UsedPct: 80, ResetsAt: now.Add(10 * time.Hour), RatePerHour: 1}}}, "T16:ops:pace:codex/reg", false},
		{"T16 reserved", OpsSnapshot{Accounts: []OpsAccount{{Provider: "claude", Account: "default", UsedPct: 88, ResetsAt: now.Add(50 * time.Hour), RatePerHour: 1, Reserved: true}}}, "T16:ops:pace:claude/default", false},
		{"T16 stale", OpsSnapshot{Accounts: []OpsAccount{{Provider: "codex", Account: "reg", UsedPct: 90, ResetsAt: now.Add(10 * time.Hour), RatePerHour: 5, Stale: true}}}, "T16:ops:pace:codex/reg", false},
		{"T16 near reset", OpsSnapshot{Accounts: []OpsAccount{{Provider: "codex", Account: "reg", UsedPct: 99, ResetsAt: now.Add(AdmiralPaceFloor - min), RatePerHour: 5}}}, "T16:ops:pace:codex/reg", false},
		{"T17 growth", OpsSnapshot{SupportBytes: 10 << 30, GrowthPerDay: AdmiralDiskGrowthPerDay + 1}, "T17:ops:disk", true},
		{"T17 ceiling", OpsSnapshot{SupportBytes: AdmiralDiskCeiling + 1}, "T17:ops:disk", true},
		{"T17 small", OpsSnapshot{SupportBytes: 10 << 30, GrowthPerDay: 1 << 30}, "T17:ops:disk", false},
		{"T18 unreadable", OpsSnapshot{Unavailable: []string{"done-receipts"}}, "T18:ops:unavailable:done-receipts", true},
	}
	for _, c := range cases {
		ops := c.ops
		got := opsTriggers(t, AdmiralSnapshot{Now: now, Ops: &ops})
		if _, ok := got[c.wantID]; ok != c.fire {
			t.Errorf("%s: fired=%v, want %v (%v)", c.name, ok, c.fire, got)
		}
	}
	if got := opsTriggers(t, AdmiralSnapshot{Now: now}); len(got) != 0 {
		t.Fatalf("nil Ops must fire nothing: %v", got)
	}
}

// Two accounts of one provider with identical usage, reset and source are
// the known capture bug (2026-12-06): neither fires T16. Control: the same
// account alone fires.
func TestOpsPaceSkipsSuspectIdenticalAccounts(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	reset := now.Add(20 * time.Hour)
	a := OpsAccount{Provider: "claude", Account: "default", UsedPct: 98, ResetsAt: reset, RatePerHour: 1, Source: "per-turn capture"}
	b := a
	b.Account = "share"
	if got := opsTriggers(t, AdmiralSnapshot{Now: now, Ops: &OpsSnapshot{Accounts: []OpsAccount{a, b}}}); len(got) != 0 {
		t.Fatalf("identical accounts are suspect and must not fire: %v", got)
	}
	got := opsTriggers(t, AdmiralSnapshot{Now: now, Ops: &OpsSnapshot{Accounts: []OpsAccount{a}}})
	e, ok := got["T16:ops:pace:claude/default"]
	if !ok || !strings.Contains(e.Evidence, "on pace") {
		t.Fatalf("control: a lone account on pace must fire: %v", got)
	}
}

// Two Codex profiles that share a sign-in fingerprint are one account, so
// T16 fires once and names the profiles. Two fingerprints stay two alerts.
// Identical numbers inside one fingerprint are the shared quota, not the
// capture bug that suspectAccounts skips.
func TestOpsPaceDedupesProfilesThatShareASignIn(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	reset := now.Add(20 * time.Hour)
	shared := OpsAccount{
		Provider: "codex", Account: "default", UsedPct: 80, ResetsAt: reset,
		RatePerHour: 3, Source: "usage", Fingerprint: "ce0f179ce25f",
	}
	other := shared
	other.Account = "reg"
	got := opsTriggers(t, AdmiralSnapshot{Now: now, Ops: &OpsSnapshot{Accounts: []OpsAccount{shared, other}}})
	var pace []AdmiralEscalation
	for _, e := range got {
		if e.Trigger == "T16" {
			pace = append(pace, e)
		}
	}
	if len(pace) != 1 || pace[0].Subject != "codex (2 profiles, one account)" {
		t.Fatalf("shared fingerprint: got %+v", pace)
	}
	other.Fingerprint = "bbbbbbbbbbbb"
	other.UsedPct = 70
	got = opsTriggers(t, AdmiralSnapshot{Now: now, Ops: &OpsSnapshot{Accounts: []OpsAccount{shared, other}}})
	n := 0
	for _, e := range got {
		if e.Trigger == "T16" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("two fingerprints: T16 count = %d, want 2 (%v)", n, got)
	}
}
