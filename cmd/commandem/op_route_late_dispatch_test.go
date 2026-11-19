package main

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
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestOpRouteLateGeminiAgentProcess(t *testing.T) {
	if os.Getenv("CM_OP_LATE_GEMINI") != "1" {
		return
	}
	fail := func(code string) { fmt.Fprintln(os.Stderr, code); os.Exit(94) }
	root, home, state := os.Getenv("CM_OP_ROUTE_ROOT"), os.Getenv("CM_OP_ROUTE_HOME"), os.Getenv("CM_OP_ROUTE_SUPPORT")
	cr, er := filepath.EvalSymlinks(root)
	ct, et := filepath.EvalSymlinks(os.TempDir())
	rel, e := filepath.Rel(ct, cr)
	if er != nil || et != nil || e != nil || !filepath.IsAbs(root) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("INSTRUMENT_INVALID_LATE_ROOT")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if !sameHome(support.Dir(), state) {
		fail("INSTRUMENT_INVALID_LATE_SUPPORT")
	}
	if !strings.Contains(strings.Join(os.Args, "\n"), "op-route-one") {
		fail("INSTRUMENT_INVALID_LATE_TASK")
	}
	st, e := agents.LoadStore()
	if e != nil {
		fail("INSTRUMENT_INVALID_LATE_STORE")
	}
	var run *agents.AgentRun
	for _, r := range st.ListRuns() {
		if r.Task == "op-route-one" {
			if run != nil {
				fail("INSTRUMENT_INVALID_LATE_DUPLICATE")
			}
			run = r
		}
	}
	if run == nil || run.Agent != "gemini" || run.RunID == "" || run.Phase != agents.Executing || run.SwarmID != "" || run.SwarmWorker != "" {
		fail("INSTRUMENT_INVALID_LATE_PRESPAWN")
	}
	all, e := swarm.Open().List()
	if e != nil || len(all) != 0 {
		fail("INSTRUMENT_INVALID_LATE_SWARM")
	}
	selected := os.Getenv("GEMINI_CLI_HOME")
	cs, e := filepath.EvalSymlinks(selected)
	if e != nil {
		fail("INSTRUMENT_INVALID_LATE_HOME")
	}
	rel, e = filepath.Rel(cr, cs)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		fail("INSTRUMENT_INVALID_LATE_HOME_ESCAPE")
	}
	cwd, e := os.Getwd()
	if e != nil {
		fail("INSTRUMENT_INVALID_LATE_CWD")
	}
	b, e := json.Marshal(opRouteWitness{Args: append([]string(nil), os.Args...), Home: selected, WorkingDir: cwd, Run: *run})
	if e != nil {
		fail("INSTRUMENT_INVALID_LATE_WITNESS")
	}
	f, e := os.OpenFile(filepath.Join(root, "evidence", "late-gemini.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		fail("INSTRUMENT_INVALID_LATE_WITNESS_CREATE")
	}
	_, we := f.Write(b)
	ce := f.Close()
	if we != nil || ce != nil {
		fail("INSTRUMENT_INVALID_LATE_WITNESS_WRITE")
	}
	// Same fake Gemini stream shape admitted by the existing routing fixture.
	enc := json.NewEncoder(os.Stdout)
	for _, event := range []map[string]any{{"type": "init", "session_id": "op-route-late-gemini"}, {"type": "message", "role": "assistant", "content": "AUTOPILOT_DONE"}, {"type": "result", "status": "success"}} {
		if enc.Encode(event) != nil {
			fail("INSTRUMENT_INVALID_LATE_RESULT")
		}
	}
}

