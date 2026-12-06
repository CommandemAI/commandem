package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

// T6 trusted a 2026-11-27 "at limit" row on 2026-11-29. A stale row, or one
// whose window has reset, is not evidence about now.
func TestAdmiralLimitedAccountsIgnoresStaleRows(t *testing.T) {
	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)
	age := func(d time.Duration) *int64 { s := int64(d / time.Second); return &s }
	row := func(account string, asOf time.Time, fresh *int64, resets string) usagefleet.Row {
		return usagefleet.Row{Provider: "claude", Account: account, Kind: "subscription", LimitState: usagefleet.LimitAt,
			AsOf: asOf.Format(time.RFC3339), Freshness: fresh, ResetsAt: resets}
	}
	got := admiralLimitedAccounts([]usagefleet.Row{
		row("fresh", now.Add(-10*time.Minute), age(10*time.Minute), now.Add(time.Hour).Format(time.RFC3339)),
		row("old", now.Add(-48*time.Hour), age(48*time.Hour), ""),
		row("reset", now.Add(-time.Hour), age(time.Hour), now.Add(-time.Minute).Format(time.RFC3339)),
	}, now, nil)
	if len(got) != 1 || got[0].Account != "fresh" {
		t.Fatalf("only the fresh at-limit row counts: %+v", got)
	}
}

// A member joined without an account, so T6 could never match it to a usage
// row. The join copies the account from the lane ledger.
func TestSquadronLaneAccountFromLedger(t *testing.T) {
	str := func(s string) *string { return &s }
	lanes := []chatlanes.Entry{
		{SessionID: str("s1"), Address: str("claude@a"), Account: str("work")},
		{SessionID: str("s2"), Address: str("claude@b"), Account: str("home")},
		{SessionID: str("s3"), Address: str("claude@c")}, // account unknown
		{SessionID: str("s4"), Address: str("claude@d"), Account: str("x")},
		{SessionID: str("s4"), Address: str("claude@d"), Account: str("y")},
	}
	for _, tc := range []struct{ name, session, address, want string }{
		{"by session", "s1", "", "work"},
		{"session beats a wrong address", "s2", "claude@a", "home"},
		{"by address when the session is unknown", "", "claude@b", "home"},
		{"unknown account stays empty", "s3", "", ""},
		{"conflicting rows stay empty", "s4", "", ""},
		{"no row", "zz", "claude@zz", ""},
	} {
		if got := squadronLaneAccount(lanes, tc.session, tc.address); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
