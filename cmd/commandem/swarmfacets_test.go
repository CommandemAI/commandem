package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func facetSwarm(t *testing.T, name string) *swarm.Swarm {
	t.Helper()
	s := swarm.New(swarm.OriginConduct, "facet fixture", time.Now())
	s.Name = name
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func facetRun(t *testing.T, r agents.AgentRun) {
	t.Helper()
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutRun(&r); err != nil {
		t.Fatal(err)
	}
}

func TestQueueFilterBySwarm(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := facetSwarm(t, "selected")
	other := facetSwarm(t, "other")
	for i, id := range []string{s.ID, other.ID, ""} {
		r := agents.AgentRun{RunID: fmt.Sprintf("facet-run-%d", i), Project: fmt.Sprintf("project-%d", i), Phase: agents.Done, SwarmID: id}
		facetRun(t, r)
		if err := agents.AppendReceipt(agents.Receipt{RunID: r.RunID, Project: r.RunID, SwarmID: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{s.ID, s.ID[:len(s.ID)-3], s.Name} {
		for _, mode := range [][]string{nil, {"--json"}, {"--receipts"}, {"--receipts", "--json"}, {"--timeline"}, {"--timeline", "--json"}} {
			args := append([]string{"queue", "--swarm", ref}, mode...)
			code, out := execVerb(t, args...)
			if code != 0 || !strings.Contains(out, "facet-run-0") || strings.Contains(out, "facet-run-1") || strings.Contains(out, "facet-run-2") {
				t.Errorf("%v: %d %s", args, code, out)
			}
		}
	}
	for _, mode := range [][]string{nil, {"--receipts"}, {"--timeline"}} {
		code, out := execVerb(t, append([]string{"queue", "--json"}, mode...)...)
		if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, "facet-run-2") {
			t.Errorf("unfiltered %v: %d %s", mode, code, out)
		}
	}
	facetSwarm(t, "selected")
	for _, ref := range []string{"missing", "selected"} {
		code, out := execVerb(t, "queue", "--swarm", ref, "--json")
		if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, `"runs"`) {
			t.Errorf("bad ref: %d %s", code, out)
		}
	}
}

func TestTimelineGroupsLanesBySwarmThenKind(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a, b := facetSwarm(t, "first"), facetSwarm(t, "second")
	missing := swarm.NewID()
	for i, id := range []string{a.ID, b.ID, a.ID, missing, "", ""} {
		facetRun(t, agents.AgentRun{RunID: fmt.Sprintf("lane-%d", i), Phase: agents.Done, Kind: "conduct", SwarmID: id, EnqueuedAt: time.Now().Add(time.Duration(i) * time.Hour)})
	}
	code, out := execVerb(t, "queue", "--timeline")
	if code != 0 {
		t.Fatal(out)
	}
	// A named lane reads "<name> <short id> (<origin>)": the name and origin
	// are the contract; the short id only disambiguates same-named swarms.
	laneCount := func(prefix, suffix string) int {
		n := 0
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, suffix) {
				n++
			}
		}
		return n
	}
	for _, want := range [][2]string{{"first ", "(conduct) lanes:"}, {"second ", "(conduct) lanes:"}, {missing, " lanes:"}, {"conduct", " lanes:"}} {
		if laneCount(want[0], want[1]) != 1 {
			t.Errorf("missing/duplicate lane %q...%q: %s", want[0], want[1], out)
		}
	}
	if strings.Count(out, " lanes:") != 4 {
		t.Errorf("wrong groups: %s", out)
	}
	for i := 0; i < 6; i++ {
		if !strings.Contains(out, fmt.Sprintf("lane-%d", i)) {
			t.Errorf("dropped run: %s", out)
		}
	}
}

