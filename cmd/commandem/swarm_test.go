package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/spf13/cobra"
	"strings"
	"testing"
	"time"
)

func TestSwarmVerbRegistersAllFlags(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"swarm"})
	if err != nil || cmd == root {
		t.Fatal("swarm not registered")
	}
	if cmd.GroupID != "agent" {
		t.Fatalf("swarm category: %q", cmd.GroupID)
	}
	for name, kind := range map[string]string{"json": "bool", "n": "int", "all": "bool", "md": "bool", "worker": "string", "max-budget-usd": "float64", "max-turns": "int", "verify": "string", "execute": "bool", "assist": "bool", "param": "stringArray", "detach": "bool", "yes": "bool", "from": "string", "file": "string", "version": "int", "clear": "bool", "primary": "bool"} {
		f := cmd.Flags().Lookup(name)
		if f == nil || f.Value.Type() != kind {
			t.Errorf("flag %s: %v", name, f)
		}
	}
	if f := cmd.Flags().Lookup("n"); f == nil || f.Shorthand != "n" || f.DefValue != "20" {
		t.Fatal("count default/shorthand")
	}
	for _, verb := range []string{"queue", "inbox"} {
		c, _, _ := root.Find([]string{verb})
		if c.Flags().Lookup("swarm") == nil {
			t.Errorf("%s missing swarm facet", verb)
		}
	}
}

