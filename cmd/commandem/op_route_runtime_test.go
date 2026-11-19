package main

// Additional captured-route boundary controls. Separate from the immutable
// existing-API dispatch baseline; all agent processes are this test executable.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type opRouteRuntimeWitness struct {
	opRouteWitness
	Number           int      `json:"number"`
	Mode             string   `json:"mode"`
	MutationComplete bool     `json:"mutation_complete"`
	ProfileMissing   bool     `json:"profile_missing"`
	ModelsAfter      []string `json:"models_after,omitempty"`
}

func TestOpRouteBoundaryAgentProcess(t *testing.T) {
	if os.Getenv("CM_OP_ROUTE_BOUNDARY") != "1" {
		return
	}
	fail := func(code string) { fmt.Fprintln(os.Stderr, code); os.Exit(92) }
	root, home, state := os.Getenv("CM_OP_ROUTE_ROOT"), os.Getenv("CM_OP_ROUTE_HOME"), os.Getenv("CM_OP_ROUTE_SUPPORT")
	canonicalRoot, er := filepath.EvalSymlinks(root)
	canonicalTemp, et := filepath.EvalSymlinks(os.TempDir())
	rel, e := filepath.Rel(canonicalTemp, canonicalRoot)
	if er != nil || et != nil || e != nil || !filepath.IsAbs(root) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("INSTRUMENT_INVALID_BOUNDARY_ROOT")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if !sameHome(support.Dir(), state) {
		fail("INSTRUMENT_INVALID_BOUNDARY_SUPPORT")
	}
	st, e := agents.LoadStore()
	if e != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_RUNS")
	}
	var run *agents.AgentRun
	for _, r := range st.ListRuns() {
		if r.Task == "op-route-one" {
			if run != nil {
				fail("INSTRUMENT_INVALID_BOUNDARY_DUPLICATE_RUN")
			}
			run = r
		}
	}
	if run == nil || run.Phase != agents.Executing || run.RunID == "" || run.Agent != "claude" || run.SwarmID != "" {
		fail("INSTRUMENT_INVALID_BOUNDARY_PRESPAWN")
	}
	sw, e := swarm.Open().List()
	if e != nil || len(sw) != 0 {
		fail("INSTRUMENT_INVALID_BOUNDARY_SWARM")
	}
	selected := os.Getenv("CLAUDE_CONFIG_DIR")
	resolvedSelected, e := filepath.EvalSymlinks(selected)
	if e != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_PROFILE_HOME")
	}
	rel, e = filepath.Rel(canonicalRoot, resolvedSelected)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		fail("INSTRUMENT_INVALID_BOUNDARY_PROFILE_ESCAPE")
	}
	cwd, e := os.Getwd()
	if e != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_CWD")
	}
	mode := os.Getenv("CM_OP_ROUTE_BOUNDARY_MODE")
	switch mode {
	case "escalate", "plain", "remove-profile", "remove-model", "refresh-unrelated", "missing-cost":
	default:
		fail("INSTRUMENT_INVALID_BOUNDARY_MODE")
	}
	// O_EXCL is a real monotonic sequential-call ledger. No sleeps, polling or
	// success-shaped guessed call count. The fixture has only one active lane.
	var f *os.File
	number := 0
	for n := 1; n <= 4; n++ {
		var err error
		f, err = os.OpenFile(filepath.Join(root, "evidence", fmt.Sprintf("runtime-call-%d.json", n)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			number = n
			break
		}
		if !os.IsExist(err) {
			fail("INSTRUMENT_INVALID_BOUNDARY_LEDGER")
		}
	}
	if number == 0 {
		fail("INSTRUMENT_INVALID_BOUNDARY_EXCESS_CALLS")
	}
	joinedArgs := "\n" + strings.Join(os.Args, "\n") + "\n"
	if number == 1 && !strings.Contains(joinedArgs, "op-route-one") {
		fail("INSTRUMENT_INVALID_BOUNDARY_FIRST_TASK")
	}
	if number > 1 && !strings.Contains(joinedArgs, "\n--resume\nop-route-boundary-session\n") {
		fail("INSTRUMENT_INVALID_BOUNDARY_RESUMED_SESSION")
	}
	w := opRouteRuntimeWitness{opRouteWitness: opRouteWitness{Args: append([]string(nil), os.Args...), Home: selected, WorkingDir: cwd, Run: *run}, Number: number, Mode: mode}
	if number == 1 && mode == "remove-profile" {
		if e := agentaccount.Remove("claude", run.Account); e != nil {
			fail("INSTRUMENT_INVALID_BOUNDARY_PROFILE_REMOVE")
		}
		if _, e := agentaccount.ResolveInspection("claude", run.Account); e == nil {
			fail("INSTRUMENT_INVALID_BOUNDARY_PROFILE_NOT_REMOVED")
		}
		w.MutationComplete, w.ProfileMissing = true, true
	}
	if number == 1 && (mode == "remove-model" || mode == "refresh-unrelated") {
		p := filepath.Join(selected, "cache", "model-catalog", "synthetic-cc.json")
		info, e := os.Lstat(p)
		if e != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG_FILE")
		}
		b, e := os.ReadFile(p)
		if e != nil {
			fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG_READ")
		}
		var doc map[string]any
		if json.Unmarshal(b, &doc) != nil {
			fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG_JSON")
		}
		catalog, ok := doc["catalog"].(map[string]any)
		if !ok {
			fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG")
		}
		config, ok := catalog["config"].(map[string]any)
		if !ok {
			fail("INSTRUMENT_INVALID_BOUNDARY_CONFIG")
		}
		models, ok := config["models"].([]any)
		if !ok {
			fail("INSTRUMENT_INVALID_BOUNDARY_MODELS")
		}
		if mode == "remove-model" {
			kept := []any{}
			removed := 0
			for _, item := range models {
				m, ok := item.(map[string]any)
				if !ok {
					fail("INSTRUMENT_INVALID_BOUNDARY_MODEL_ITEM")
				}
				name, _ := m["short_name"].(string)
				if strings.EqualFold(name, run.Model) {
					removed++
					continue
				}
				kept = append(kept, item)
			}
			if removed != 1 {
				fail("INSTRUMENT_INVALID_BOUNDARY_SELECTED_MODEL")
			}
			config["models"] = kept
		} else {
			fetched, ok := doc["fetchedAt"].(float64)
			if !ok {
				fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG_TIME")
			}
			doc["fetchedAt"] = fetched + 1000
			config["models"] = append(models, map[string]any{"id": "synthetic-unrelated", "short_name": "Unrelated", "section": "main", "thinking": map[string]any{"type": "effort", "effort_options": []any{map[string]any{"id": "low"}}}})
		}
		b, e = json.Marshal(doc)
		if e != nil || os.WriteFile(p, b, 0600) != nil {
			fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG_WRITE")
		}
		admitted, e := claudesrc.ModelsAt(selected)
		if e != nil {
			fail("INSTRUMENT_INVALID_BOUNDARY_CATALOG_READBACK")
		}
		selectedPresent, unrelatedPresent := false, false
		for _, name := range admitted.Models {
			selectedPresent = selectedPresent || name == run.Model
			unrelatedPresent = unrelatedPresent || name == "unrelated"
		}
		if mode == "remove-model" && selectedPresent {
			fail("INSTRUMENT_INVALID_BOUNDARY_MODEL_NOT_REMOVED")
		}
		if mode == "refresh-unrelated" && (!selectedPresent || !unrelatedPresent || admitted.FetchedAt != 1791941287198) {
			fail("INSTRUMENT_INVALID_BOUNDARY_UNRELATED_REFRESH")
		}
		w.MutationComplete, w.ModelsAfter = true, admitted.Models
	}
	b, e := json.Marshal(w)
	if e != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_WITNESS")
	}
	_, we := f.Write(b)
	ce := f.Close()
	if we != nil || ce != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_WITNESS_WRITE")
	}
	result := "AUTOPILOT_DONE"
	if number == 1 {
		switch mode {
		case "escalate":
			result = "ESCALATE: Need a different route"
		case "remove-profile", "remove-model", "refresh-unrelated":
			result = "Continue the original assigned task on the next turn."
		}
	}
	// Claude establishes continuation identity on system/init, not result.
	// Emit the actual protocol frame so the next turn really resumes.
	if e := json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "system", "subtype": "init", "session_id": "op-route-boundary-session"}); e != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_INIT")
	}
	event := map[string]any{"type": "result", "subtype": "success", "result": result, "session_id": "op-route-boundary-session"}
	if mode != "missing-cost" {
		event["total_cost_usd"] = 0.01
	}
	if e := json.NewEncoder(os.Stdout).Encode(event); e != nil {
		fail("INSTRUMENT_INVALID_BOUNDARY_RESULT")
	}
}

