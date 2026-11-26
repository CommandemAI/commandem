package modelpool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/usagefleet"
)

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func f(v float64) *float64 { return &v }

func row(provider, account, window string, used *float64, ageSec int64) usagefleet.Row {
	a := ageSec
	r := usagefleet.Row{Provider: provider, Account: account, Kind: "subscription", Window: window,
		Evidence: usagefleet.EvidenceReported, UsedPct: used, Freshness: &a,
		AsOf: now.Add(-time.Duration(ageSec) * time.Second).Format(time.RFC3339)}
	if used == nil {
		r.Evidence = usagefleet.EvidenceUnreported
		r.Freshness, r.AsOf = nil, ""
	}
	return r
}

func pools(whenUnknown string, entries ...Entry) Pools {
	return Pools{SchemaVersion: 1, WhenUnknown: whenUnknown, Pool: []Pool{{Tier: "worker", Entry: entries}}}
}

func ent(agent, model string, accts ...string) Entry {
	return Entry{Agent: agent, Model: model, Accounts: accts}
}

func pick(p Pools, rows []usagefleet.Row, lanes map[string]int) Choice {
	return Pick("worker", Inputs{Pools: p, Rows: rows, LiveLanes: lanes, Now: now})
}

func TestHighestHeadroomWins(t *testing.T) {
	rows := []usagefleet.Row{
		row("claude", "default", "5h", f(10), 60), row("claude", "default", "7d", f(70), 60),
		row("codex", "default", "5h", f(20), 60), row("codex", "default", "7d", f(30), 60),
	}
	c := pick(pools(FirstDeclared, ent("claude", "sonnet"), ent("codex", "gpt-5")), rows, nil)
	if c.Agent != "codex" || c.HeadroomUnknown {
		t.Fatalf("want codex (binding 70 vs 30), got %+v", c)
	}
	if len(c.Considered) != 2 || !strings.Contains(c.Reason, "skipped claude sonnet") {
		t.Fatalf("reason/considered: %q %d", c.Reason, len(c.Considered))
	}
}

func TestUnknownNeverOutranksKnown(t *testing.T) {
	rows := []usagefleet.Row{row("claude", "default", "5h", f(85), 60), row("claude", "default", "7d", f(85), 60)}
	// gemini declared first with no rows: unknown. claude known at 15% headroom.
	c := pick(pools(FirstDeclared, ent("gemini", ""), ent("claude", "sonnet")), rows, nil)
	if c.Agent != "claude" || c.HeadroomUnknown {
		t.Fatalf("known must beat unknown: %+v", c)
	}
}

func TestAllUnknownFallbackDisclosed(t *testing.T) {
	c := pick(pools(FirstDeclared, ent("claude", "sonnet"), ent("codex", "")), nil, nil)
	if !c.Picked || c.Agent != "claude" || !c.HeadroomUnknown {
		t.Fatalf("want first declared with headroom_unknown: %+v", c)
	}
	if !strings.Contains(c.Reason, "headroom unknown") {
		t.Fatalf("reason must disclose: %q", c.Reason)
	}
}

func TestAllUnknownRefuse(t *testing.T) {
	c := pick(pools(Refuse, ent("claude", "sonnet"), ent("codex", "")), nil, nil)
	if c.Picked || !c.Refused || len(c.Considered) != 2 || !strings.Contains(c.Reason, "refuse") {
		t.Fatalf("want refusal with table: %+v", c)
	}
}

func TestStaleIsUnknown(t *testing.T) {
	stale := int64(usagefleet.CacheStaleAfter/time.Second) + 60
	rows := []usagefleet.Row{
		row("claude", "default", "5h", f(1), stale), row("claude", "default", "7d", f(1), stale),
		row("codex", "default", "5h", f(60), 30), row("codex", "default", "7d", f(60), 30),
	}
	c := pick(pools(FirstDeclared, ent("claude", "sonnet"), ent("codex", "")), rows, nil)
	if c.Agent != "codex" {
		t.Fatalf("stale 1%% must not beat fresh 60%%: %+v", c)
	}
	if c.Considered[0].State != StateUnknown {
		t.Fatalf("stale row must be unknown, got %s", c.Considered[0].State)
	}
}

func TestPartialWindowsUnknown(t *testing.T) {
	rows := []usagefleet.Row{row("claude", "default", "5h", f(5), 10), row("claude", "default", "7d", nil, 0)}
	c := pick(pools(FirstDeclared, ent("claude", "sonnet")), rows, nil)
	if c.Considered[0].State != StateUnknown || !c.HeadroomUnknown {
		t.Fatalf("one unreported window makes the account unknown: %+v", c)
	}
}

func TestOverCapIneligibleAndNeverFallback(t *testing.T) {
	rows := []usagefleet.Row{row("claude", "default", "5h", f(95), 10), row("claude", "default", "7d", f(20), 10)}
	c := pick(pools(FirstDeclared, ent("claude", "sonnet")), rows, nil)
	if c.Picked || !c.Refused || c.Considered[0].State != StateIneligible {
		t.Fatalf("over cap must not be picked even under first_declared: %+v", c)
	}
	// Per-entry cap.
	rows = []usagefleet.Row{row("claude", "default", "5h", f(50), 10), row("claude", "default", "7d", f(20), 10)}
	e := ent("claude", "sonnet")
	e.MaxUsedPct = 40
	c = pick(pools(FirstDeclared, e), rows, nil)
	if c.Picked || !strings.Contains(c.Considered[0].WhyNot, "over cap 40") {
		t.Fatalf("custom cap: %+v", c)
	}
}

