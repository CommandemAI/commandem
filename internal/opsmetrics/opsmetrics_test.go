package opsmetrics

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func ptr[T any](v T) *T { return &v }

// Every reported field carries a source; an unreadable source is listed and
// reaches the rules as T18, never a silent zero.
func TestCollectNamesSourcesAndUnavailable(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	r := Collect(Inputs{
		Now:         now,
		Lanes:       []chatlanes.Entry{{Address: ptr("claude@a"), Project: ptr("Commandem"), State: "busy", LastTurnEnd: ptr("2026-12-06T11:00:00Z")}, {Address: ptr("x"), State: "dead"}},
		LastLanding: now.Add(-2 * time.Hour),
		UsageErr:    errors.New("cache unreadable"),
		Support:     DiskUsage{Bytes: 1 << 30},
	})
	for k, f := range r.Fields {
		if f.Source == "" {
			t.Fatalf("field %s has no source", k)
		}
	}
	if r.Snapshot.LiveLanes != 1 || len(r.Snapshot.Lanes) != 1 {
		t.Fatalf("a dead lane must not count: %+v", r.Snapshot)
	}
	if strings.Join(r.Unavailable, ",") != "usage fleet" {
		t.Fatalf("unreadable usage must be listed: %v", r.Unavailable)
	}
	esc := rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: now, Ops: &r.Snapshot})
	found := false
	for _, e := range esc {
		found = found || e.ID == "T18:ops:unavailable:usage fleet"
	}
	if !found {
		t.Fatalf("unreadable usage must surface as T18: %v", esc)
	}
	if v := r.Fields["ready_heads"]; v.Value != nil {
		t.Fatalf("ready heads are not collected yet and must not read as zero: %+v", v)
	}
}

// The pace rate comes from the account's own samples inside PaceWindow; a
// reset inside the window or under an hour of history gives no rate.
func TestPaceRateFromOwnSamples(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	samples := []Sample{
		{At: at(8 * time.Hour), Provider: "codex", Account: "reg", Window: "7d", UsedPct: 10},
		{At: at(4 * time.Hour), Provider: "codex", Account: "reg", Window: "7d", UsedPct: 70},
		{At: at(4 * time.Hour), Provider: "codex", Account: "other", Window: "7d", UsedPct: 1},
	}
	if rate, ok := paceRate(samples, "codex", "reg", "7d", 80, now); !ok || rate != 2.5 {
		t.Fatalf("rate = %v, %v; want 2.5 from the in-window sample", rate, ok)
	}
	if _, ok := paceRate(samples, "codex", "reg", "7d", 50, now); ok {
		t.Fatal("a drop (reset inside the window) must give no rate")
	}
	if _, ok := paceRate([]Sample{{At: at(30 * time.Minute), Provider: "codex", Account: "reg", Window: "7d", UsedPct: 70}}, "codex", "reg", "7d", 80, now); ok {
		t.Fatal("under an hour of history must give no rate")
	}
	r := Collect(Inputs{Now: now, Samples: samples, Usage: []usagefleet.Row{{Provider: "codex", Account: "reg", Window: "7d", UsedPct: ptr(80.0), ResetsAt: now.Add(10 * time.Hour).Format(time.RFC3339)}}})
	if len(r.Snapshot.Accounts) != 1 || r.Snapshot.Accounts[0].RatePerHour != 2.5 {
		t.Fatalf("snapshot must carry the pace: %+v", r.Snapshot.Accounts)
	}
}