func opRouteBoundaryFixture(t *testing.T, mode string) opRouteFixture {
	t.Helper()
	f := newOpRouteFixture(t)
	f.operation.Stages[0].Lanes = f.operation.Stages[0].Lanes[:1]
	f.operation.Caps.MaxTurns = 4
	t.Setenv("CM_OP_ROUTE_BOUNDARY", "1")
	t.Setenv("CM_OP_ROUTE_BOUNDARY_MODE", mode)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(f.root, "fake-boundary-claude")
	script := "#!/bin/sh\nexec " + opRouteQuote(self) + " -test.run='^TestOpRouteBoundaryAgentProcess$' -- \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	// A leaked live super escalation would use this different model/Profile.
	if code, out := execVerb(t, "roles", "set", "super", "claude/opus@high", "--account", "op-route-drift"); code != 0 {
		t.Fatalf("INSTRUMENT_INVALID_BOUNDARY_SUPER: %d %s", code, out)
	}
	return f
}

func opRouteBoundaryRead(t *testing.T, f opRouteFixture) []opRouteRuntimeWitness {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(f.root, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	result := []opRouteRuntimeWitness{}
	for n := 1; n <= len(entries); n++ {
		b, err := os.ReadFile(filepath.Join(f.root, "evidence", fmt.Sprintf("runtime-call-%d.json", n)))
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID_BOUNDARY_LEDGER_JOIN:", err)
		}
		var w opRouteRuntimeWitness
		if err := json.Unmarshal(b, &w); err != nil || w.Number != n || w.Run.RunID == "" || w.Run.Phase != agents.Executing {
			t.Fatalf("INSTRUMENT_INVALID_BOUNDARY_WITNESS: %+v %v", w, err)
		}
		result = append(result, w)
	}
	if len(result) == 0 {
		t.Fatal("INSTRUMENT_INVALID_BOUNDARY_NO_PROCESS")
	}
	return result
}