func TestUnknownFallbackSkipsIneligible(t *testing.T) {
	rows := []usagefleet.Row{row("claude", "default", "5h", f(99), 10), row("claude", "default", "7d", f(99), 10)}
	c := pick(pools(FirstDeclared, ent("claude", "sonnet"), ent("gemini", "")), rows, nil)
	if c.Agent != "gemini" || !c.HeadroomUnknown {
		t.Fatalf("fallback must skip ineligible: %+v", c)
	}
}

func TestTieBreakLanesThenOrder(t *testing.T) {
	rows := []usagefleet.Row{
		row("claude", "a", "5h", f(30), 10), row("claude", "a", "7d", f(30), 10),
		row("claude", "b", "5h", f(30), 10), row("claude", "b", "7d", f(30), 10),
	}
	p := pools(FirstDeclared, ent("claude", "sonnet", "a", "b"))
	c := pick(p, rows, nil)
	if c.Account != "a" {
		t.Fatalf("equal everything: pool order, got %s", c.Account)
	}
	c = pick(p, rows, map[string]int{LaneKey("claude", "a"): 2})
	if c.Account != "b" {
		t.Fatalf("fewer live lanes wins ties, got %s", c.Account)
	}
	for i := 0; i < 20; i++ {
		if pick(p, rows, nil).Account != "a" {
			t.Fatal("non-deterministic")
		}
	}
}

func TestStarExpandsBoundAccounts(t *testing.T) {
	rows := []usagefleet.Row{
		row("claude", "work", "5h", f(40), 10), row("claude", "work", "7d", f(40), 10),
		row("claude", "personal", "5h", f(10), 10), row("claude", "personal", "7d", f(10), 10),
	}
	c := Pick("worker", Inputs{Pools: pools(FirstDeclared, ent("claude", "sonnet", "*")),
		Accounts: map[string][]string{"claude": {"work", "personal"}}, Rows: rows, Now: now})
	if c.Account != "personal" || len(c.Considered) != 2 {
		t.Fatalf("%+v", c)
	}
}

func TestNotApplicableWindowIgnored(t *testing.T) {
	na := row("claude", "default", "5h", nil, 0)
	na.Evidence = usagefleet.EvidenceNotApplicable
	rows := []usagefleet.Row{na, row("claude", "default", "7d", f(20), 10)}
	c := pick(pools(FirstDeclared, ent("claude", "sonnet")), rows, nil)
	if c.HeadroomUnknown || c.Agent != "claude" {
		t.Fatalf("not-applicable window is not unknown: %+v", c)
	}
}

func TestEmptyTierRefuses(t *testing.T) {
	c := Pick("nosuch", Inputs{Pools: pools(FirstDeclared), Now: now})
	if c.Picked || !c.Refused {
		t.Fatalf("%+v", c)
	}
}

func TestDefaultsCoverEveryTier(t *testing.T) {
	d := Defaults()
	for _, tier := range []string{"super", "worker", "research", "trivial"} {
		c := Pick(tier, Inputs{Pools: d, Now: now})
		if !c.Picked || !c.HeadroomUnknown {
			t.Fatalf("%s: %+v", tier, c)
		}
	}
}

func TestParseAndLoad(t *testing.T) {
	good := "schema_version = 1\nwhen_unknown = \"refuse\"\n[[pool]]\ntier = \"super\"\n[[pool.entry]]\nagent = \"claude\"\nmodel = \"opus\"\naccounts = [\"*\"]\nmax_used_pct = 80\n"
	p, err := Parse([]byte(good))
	if err != nil || p.WhenUnknown != Refuse || p.Pool[0].Entry[0].MaxUsedPct != 80 {
		t.Fatalf("%+v %v", p, err)
	}
	for name, bad := range map[string]string{
		"newer":  "schema_version = 2\n",
		"tier":   "[[pool]]\ntier = \"bogus\"\n",
		"policy": "when_unknown = \"maybe\"\n",
		"agent":  "[[pool]]\ntier = \"super\"\n[[pool.entry]]\nmodel = \"x\"\n",
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, File)
	if l, note, err := Load(path); err != nil || note != "" || len(l.Pool) != 4 {
		t.Fatalf("absent: %v %q", err, note)
	}
	_ = os.WriteFile(path, []byte(good), 0o600)
	l, _, err := Load(path)
	if err != nil || len(l.Pool) != 4 || l.WhenUnknown != Refuse {
		t.Fatalf("merge defaults for omitted tiers: %+v %v", l, err)
	}
	_ = os.WriteFile(path, []byte("schema_version = 9\n"), 0o600)
	if _, _, err := Load(path); err == nil {
		t.Fatal("newer schema must error")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("newer-schema file must be left in place")
	}
	_ = os.WriteFile(path, []byte("= not toml ["), 0o600)
	l, note, err := Load(path)
	if err != nil || note == "" || len(l.Pool) != 4 {
		t.Fatalf("corrupt: %v %q", err, note)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatal("corrupt must be quarantined")
	}
}