func TestInboxItemsCarrySwarmID(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := facetSwarm(t, "inbox")
	for i, phase := range []agents.Phase{agents.Killed, agents.Failed, agents.Done, agents.AwaitingApproval, agents.Done} {
		id := fmt.Sprintf("inbox-%d", i)
		facetRun(t, agents.AgentRun{RunID: id, SwarmID: s.ID, Phase: phase, WorktreeBranch: "branch", EndedAt: time.Now()})
		if i == 4 {
			if err := agents.AppendReceipt(agents.Receipt{RunID: id, Reason: "blocked"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	facetRun(t, agents.AgentRun{RunID: "unstamped", Phase: agents.Killed})
	for _, filtered := range []bool{false, true} {
		args := []string{"inbox", "--no-prs", "--json"}
		if filtered {
			args = append(args, "--swarm", "inbox")
		}
		code, out := execVerb(t, args...)
		var v struct {
			Items []struct {
				Ref     string
				Kind    string
				SwarmID string `json:"swarm_id"`
			}
			Total int
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || code != 0 {
			t.Fatalf("%d %s %v", code, out, err)
		}
		want := 6
		if filtered {
			want = 5
		}
		if v.Total != want {
			t.Errorf("total: %d want %d", v.Total, want)
		}
		for _, it := range v.Items {
			if it.Ref != "unstamped" && it.SwarmID != s.ID {
				t.Errorf("missing stamp: %+v", it)
			}
			if it.Ref == "inbox-4" && it.Kind != "blocked" {
				t.Errorf("blocked fixture: %+v", it)
			}
		}
	}
	for _, ref := range []string{"missing", "inbox"} {
		if ref == "inbox" {
			facetSwarm(t, "inbox")
		}
		code, out := execVerb(t, "inbox", "--no-prs", "--json", "--swarm", ref)
		if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, `"items"`) {
			t.Errorf("bad ref: %d %s", code, out)
		}
	}
}

func TestFleetActiveSwarmsBySurface(t *testing.T) {
	runs := []agents.AgentRun{
		{SwarmID: "b", Node: "remote", Phase: agents.Executing},
		{SwarmID: "a", Phase: agents.Executing},
		{SwarmID: "a", Phase: agents.Planning},
		{SwarmID: "a", Node: "remote", Phase: agents.WaitingQuota},
		{Phase: agents.Executing},
	}
	for _, p := range []agents.Phase{agents.Queued, agents.Done, agents.Failed, agents.Killed} {
		runs = append(runs, agents.AgentRun{SwarmID: "a", Phase: p})
	}
	got := activeSwarmsBySurface(runs, map[string]string{"a": "Alpha"})
	want := []activeSwarm{{Surface: "local", SwarmID: "a", Name: "Alpha", Workers: 2}, {Surface: "remote", SwarmID: "a", Name: "Alpha", Workers: 1}, {Surface: "remote", SwarmID: "b", Workers: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}
	if !reflect.DeepEqual(activeSwarmsBySurface(runs, map[string]string{"a": "Alpha"}), want) {
		t.Fatal("unstable order")
	}
	if len(activeSwarmsBySurface(nil, nil)) != 0 {
		t.Fatal("empty runs counted")
	}
}

// Exercise the fleet render without remote nodes (no sockets), including a
// stale roster that must not inflate capacity measured from live run stamps.
func TestSwarmFacetsFleetOutput(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := facetSwarm(t, "capacity")
	if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error {
		s.Workers = []swarm.Worker{{ID: "stale", RunID: "missing", State: swarm.WorkerLaunched}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "fleet", "--json")
	var empty map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &empty); err != nil || code != 0 {
		t.Fatalf("empty fleet: %d %s %v", code, out, err)
	}
	if active, ok := empty["active_swarms"]; ok && string(active) != "[]" {
		t.Fatalf("roster counted as active: %s", out)
	}
	code, out = execVerb(t, "fleet")
	if code != 0 || strings.Contains(out, "Active squadrons") {
		t.Fatalf("empty section: %d %s", code, out)
	}
	facetRun(t, agents.AgentRun{RunID: "live", SwarmID: s.ID, Phase: agents.Executing})
	facetRun(t, agents.AgentRun{RunID: "queued", SwarmID: s.ID, Phase: agents.Queued})
	code, out = execVerb(t, "fleet", "--json")
	var result struct {
		Active []activeSwarm `json:"active_swarms"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || code != 0 {
		t.Fatalf("fleet: %d %s %v", code, out, err)
	}
	want := []activeSwarm{{Surface: "local", SwarmID: s.ID, Name: "capacity", Workers: 1}}
	if !reflect.DeepEqual(result.Active, want) {
		t.Fatalf("capacity: %+v", result.Active)
	}
	code, out = execVerb(t, "fleet")
	if code != 0 || !strings.Contains(out, "Active squadrons:") || !strings.Contains(out, "capacity ("+s.ID+"): 1 executing worker") {
		t.Fatalf("text fleet: %d %s", code, out)
	}
}
