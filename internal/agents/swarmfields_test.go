package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestAgentRunSwarmFieldsAreAdditive pins the state-file evolution doctrine
// for the Swarms workspace: swarm_id/swarm_worker are omitempty (an
// unstamped run's JSON is byte-identical to before), round-trip when set,
// and a pre-swarm record still decodes.
func TestAgentRunSwarmFieldsAreAdditive(t *testing.T) {
	plain, _ := json.Marshal(AgentRun{RunID: "r1", Project: "p", Task: "t", Phase: Queued})
	if strings.Contains(string(plain), "swarm") {
		t.Fatalf("unstamped run serializes swarm fields: %s", plain)
	}
	stamped, _ := json.Marshal(AgentRun{RunID: "r2", Project: "p", Task: "t", Phase: Executing, SwarmID: "sw-1760000000-0123456789ab", SwarmWorker: "w3"})
	var back AgentRun
	if err := json.Unmarshal(stamped, &back); err != nil {
		t.Fatal(err)
	}
	if back.SwarmID != "sw-1760000000-0123456789ab" || back.SwarmWorker != "w3" {
		t.Fatalf("swarm fields did not round-trip: %+v", back)
	}
	var old AgentRun
	if err := json.Unmarshal([]byte(`{"run_id":"r0","project":"p","task":"t","phase":"done","enqueued_at":"2026-01-01T00:00:00Z"}`), &old); err != nil || old.SwarmID != "" {
		t.Fatalf("pre-swarm record decode: %+v %v", old, err)
	}

	rplain, _ := json.Marshal(Receipt{Project: "p", Task: "t", Kind: "autopilot", Reason: "done"})
	if strings.Contains(string(rplain), "swarm") {
		t.Fatalf("unstamped receipt serializes swarm fields: %s", rplain)
	}
	rstamped, _ := json.Marshal(Receipt{Project: "p", SwarmID: "sw-1760000000-0123456789ab", SwarmWorker: "w1"})
	if !strings.Contains(string(rstamped), `"swarm_id":"sw-1760000000-0123456789ab"`) || !strings.Contains(string(rstamped), `"swarm_worker":"w1"`) {
		t.Fatalf("stamped receipt JSON missing swarm fields: %s", rstamped)
	}
}
