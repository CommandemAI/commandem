package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/modelpool"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

// tierRow is a fresh subscription row for the fixture usage source.
func tierRow(now time.Time, provider, account, window string, used float64) usagefleet.Row {
	age := int64(60)
	u := used
	return usagefleet.Row{Provider: provider, Account: account, Kind: "subscription", Window: window,
		Evidence: usagefleet.EvidenceReported, UsedPct: &u, Freshness: &age,
		AsOf: now.Add(-time.Minute).UTC().Format(time.RFC3339)}
}

// tierSource replaces the real usage read for one test. It never reads a
// provider; rows are fixtures and the pools come from the private support dir.
func tierSource(t *testing.T, accounts map[string][]string, rows func(now time.Time) []usagefleet.Row) *int {
	t.Helper()
	calls := new(int)
	old := swarmTemplatePoolInputs
	swarmTemplatePoolInputs = func(now time.Time) modelpool.Inputs {
		*calls++
		in := modelpool.Inputs{Accounts: accounts, Now: now}
		if rows != nil {
			in.Rows = rows(now)
		}
		return in
	}
	t.Cleanup(func() { swarmTemplatePoolInputs = old })
	return calls
}

func tierPreview(t *testing.T, name, tmpl string) swarmTemplatePreview {
	t.Helper()
	templateCLISave(t, name, tmpl)
	out := templateCLIOK(t, "run", name, "--json")
	var env struct {
		Plan swarmTemplatePreview `json:"swarm_plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err, out)
	}
	return env.Plan
}

const tierWorkerPool = "schema_version = 1\n[[pool]]\ntier = 'worker'\n[[pool.entry]]\nagent = 'claude'\nmodel = 'sonnet'\naccounts = ['one','two']\n[[pool.entry]]\nagent = 'codex'\n"

func writeTierPools(t *testing.T, f templateCLIFixture, body string) {
	t.Helper()
	templateCLIWrite(t, filepath.Join(f.support, modelpool.File), body)
}

func TestSwarmTemplateTierPreviewShowsChoiceAndConsidered(t *testing.T) {
	f := templateCLISetup(t)
	writeTierPools(t, f, tierWorkerPool)
	tierSource(t, nil, func(now time.Time) []usagefleet.Row {
		return []usagefleet.Row{
			tierRow(now, "claude", "one", "5h", 70), tierRow(now, "claude", "two", "5h", 20),
			tierRow(now, "codex", "default", "5h", 40),
		}
	})
	plan := tierPreview(t, "tp", "name='tp'\n[routing]\ntier='worker'\n[[worker]]\nproject='Alpha'\ntask='one'\n")
	w := plan.Workers[0]
	if w.PoolChoice == nil || !w.PoolChoice.Picked || w.Routing.Agent != "claude" || w.Routing.Model != "sonnet" || w.Routing.Account != "two" {
		t.Fatalf("want claude sonnet on two, got routing %+v choice %+v", w.Routing, w.PoolChoice)
	}
	if len(w.PoolChoice.Considered) != 3 || !strings.Contains(w.PoolChoice.Reason, "worker tier: claude sonnet on two") {
		t.Fatalf("considered/reason: %+v", w.PoolChoice)
	}
	text := templateCLIOK(t, "run", "tp")
	for _, want := range []string{"Tier worker (from routing): claude sonnet on two", "considered:", "claude sonnet on one", "codex"} {
		if !strings.Contains(text, want) {
			t.Fatalf("preview text lacks %q:\n%s", want, text)
		}
	}
}

func TestSwarmTemplateTierUnknownHeadroomFirstDeclaredDisclosed(t *testing.T) {
	f := templateCLISetup(t)
	writeTierPools(t, f, tierWorkerPool)
	tierSource(t, nil, nil)
	plan := tierPreview(t, "tu", "name='tu'\n[[worker]]\nproject='Alpha'\ntask='one'\ntier='worker'\n")
	w := plan.Workers[0]
	if w.Routing.Agent != "claude" || w.Routing.Account != "one" || w.PoolChoice == nil || !w.PoolChoice.HeadroomUnknown {
		t.Fatalf("want first declared with headroom_unknown: %+v / %+v", w.Routing, w.PoolChoice)
	}
	if !strings.Contains(templateCLIOK(t, "run", "tu"), "headroom unknown") {
		t.Fatal("text preview must disclose unknown headroom")
	}
}

func TestSwarmTemplateTierRefusedWhenPoolRefuses(t *testing.T) {
	f := templateCLISetup(t)
	writeTierPools(t, f, "schema_version = 1\nwhen_unknown = 'refuse'\n"+strings.TrimPrefix(tierWorkerPool, "schema_version = 1\n"))
	tierSource(t, nil, nil)
	templateCLISave(t, "tr", "name='tr'\n[[worker]]\nproject='Alpha'\ntask='one'\ntier='worker'\n")
	se := templateCLIFail(t, "run", "tr")
	if !strings.Contains(se, "worker 1") || !strings.Contains(se, "refuse") {
		t.Fatalf("refusal must name the worker and the cause: %s", se)
	}
}

func TestSwarmTemplateNoTierReadsNoUsage(t *testing.T) {
	templateCLISetup(t)
	calls := tierSource(t, nil, nil)
	plan := tierPreview(t, "nt", "name='nt'\n[routing]\nagent='codex'\n[[worker]]\nproject='Alpha'\ntask='one'\n")
	if *calls != 0 || plan.Workers[0].PoolChoice != nil {
		t.Fatalf("a template without tier must not consult usage: calls=%d %+v", *calls, plan.Workers[0].PoolChoice)
	}
	raw, _ := json.Marshal(plan.Workers[0])
	if strings.Contains(string(raw), "pool_choice") {
		t.Fatalf("pool_choice leaked: %s", raw)
	}
}

// The precedence table: worker fields, worker Loadout, worker tier, routing
// fields, routing Loadout, routing tier. A pool only fills what nothing above
// it set, and a layer that fixes the agent leaves the pool unconsulted.
func TestSwarmTemplateTierPrecedenceTable(t *testing.T) {
	f := templateCLISetup(t)
	writeTierPools(t, f, "schema_version = 1\n[[pool]]\ntier = 'worker'\n[[pool.entry]]\nagent = 'claude'\nmodel = 'sonnet'\naccounts = ['one']\n[[pool]]\ntier = 'super'\n[[pool.entry]]\nagent = 'claude'\nmodel = 'opus'\neffort = 'high'\naccounts = ['one']\n")
	tierSource(t, nil, func(now time.Time) []usagefleet.Row { return []usagefleet.Row{tierRow(now, "claude", "one", "5h", 10)} })
	writeTestLoadouts(t, f.support,
		loadout.Loadout{ID: "l1", Name: "codex-lo", Agent: "codex", PermissionMode: "bypassPermissions"},
		loadout.Loadout{ID: "l2", Name: "bare-lo", PermissionMode: "bypassPermissions"})
	cases := []struct {
		name, routing, worker string
		agent, model, tier    string // tier = pool tier that decided ("" = pool not consulted)
	}{
		{"worker tier alone", "", "tier='worker'", "claude", "sonnet", "worker"},
		{"worker explicit agent beats worker tier", "", "tier='worker'\nagent='gemini'", "gemini", "", ""},
		{"worker Loadout agent beats worker tier", "", "tier='worker'\nloadout='codex-lo'", "codex", "", ""},
		{"worker tier beats routing fields", "agent='gemini'", "tier='super'", "claude", "opus", "super"},
		{"worker tier beats routing tier", "tier='worker'", "tier='super'", "claude", "opus", "super"},
		{"routing fields beat routing tier", "agent='gemini'\ntier='worker'", "", "gemini", "", ""},
		{"routing Loadout agent beats routing tier", "loadout='codex-lo'\ntier='worker'", "", "codex", "", ""},
		{"routing tier fills a Loadout that names no agent", "loadout='bare-lo'\ntier='worker'", "", "claude", "sonnet", "worker"},
		{"routing tier alone", "tier='super'", "", "claude", "opus", "super"},
		{"worker explicit model overrides the pool model", "", "tier='worker'\nmodel='haiku'", "claude", "haiku", "worker"},
	}
	for i, c := range cases {
		name := "pt" + string(rune('a'+i))
		routing := ""
		if c.routing != "" {
			routing = "[routing]\n" + c.routing + "\n"
		}
		plan := tierPreview(t, name, "name='"+name+"'\n"+routing+"[[worker]]\nproject='Alpha'\ntask='one'\n"+c.worker+"\n")
		w := plan.Workers[0]
		gotTier := ""
		if w.PoolChoice != nil {
			gotTier = w.PoolChoice.Tier
		}
		if w.Routing.Agent != c.agent || w.Routing.Model != c.model || gotTier != c.tier {
			t.Errorf("%s: want agent=%q model=%q tier=%q, got agent=%q model=%q tier=%q", c.name, c.agent, c.model, c.tier, w.Routing.Agent, w.Routing.Model, gotTier)
		}
	}
}

// Execute: the reason is disclosed on stderr at spawn (even with --yes) and the
// choice is recorded on the swarm worker and the squadron member.
func TestSwarmTemplateTierExecuteDisclosesAndRecords(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	templateCLIWrite(t, filepath.Join(os.Getenv("COMMANDEM_HOME"), modelpool.File),
		"schema_version = 1\n[[pool]]\ntier = 'worker'\n[[pool.entry]]\nagent = 'claude'\nmodel = 'sonnet'\naccounts = ['initial-one','initial-two']\n")
	tierSource(t, nil, func(now time.Time) []usagefleet.Row {
		return []usagefleet.Row{tierRow(now, "claude", "initial-one", "5h", 60), tierRow(now, "claude", "initial-two", "5h", 10)}
	})
	_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "agent=\"claude\"\naccount=\"initial-one\"\nmodel=\"model-0\"\neffort=\"low\"", "tier=\"worker\"", 1)
	if text == string(raw) {
		t.Fatal("INVALID_FIXTURE_REWRITE")
	}
	if _, err = swarmtemplate.Open().Save("foreground", []byte(text)); err != nil {
		t.Fatal(err)
	}
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	if !strings.Contains(se, "worker 1 ("+f.project.Name+") worker tier: claude sonnet on initial-two") || !strings.Contains(se, "skipped claude sonnet on initial-one") {
		t.Fatalf("pool reason not disclosed at spawn: %q", se)
	}
	ex := executionEnvelope(t, out)
	s, err := swarm.Open().LoadReadOnly(ex.SwarmID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Workers[0].PoolReason, "claude sonnet on initial-two") || s.Workers[0].Account != "initial-two" || s.Workers[1].PoolReason != "" {
		t.Fatalf("swarm worker rows: %+v", s.Workers)
	}
	sqs, err := squadron.Open().List()
	if err != nil {
		t.Fatal(err)
	}
	var seen int
	for _, sq := range sqs {
		for _, m := range sq.Members {
			if strings.Contains(m.PoolReason, "claude sonnet on initial-two") && m.Account == "initial-two" {
				seen++
			}
		}
	}
	if seen != 1 {
		t.Fatalf("want exactly one squadron member carrying pool_reason, got %d", seen)
	}
}
