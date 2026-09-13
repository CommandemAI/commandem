package agents

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The localchat engine emits ChatEvent-SHAPED lines and MapEvent passes them
// through; this pins the two stay decodable into each other (the shared
// struct would import-cycle, so the contract is a test instead).
func TestLocalAgentMapEventPassthrough(t *testing.T) {
	evs, sid := localAgent{}.MapEvent([]byte(`{"event":"session","session_id":"s-1"}`), time.Now())
	if len(evs) != 1 || evs[0].Event != "session" || sid != "s-1" {
		t.Fatalf("session: %+v sid=%q", evs, sid)
	}
	evs, sid = localAgent{}.MapEvent([]byte(`{"event":"delta","text":"hi "}`), time.Now())
	if len(evs) != 1 || evs[0].Text != "hi " || sid != "" {
		t.Fatalf("delta: %+v sid=%q", evs, sid)
	}
	if evs, _ := (localAgent{}).MapEvent([]byte("not json"), time.Now()); evs != nil {
		t.Fatalf("garbage must map to nothing, got %+v", evs)
	}
}

func TestLocalAgentCommandShape(t *testing.T) {
	t.Setenv("COMMANDEM_SELF_BIN", "/usr/local/bin/commandem")
	cmd := localAgent{}.Command(context.Background(), "/w", "sess-9", "do the thing", "my-model", "plan", "")
	joined := strings.Join(cmd.Args, " ")
	for _, want := range []string{"local-turn", "--resume sess-9", "--model my-model", "do the thing"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("argv %q missing %q", joined, want)
		}
	}
	if cmd.Dir != "/w" {
		t.Fatalf("dir = %q", cmd.Dir)
	}
	fresh := localAgent{}.Command(context.Background(), "/w", "", "hi", "default", "default", "")
	j := strings.Join(fresh.Args, " ")
	if strings.Contains(j, "--resume") || strings.Contains(j, "--model") {
		t.Fatalf("fresh default turn must omit resume/model, got %q", j)
	}
	if _, ok := LookupTurnAgent("local"); !ok {
		t.Fatal("local agent not routed")
	}
}