func TestSwarmLsJSONObjectNewestFirst(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "swarm", "--json")
	if code != 0 || !strings.Contains(out, `"swarms":[]`) {
		t.Fatalf("empty: %d %s", code, out)
	}
	now := time.Now().UTC()
	for i := 0; i < 22; i++ {
		s := swarm.New(swarm.OriginConduct, "goal", now.Add(time.Duration(i)*time.Minute))
		s.Name = fmt.Sprint(i)
		if err := swarm.Open().Create(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		n    int
	}{{[]string{"swarm", "--json"}, 20}, {[]string{"swarm", "ls", "--json", "-n", "2"}, 2}, {[]string{"swarm", "--all", "--json"}, 22}} {
		code, out = execVerb(t, tc.args...)
		var v struct {
			Swarms []struct {
				Name   string
				Status string
			}
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || code != 0 {
			t.Fatalf("%d %s: %v", code, out, err)
		}
		if len(v.Swarms) != tc.n || v.Swarms[0].Name != "21" || v.Swarms[0].Status != "abandoned" {
			t.Fatalf("rows: %+v", v)
		}
	}
}

func TestSwarmShowJSONDerivesStatus(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := swarm.New(swarm.OriginConduct, "goal", time.Now())
	s.Name = "Example"
	s.Workers = []swarm.Worker{{ID: "w1", RunID: "r1", State: swarm.WorkerLaunched}}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.PutRun(&agents.AgentRun{RunID: "r1", Phase: agents.Done, Reason: "sentinel", WorktreeBranch: "branch"}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "swarm", "show", "example", "--json")
	var v struct {
		Swarm struct {
			swarm.Swarm
			Verdict     swarm.Verdict
			LiveWorkers []struct {
				Phase  string
				RunID  string `json:"run_id"`
				Branch string
			} `json:"live_workers"`
		}
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || code != 0 {
		t.Fatalf("%d %s %v", code, out, err)
	}
	if v.Swarm.Status != swarm.StatusFinished || v.Swarm.Verdict != swarm.VerdictPass || len(v.Swarm.LiveWorkers) != 1 || v.Swarm.LiveWorkers[0].Phase != "done" || v.Swarm.LiveWorkers[0].Branch != "branch" {
		t.Fatalf("show: %+v", v)
	}
	for _, receipt := range []agents.Receipt{{SwarmID: s.ID, RunID: "r1", Reason: "verified", CostUSD: 2}, {SwarmID: "other", RunID: "r1", Reason: "budget", CostUSD: 99, FinishedAt: time.Now()}} {
		if err := agents.AppendReceipt(receipt); err != nil {
			t.Fatal(err)
		}
	}
	for _, flags := range [][]string{{"--json"}, {"--md"}, {}} {
		args := append([]string{"swarm", "report", s.ID}, flags...)
		code, out = execVerb(t, args...)
		if code != 0 || !strings.Contains(out, "estimate") {
			t.Fatalf("report: %d %s", code, out)
		}
		if len(flags) > 0 && flags[0] == "--json" {
			var payload struct {
				Report swarm.Report `json:"report"`
			}
			if err := json.Unmarshal([]byte(out), &payload); err != nil || payload.Report.ID != s.ID || payload.Report.Totals.CostUSD != 2 || payload.Report.Verdict != swarm.VerdictPass {
				t.Fatalf("report envelope/evidence: %s (%v)", out, err)
			}
		}
	}
	if err := st.PutRun(&agents.AgentRun{RunID: "r2", Phase: agents.Executing}); err != nil {
		t.Fatal(err)
	}
	if err := swarm.Open().Update(s.ID, func(record *swarm.Swarm) error {
		record.Workers = append(record.Workers, swarm.Worker{ID: "w2", RunID: "r2", State: swarm.WorkerLaunched})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, out = execVerb(t, "swarm", "show", s.ID, "--json")
	if err := json.Unmarshal([]byte(out), &v); err != nil || code != 0 || v.Swarm.Status != swarm.StatusRunning || v.Swarm.Verdict != swarm.VerdictIncomplete || len(v.Swarm.LiveWorkers) != 2 || v.Swarm.LiveWorkers[1].RunID != "r2" {
		t.Fatalf("live status: %d %s (%v)", code, out, err)
	}
}

func TestSwarmUnknownRefExits1CleanStdout(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a := swarm.New(swarm.OriginConduct, "goal", time.Now())
	a.Name = "duplicate"
	b := swarm.New(swarm.OriginConduct, "goal", time.Now())
	b.Name = a.Name
	for _, s := range []*swarm.Swarm{a, b} {
		if err := swarm.Open().Create(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"sw-nope", "duplicate"} {
		code, out := execVerb(t, "swarm", "show", ref, "--json")
		if code != 1 || !strings.HasPrefix(out, "commandem:") {
			t.Fatalf("%d %s", code, out)
		}
		root := newRootCmd()
		cmd, _, _ := root.Find([]string{"swarm"})
		var stdout, stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		_ = cmd.Flags().Set("json", "true")
		if cmdSwarm(cmd, []string{"show", ref}) != 1 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "commandem:") {
			t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		if ref == "duplicate" && (!strings.Contains(stderr.String(), a.ID) || !strings.Contains(stderr.String(), b.ID)) {
			t.Fatal("ambiguity lacks candidates")
		}
	}
}

func TestSwarmActionsTableExtensible(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	called := false
	swarmActions["test-action"] = swarmAction{run: func(cmd *cobra.Command, args []string) int {
		called = true
		if len(args) != 1 || args[0] != "arg" {
			t.Fatalf("args: %v", args)
		}
		return 0
	}, selfGated: true, usage: "test-action arg"}
	t.Cleanup(func() { delete(swarmActions, "test-action") })
	if code, out := execVerb(t, "swarm", "test-action", "arg"); code != 0 || !called {
		t.Fatalf("dispatch %d %s", code, out)
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(env, "1")
		called = false
		code, out := execVerb(t, "swarm", "test-action", "arg")
		if code != 1 || called || !strings.Contains(out, "commandem:") {
			t.Fatalf("gate %s: %d %s", env, code, out)
		}
		if code, out := execVerb(t, "swarm", "ls", "--json"); code != 0 || !strings.Contains(out, `"swarms":[]`) {
			t.Fatalf("read disallowed under %s: %d %s", env, code, out)
		}
		t.Setenv(env, "")
	}
	code, out := execVerb(t, "swarm", "unknown")
	if code != 2 || !strings.Contains(out, "test-action") || !strings.Contains(out, "report") {
		t.Fatalf("unknown action %d %s", code, out)
	}
}