func TestOpRouteLateGeminiUsesReviewedAgentAndActualGateFloor(t *testing.T) {
	for _, mode := range []string{"compatible-live-gemini-role", "opposed-live-claude-role"} {
		t.Run(mode, func(t *testing.T) {
			f := newOpRouteFixture(t)
			f.operation.Stages[0].Lanes = f.operation.Stages[0].Lanes[:1]
			lane := &f.operation.Stages[0].Lanes[0]
			lane.Agent, lane.Model, lane.Account = "gemini", "synthetic-gemini", "op-route-gemini"
			profile, err := agentaccount.Resolve("gemini", "op-route-gemini")
			if err != nil || profile.Home == "" {
				t.Fatalf("INSTRUMENT_INVALID_LATE_PROFILE: %+v %v", profile, err)
			}
			// Named private home also contains the opposed-role arm's inherited Gemini
			// native default. This is not an account freeze or credential claim.
			t.Setenv("GEMINI_CLI_HOME", profile.Home)
			expectedModel := ""
			if mode == "compatible-live-gemini-role" {
				if code, out := execVerb(t, "roles", "set", "worker", "gemini/synthetic-gemini", "--account", "op-route-gemini"); code != 0 {
					t.Fatalf("INSTRUMENT_INVALID_LATE_ROLE: %d %s", code, out)
				}
				expectedModel = "synthetic-gemini"
			}
			live := resolveTaskRunRole(f.projects[0], "implement", lane.Task, "", "", "")
			expectedLiveAgent := "claude"
			if mode == "compatible-live-gemini-role" {
				expectedLiveAgent = "gemini"
			}
			if live.Agent != expectedLiveAgent {
				t.Fatalf("INSTRUMENT_INVALID_LATE_ROLE_DELIVERY: %+v", live)
			}
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			fake := filepath.Join(f.root, "fake-late-gemini")
			if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec "+opRouteQuote(self)+" -test.run='^TestOpRouteLateGeminiAgentProcess$' -- \"$@\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CM_OP_LATE_GEMINI", "1")
			t.Setenv("COMMANDEM_GEMINI_BIN", fake)
			o := f.authorize(t)
			authorized := o.Stages[0].Lanes[0].AuthorizedRoute
			if authorized == nil || authorized.Mode != operation.RouteModeResolvedAtDispatch || authorized.Binding.Agent != "gemini" || authorized.Binding.Model != "" || authorized.Binding.Account != "" {
				t.Fatalf("LATE_ROUTE_FALSE_FREEZE_OR_WRONG_AGENT: %+v", authorized)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			lanes, results, err := opDispatchStage(ctx, o, 0)
			if err != nil || len(lanes) != 1 || len(results) != 1 {
				t.Fatalf("LATE_REVIEWED_GATE_DISPATCH_REJECTED: lanes%d results%+v err%v", len(lanes), results, err)
			}
			b, err := os.ReadFile(filepath.Join(f.root, "evidence", "late-gemini.json"))
			if err != nil {
				t.Fatal("INSTRUMENT_INVALID_LATE_PROCESS_NOT_DELIVERED:", err)
			}
			var witness opRouteWitness
			if err := json.Unmarshal(b, &witness); err != nil || witness.Run.RunID == "" {
				t.Fatalf("INSTRUMENT_INVALID_LATE_WITNESS: %+v %v", witness, err)
			}
			result := results[0]
			if result.RunID != witness.Run.RunID || result.Reason != "sentinel" || result.Err != "" || result.Turns != 1 {
				t.Errorf("LATE_GEMINI_OUTCOME: %+v", result)
			}
			if witness.Run.Agent != "gemini" || witness.Run.Model != expectedModel || witness.Run.Account != "op-route-gemini" || !sameHome(witness.Home, profile.Home) {
				t.Errorf("LATE_GEMINI_WRONG_RUNTIME: agent%s model%s account%s home_matches%t", witness.Run.Agent, witness.Run.Model, witness.Run.Account, sameHome(witness.Home, profile.Home))
			}
			joined := "\n" + strings.Join(witness.Args, "\n") + "\n"
			if expectedModel != "" {
				if !strings.Contains(joined, "\n-m\n"+expectedModel+"\n") {
					t.Error("LATE_GEMINI_LIVE_MODEL_NOT_DELIVERED")
				}
			} else if strings.Contains(joined, "\n-m\n") || strings.Contains(joined, "haiku") {
				t.Error("LATE_GEMINI_FOREIGN_MODEL_LEAKED")
			}
			frozenGate := o.Stages[0].Lanes[0].GateContract
			if frozenGate == nil || witness.Run.GateContract == nil || witness.Run.GateContractID != frozenGate.ID || witness.Run.GateContractRevision != frozenGate.Revision || witness.Run.MissionRef != lane.MissionRef {
				t.Error("LATE_GEMINI_REAL_MISSION_GATE_NOT_CARRIED")
			}
			if witness.Run.VerifyCmd != "" {
				t.Errorf("LATE_GEMINI_FAKE_EXECUTABLE_VERIFIER: %q", witness.Run.VerifyCmd)
			}
			if entries, err := os.ReadDir(filepath.Join(f.root, "evidence")); err != nil || len(entries) != 1 {
				t.Errorf("LATE_GEMINI_UNEXPECTED_PROVIDER_CALLS: %d %v", len(entries), err)
			}
		})
	}
}