func opRouteBoundaryDispatch(t *testing.T, f opRouteFixture, o *operation.Operation) orchestrate.SubResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	lanes, results, err := opDispatchStage(ctx, o, 0)
	if err != nil || len(lanes) != 1 || len(results) != 1 || results[0].RunID == "" {
		t.Fatalf("INSTRUMENT_INVALID_BOUNDARY_DISPATCH: lanes=%d results=%+v err=%v", len(lanes), results, err)
	}
	return results[0]
}

func opRouteBoundaryCount(t *testing.T, value any) int {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if json.Unmarshal(b, &wire) != nil {
		t.Fatal("INSTRUMENT_INVALID_BOUNDARY_COUNT_JSON")
	}
	n, _ := wire["route_escalation_refusals"].(float64)
	return int(n)
}

func opRouteBoundaryAssertEscalation(t *testing.T, f opRouteFixture, result orchestrate.SubResult, w []opRouteRuntimeWitness) {
	t.Helper()
	if len(w) != 2 {
		t.Fatalf("FROZEN_ESCALATION_PROVIDER_COUNT: got%d want2; result=%+v", len(w), result)
	}
	if result.Reason != "sentinel" || result.Err != "" || result.Turns != 3 || opRouteBoundaryCount(t, result) != 1 {
		t.Errorf("FROZEN_ESCALATION_DID_NOT_CONTINUE: result=%+v count=%d", result, opRouteBoundaryCount(t, result))
	}
	lane := f.operation.Stages[0].Lanes[0]
	for _, call := range w {
		opRouteAssertDelivered(t, call.opRouteWitness, lane.Model, lane.Account, f.homes[lane.Account], lane.MissionRef)
		if call.Run.RunID != result.RunID {
			t.Error("INSTRUMENT_INVALID_BOUNDARY_RESULT_JOIN")
		}
	}
	joined := strings.Join(w[1].Args, "\n")
	if !strings.Contains(joined, "This Operation route is frozen.") || !strings.Contains(joined, "Continue with the authorized agent, model and Profile.") {
		t.Error("FROZEN_ESCALATION_GUIDANCE_NOT_DELIVERED_TO_WORKER")
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, receipt := range receipts {
		if receipt.RunID == result.RunID {
			matched++
			if opRouteBoundaryCount(t, receipt) != 1 {
				t.Error("FROZEN_ESCALATION_RECEIPT_COUNT_MISSING")
			}
		}
	}
	if matched != 1 {
		t.Errorf("FROZEN_ESCALATION_RECEIPT_JOIN: got%d want1", matched)
	}
}

func TestOpRouteFrozenEscalationReturnsGuidanceAndWorkerContinues(t *testing.T) {
	f := opRouteBoundaryFixture(t, "escalate")
	o := f.authorize(t)
	result := opRouteBoundaryDispatch(t, f, o)
	opRouteBoundaryAssertEscalation(t, f, result, opRouteBoundaryRead(t, f))
}

func TestOpRouteFrozenEscalationPersistsLaneRefusalCount(t *testing.T) {
	f := opRouteBoundaryFixture(t, "escalate")
	o := f.authorize(t)
	// Run the real stage-persistence path. Later outcome-gate integration may
	// refuse this no-edit fake; its verdict is separate from route delivery.
	code, out := execVerbStdout(t, "op", "start", o.ID, "--execute", "--yes", "--json")
	saved, err := operation.Open().Load(o.ID)
	if err != nil || len(saved.Stages) != 1 || len(saved.Stages[0].Lanes) != 1 {
		t.Fatalf("INSTRUMENT_INVALID_BOUNDARY_SAVED: %v", err)
	}
	calls := opRouteBoundaryRead(t, f)
	if len(calls) != 2 {
		t.Fatalf("FROZEN_ESCALATION_LANE_PROVIDER_COUNT: %d (exit%d)", len(calls), code)
	}
	lane := saved.Stages[0].Lanes[0]
	if opRouteBoundaryCount(t, lane) != 1 || lane.RunID != calls[0].Run.RunID {
		t.Errorf("FROZEN_ESCALATION_LANE_COUNT_MISSING: count=%d run_join=%t (exit%d, output_bytes%d)", opRouteBoundaryCount(t, lane), lane.RunID == calls[0].Run.RunID, code, len(out))
	}
	if !strings.Contains(strings.Join(calls[1].Args, "\n"), "This Operation route is frozen.") {
		t.Error("FROZEN_ESCALATION_LANE_GUIDANCE_NOT_DELIVERED")
	}
}

func TestOpRouteFrozenPlainTurnHasNoEscalationRefusal(t *testing.T) {
	f := opRouteBoundaryFixture(t, "plain")
	o := f.authorize(t)
	result := opRouteBoundaryDispatch(t, f, o)
	calls := opRouteBoundaryRead(t, f)
	if len(calls) != 1 || result.Reason != "sentinel" || result.Err != "" || result.Turns != 1 || opRouteBoundaryCount(t, result) != 0 {
		t.Errorf("FROZEN_PLAIN_CHANGED: calls%d result%+v", len(calls), result)
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, receipt := range receipts {
		if receipt.RunID == result.RunID {
			matched++
			if opRouteBoundaryCount(t, receipt) != 0 {
				t.Error("FROZEN_PLAIN_FALSE_REFUSAL")
			}
		}
	}
	if matched != 1 {
		t.Error("INSTRUMENT_INVALID_PLAIN_RECEIPT_JOIN")
	}
}

func TestOpRouteFrozenBoundaryRefusesRemovedProfileOrModel(t *testing.T) {
	for _, mode := range []string{"remove-profile", "remove-model"} {
		t.Run(mode, func(t *testing.T) {
			f := opRouteBoundaryFixture(t, mode)
			o := f.authorize(t)
			result := opRouteBoundaryDispatch(t, f, o)
			calls := opRouteBoundaryRead(t, f)
			if !calls[0].MutationComplete || (mode == "remove-profile" && !calls[0].ProfileMissing) {
				t.Fatal("INSTRUMENT_INVALID_MUTATION_NOT_DELIVERED")
			}
			if len(calls) != 1 {
				t.Errorf("STALE_ROUTE_PROVIDER_SENT_AFTER_MUTATION: calls%d", len(calls))
			}
			if result.Reason != "error" || !strings.Contains(strings.ToLower(result.Err), "route") || result.Turns != 2 {
				t.Errorf("STALE_ROUTE_NOT_REFUSED_AT_NEXT_BOUNDARY: %+v", result)
			}
			if opRouteBoundaryCount(t, result) != 0 {
				t.Error("STALE_ROUTE_FALSE_ESCALATION_COUNT")
			}
		})
	}
}

func TestOpRouteFrozenBoundaryAllowsUnrelatedCatalogRefresh(t *testing.T) {
	f := opRouteBoundaryFixture(t, "refresh-unrelated")
	o := f.authorize(t)
	result := opRouteBoundaryDispatch(t, f, o)
	calls := opRouteBoundaryRead(t, f)
	if !calls[0].MutationComplete {
		t.Fatal("INSTRUMENT_INVALID_REFRESH_NOT_DELIVERED")
	}
	if len(calls) != 2 || result.Reason != "sentinel" || result.Err != "" || result.Turns != 2 {
		t.Errorf("UNRELATED_REFRESH_WRONGLY_INVALIDATES_ROUTE: calls%d result%+v", len(calls), result)
	}
	for _, call := range calls {
		lane := f.operation.Stages[0].Lanes[0]
		opRouteAssertDelivered(t, call.opRouteWitness, lane.Model, lane.Account, f.homes[lane.Account], lane.MissionRef)
	}
}

func TestOpRouteUnknownModeCannotFallBackToLiveDispatch(t *testing.T) {
	f := newOpRouteFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, err := runAcrossProjects(ctx, []projectAssignment{{proj: f.projects[0], task: "op-route-one", route: &initialWorkerRoute{frozen: &operation.AuthorizedRoute{Mode: "future-unreviewed-mode"}}}}, acrossRunOpts{fanout: 1, maxTurns: 1, maxBudget: 1, kind: "op", branchTag: "route-unknown"})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "mode") {
		t.Errorf("UNKNOWN_ROUTE_MODE_USED_LIVE_ROUTING: %v", err)
	}
	f.assertNoDispatch(t)
}

func TestOpDispatchEnforcesPersistedLaneBudget(t *testing.T) {
	f := opRouteBoundaryFixture(t, "refresh-unrelated")
	f.operation.Stages[0].Lanes[0].MaxBudgetUSD = 0.005
	f.operation.Stages[0].Lanes[0].MaxTurns = 2
	o := f.authorize(t)
	result := opRouteBoundaryDispatch(t, f, o)
	witnesses := opRouteBoundaryRead(t, f)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := store.GetRun(result.RunID)
	if run == nil || run.Phase != agents.Failed || run.Reason != "budget" || run.MaxBudgetUSD != 0.005 || run.MaxTurns != 2 || run.SpentUSD != 0.01 || len(witnesses) != 1 {
		t.Fatalf("run=%+v result=%+v fake calls=%d; want one charged turn and a budget stop", run, result, len(witnesses))
	}
	for i, arg := range witnesses[0].Args {
		if arg == "--max-budget-usd" && i+1 < len(witnesses[0].Args) && witnesses[0].Args[i+1] == "0.0050" {
			return
		}
	}
	t.Fatal("fake Claude did not receive the lane's remaining budget")
}

func TestOpDispatchRefusesFurtherTurnsAtSavedCaps(t *testing.T) {
	for _, tc := range []struct {
		name, mode, reason string
		usd                float64
		turns, unknown     int
	}{
		{"missing-cost", "missing-cost", "budget", 3, 25, 1},
		{"turn-limit", "refresh-unrelated", "max-turns", 0, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := opRouteBoundaryFixture(t, tc.mode)
			f.operation.Stages[0].Lanes[0].MaxBudgetUSD = tc.usd
			f.operation.Stages[0].Lanes[0].MaxTurns = tc.turns
			result := opRouteBoundaryDispatch(t, f, f.authorize(t))
			calls := opRouteBoundaryRead(t, f)
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := store.GetRun(result.RunID)
			if run == nil || run.Phase != agents.Failed || run.Reason != tc.reason || run.UnreportedTurns != tc.unknown || len(calls) != 1 {
				t.Fatalf("run=%+v, result=%+v, calls=%d; want one call and %s", run, result, len(calls), tc.reason)
			}
		})
	}
}