// Samples and daily lines round-trip; the daily line is written once per date
// and yesterday's size drives growth.
func TestSamplesAndDailyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	sp := filepath.Join(dir, "ops_samples.jsonl")
	if err := AppendSamples(sp, []Sample{{SchemaVersion: 1, At: now.Add(-2 * time.Hour).Format(time.RFC3339), Provider: "codex", Account: "reg", Window: "7d", UsedPct: 5}}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSamples(sp, now.Add(-PaceWindow))
	if err != nil || len(got) != 1 {
		t.Fatalf("samples round trip: %v %v", got, err)
	}
	dp := filepath.Join(dir, "metrics_daily.jsonl")
	if err := os.WriteFile(dp, []byte(`{"schema_version":1,"date":"2026-12-05","support_bytes":1000}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := Collect(Inputs{Now: now, Support: DiskUsage{Bytes: 5000}})
	if wrote, err := AppendDaily(dp, r, now); err != nil || !wrote {
		t.Fatalf("first daily write: %v %v", wrote, err)
	}
	if wrote, _ := AppendDaily(dp, r, now); wrote {
		t.Fatal("the daily line must be written once per date")
	}
	prev, err := ReadDaily(dp, "2026-12-06")
	if err != nil || prev == nil || prev.SupportBytes != 1000 {
		t.Fatalf("yesterday's line: %+v %v", prev, err)
	}
	if g := Collect(Inputs{Now: now, Support: DiskUsage{Bytes: 5000}, PrevDaily: prev}).Snapshot.GrowthPerDay; g != 0 {
		t.Fatalf("growth with legacy baseline = %d, want unavailable", g)
	}
	complete, err := ReadDaily(dp, "2026-12-07")
	if err != nil || complete == nil {
		t.Fatalf("complete daily row: %+v %v", complete, err)
	}
	for _, test := range []struct {
		name string
		size DiskUsage
		want int64
	}{
		{"complete", DiskUsage{Bytes: 9000}, 4000},
		{"partial", DiskUsage{Bytes: 9000, Partial: true}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := Collect(Inputs{Now: now, Support: test.size, PrevDaily: complete})
			if g := got.Snapshot.GrowthPerDay; g != test.want {
				t.Fatalf("growth = %d, want %d", g, test.want)
			}
		})
	}
	partialDay := now.AddDate(0, 0, 1)
	partial := Collect(Inputs{Now: partialDay, Support: DiskUsage{Bytes: 9000, Partial: true}})
	if wrote, err := AppendDaily(dp, partial, partialDay); err != nil || !wrote {
		t.Fatalf("partial daily write: %v %v", wrote, err)
	}
	prevPartial, err := ReadDaily(dp, "2026-12-08")
	if err != nil || prevPartial == nil || prevPartial.SupportComplete {
		t.Fatalf("partial daily row: %+v %v", prevPartial, err)
	}
	if g := Collect(Inputs{Now: partialDay.AddDate(0, 0, 1), Support: DiskUsage{Bytes: 12000}, PrevDaily: prevPartial}).Snapshot.GrowthPerDay; g != 0 {
		t.Fatalf("growth with partial baseline = %d, want unavailable", g)
	}

}

// The walk stops at its entry cap and says the size is a lower bound.
func TestSupportSizeIsBounded(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("xxxx"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if u := SupportSize(dir, time.Minute, 100); u.Partial || u.Bytes != 16 || u.Err != nil {
		t.Fatalf("full walk: %+v", u)
	}
	if u := SupportSize(dir, time.Minute, 2); !u.Partial {
		t.Fatalf("capped walk must be partial: %+v", u)
	}
	if u := SupportSize(filepath.Join(dir, "missing"), time.Minute, 100); u.Err == nil {
		t.Fatal("a missing dir must report an error, not zero")
	}
}

// Superseded heads are reported beside ready_heads, never inside it.
func TestCollectReportsSupersededHeads(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	r := Collect(Inputs{Now: now, ReadyKnown: true, ReadyHeads: 1, SupersededHeads: 4})
	if v := r.Fields["ready_heads"]; v.Value != 1 {
		t.Fatalf("ready_heads = %v, want 1", v.Value)
	}
	if v := r.Fields["superseded_heads"]; v.Value != 4 || v.Source == "" {
		t.Fatalf("superseded_heads = %+v, want 4 with a source", v)
	}
}

// Collect stamps the usage fleet's sign-in fingerprint onto each profile
// that SameAccount grouped. The rules then dedupe those profiles.
func TestCollectStampsSharedSignInFingerprint(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	pct := 80.0
	r := Collect(Inputs{
		Now: now,
		Usage: []usagefleet.Row{
			{Provider: "codex", Account: "default", UsedPct: &pct},
			{Provider: "codex", Account: "reg", UsedPct: &pct},
		},
		SameAccount: []agentaccount.SameAccountGroup{{
			Provider: "codex", Fingerprint: "ce0f179ce25f",
			Accounts: []string{"default", "reg"},
		}},
	})
	if len(r.Snapshot.Accounts) != 2 || len(r.Accounts) != 2 {
		t.Fatalf("accounts = snapshot %d rollup %d", len(r.Snapshot.Accounts), len(r.Accounts))
	}
	for _, a := range r.Snapshot.Accounts {
		if a.Fingerprint != "ce0f179ce25f" {
			t.Fatalf("snapshot fingerprint = %q on %s/%s", a.Fingerprint, a.Provider, a.Account)
		}
	}
	for _, a := range r.Accounts {
		if a.Fingerprint != "ce0f179ce25f" {
			t.Fatalf("rollup fingerprint = %q on %s/%s", a.Fingerprint, a.Provider, a.Account)
		}
	}
}
