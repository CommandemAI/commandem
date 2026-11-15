package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestStoredPlanApprovalLeavesAnOpenableExecutionRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, _, _ = approveFixture(t)
	s, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Set(&agents.State{Project: "role-fixture", Agent: "claude", Task: "Write the owned fixture file", Plan: "Create agent-output.txt", Phase: agents.Planned, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	code, out, diagnostic := roleVerb(t, "approve", "--in-place", "role-fixture")
	if code != 0 {
		t.Fatalf("owned fake execution failed: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	fresh, err := agents.LoadStoreReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	st := fresh.Get("role-fixture")
	if st == nil || st.RunID == "" {
		t.Fatal("executed plan has no openable run ID")
	}
	run := fresh.GetRun(st.RunID)
	if run == nil || run.Phase != agents.Done || run.Project != "role-fixture" || run.Plan == "" || run.EndedAt.IsZero() {
		t.Fatalf("incomplete durable execution record: %#v", run)
	}
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Execution *struct {
			ExecutionExit     *int   `json:"execution_exit"`
			BranchDisposition string `json:"branch_disposition"`
		} `json:"plan_execution"`
	}
	if err = json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if record.Execution == nil || record.Execution.ExecutionExit == nil || *record.Execution.ExecutionExit != 0 || record.Execution.BranchDisposition != "unknown" {
		t.Fatalf("in-place execution must record observed exit and honest unknown branch disposition: %s", raw)
	}
	if _, err = os.Stat(agents.StorePath()); err != nil {
		t.Fatal(err)
	}
}

func TestStoredPlanApprovalAndDiscardHaveOneWinner(t *testing.T) {
	for _, order := range []string{"discard-first", "claim-first", "stale-replacement"} {
		t.Run(order, func(t *testing.T) {
			_ = storedPlanDiscardFixture(t)
			first, err := agents.LoadStoreReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			old := first.Get("role-fixture")
			revision, err := agents.PlanDiscardRevision(old)
			if err != nil {
				t.Fatal(err)
			}
			second, err := agents.LoadStoreReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			run := &agents.AgentRun{RunID: agents.NewRunID(), Project: old.Project, Task: old.Task, Plan: old.Plan, Agent: old.Agent, Model: old.Model, Effort: old.Effort, Phase: agents.Executing, PID: os.Getpid(), ProcStarted: agents.ProcLstart(os.Getpid()), EnqueuedAt: time.Now().UTC(), StartedAt: time.Now().UTC()}
			switch order {
			case "discard-first":
				if err := second.DiscardPlan(old.Project, revision); err != nil {
					t.Fatal(err)
				}
				if _, err := claimStoredPlanExecution(first, old, run); err == nil || !strings.Contains(err.Error(), "plan was discarded") {
					t.Fatalf("stale approval must lose to discard: %v", err)
				}
			case "claim-first":
				if _, err := claimStoredPlanExecution(first, old, run); err != nil {
					t.Fatal(err)
				}
				if err := second.DiscardPlan(old.Project, revision); err == nil || !strings.Contains(err.Error(), "already approved") {
					t.Fatalf("discard must lose to accepted claim: %v", err)
				}
			case "stale-replacement":
				replacement := *old
				replacement.Plan = "A new plan requiring new review"
				if err := second.Set(&replacement); err != nil {
					t.Fatal(err)
				}
				if _, err := claimStoredPlanExecution(first, old, run); err == nil || !strings.Contains(err.Error(), "revision") {
					t.Fatalf("stale approval must lose to replacement: %v", err)
				}
			}
		})
	}
}

func TestStoredPlanExecutionRecordsBranchAndFailureObservations(t *testing.T) {
	for _, kind := range []string{"kept", "no_changes", "failure"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			_, _, argsLog := approveFixture(t)
			script := os.Getenv("COMMANDEM_CLAUDE_BIN")
			raw, err := os.ReadFile(script)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "no_changes" {
				raw = []byte(strings.Replace(string(raw), "echo changed > agent-output.txt", ":", 1))
			}
			if kind == "failure" {
				raw = append(raw, []byte("exit 7\n")...)
			}
			if err := os.WriteFile(script, raw, 0700); err != nil {
				t.Fatal(err)
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Set(&agents.State{Project: "role-fixture", Agent: "claude", Task: "Owned branch fixture", Plan: "Execute the fixture only", Phase: agents.Planned, CreatedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			code, out, diagnostic := roleVerb(t, "approve", "role-fixture")
			if _, err := os.Stat(argsLog); err != nil {
				t.Fatalf("owned provider did not receive the plan: %v", err)
			}
			after, err := agents.LoadStoreReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			st := after.Get("role-fixture")
			if st == nil || st.RunID == "" {
				t.Fatalf("missing project run link: %#v", st)
			}
			run := after.GetRun(st.RunID)
			if run == nil || run.PlanExecution == nil || run.PlanExecution.ExecutionExit == nil {
				t.Fatalf("missing execution observation: %#v", run)
			}
			expectedCode := 0
			expectedPhase := agents.Done
			expectedBranch := kind
			if kind == "failure" {
				expectedCode = 1
				expectedPhase = agents.Failed
				expectedBranch = "kept"
			}
			if code != expectedCode || *run.PlanExecution.ExecutionExit != expectedCode || run.Phase != expectedPhase || run.PlanExecution.BranchDisposition != expectedBranch || run.WorktreeBranch == "" {
				t.Fatalf("execution observation mismatch: exit=%d run=%#v execution=%#v stdout=%q stderr=%q", code, run, run.PlanExecution, out, diagnostic)
			}
		})
	}
}

func TestStoredPlanCaptureRefusalKeepsBranchDispositionUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, _, argsLog := approveFixture(t)
	script := os.Getenv("COMMANDEM_CLAUDE_BIN")
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "echo changed > agent-output.txt", "mkdir nested-fixture\ngit -C nested-fixture init -q\nprintf uncaptured > nested-fixture/private.txt", 1))
	if err := os.WriteFile(script, raw, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(&agents.State{Project: "role-fixture", Agent: "claude", Task: "Owned capture refusal fixture", Plan: "Execute the owned fixture only", Phase: agents.Planned, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	code, out, diagnostic := roleVerb(t, "approve", "role-fixture")
	if _, err := os.Stat(argsLog); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: provider not reached: %v", err)
	}
	if code != 1 || !strings.Contains(diagnostic, "captur") {
		t.Fatalf("INSTRUMENT_INVALID: capture refusal not received: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	after, err := agents.LoadStoreReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	st := after.Get("role-fixture")
	if st == nil || st.RunID == "" {
		t.Fatal("missing refused execution record")
	}
	run := after.GetRun(st.RunID)
	if run == nil || run.PlanExecution == nil {
		t.Fatal("missing disposition observation")
	}
	if run.PlanExecution.BranchDisposition != agents.PlanBranchUnknown {
		t.Fatalf("uncertain capture reported a known disposition: %q", run.PlanExecution.BranchDisposition)
	}
}
