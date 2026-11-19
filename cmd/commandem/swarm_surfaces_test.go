package main

// Swarms S11: the web/MCP read surfaces and Outpost node runs carry swarm_id,
// and the commandem_swarms MCP tool is read-only, bounded and redacted.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/swarm"
)

const (
	s11LocalSwarm  = "sw-1700000000-aaaaaaaaaaaa"
	s11RemoteSwarm = "sw-1700000001-bbbbbbbbbbbb"
)

// s11Fixture isolates HOME, seeds one stamped local run, and registers one
// fake Outpost node whose /api/queue serves one stamped remote run.
func s11Fixture(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "1000-local", Project: "alpha", Task: "local worker", Phase: agents.Failed,
		Err: "x", EnqueuedAt: time.Now(), SwarmID: s11LocalSwarm, SwarmWorker: "w1",
	}); err != nil {
		t.Fatal(err)
	}
	const tok = "node-bearer-token-1234567890abcdef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok || r.URL.Path != "/api/queue" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"runs": []map[string]any{{
			"run_id": "2000-remote", "project": "beta", "task": "remote worker", "phase": "executing",
			"swarm_id": s11RemoteSwarm, "swarm_worker": "w2",
		}}})
	}))
	t.Cleanup(srv.Close)
	if err := fleet.Add(fleet.Node{Name: "box", BaseURL: srv.URL, Token: tok}); err != nil {
		t.Fatal(err)
	}
}

func s11RunsByID(t *testing.T, raw []byte) map[string]map[string]any {
	t.Helper()
	var resp struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, raw)
	}
	out := map[string]map[string]any{}
	for _, r := range resp.Runs {
		id, _ := r["run_id"].(string)
		out[id] = r
	}
	return out
}

func s11AssertStamped(t *testing.T, runs map[string]map[string]any) {
	t.Helper()
	for id, want := range map[string][2]string{
		"1000-local":      {s11LocalSwarm, "w1"},
		"box:2000-remote": {s11RemoteSwarm, "w2"},
	} {
		r := runs[id]
		if r == nil {
			t.Errorf("run %s missing (have %d runs)", id, len(runs))
			continue
		}
		if r["swarm_id"] != want[0] || r["swarm_worker"] != want[1] {
			t.Errorf("run %s swarm_id/swarm_worker = %v/%v, want %s/%s", id, r["swarm_id"], r["swarm_worker"], want[0], want[1])
		}
	}
}

func TestWebQueueCarriesSwarmID(t *testing.T) {
	s11Fixture(t)
	w := webReq(t, newTestWebServer(t), "GET", "/api/queue", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	s11AssertStamped(t, s11RunsByID(t, w.Body.Bytes()))
}

func TestMCPQueueCarriesSwarmID(t *testing.T) {
	s11Fixture(t)
	res := mcpDispatchTool(context.Background(), "commandem_queue", json.RawMessage(`{}`))
	if res.IsError {
		t.Fatalf("queue tool error: %+v", res)
	}
	s11AssertStamped(t, s11RunsByID(t, []byte(res.Content[0].Text)))
}

// TestMCPSwarmsToolReadOnly pins the MCP doctrine for swarms: the tool reads
// the existing store and report, never writes a swarm record (even when a
// client smuggles an action argument), redacts secrets, and labels the text.
func TestMCPSwarmsToolReadOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	const secret = "ghp_1234567890abcdefghijklmnopqrstuvwxyz"
	now := time.Now()
	s := swarm.New(swarm.OriginConduct, "ship it with token "+secret, now)
	s.Name = "nightly"
	if _, err := s.AddWorker(swarm.Worker{Project: "alpha", Surface: "local", Task: "use " + secret}, "owner", now); err != nil {
		t.Fatal(err)
	}
	st := swarm.Open()
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Dir(), s.ID+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, args := range []string{`{}`, `{"swarm":"` + s.ID + `","action":"stop"}`, `{"swarm":"nightly","action":"kill"}`} {
		res := mcpDispatchTool(context.Background(), "commandem_swarms", json.RawMessage(args))
		if res.IsError {
			t.Fatalf("%s: tool error: %s", args, res.Content[0].Text)
		}
		text := res.Content[0].Text
		if strings.Contains(text, secret) {
			t.Errorf("%s: secret leaked into MCP output", args)
		}
		if !strings.Contains(text, s.ID) || !strings.Contains(text, "content_notice") {
			t.Errorf("%s: want swarm id and content_notice in output:\n%s", args, text)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatalf("%s: commandem_swarms wrote the swarm record", args)
		}
	}

	var list struct {
		Swarms []swarmListRow `json:"swarms"`
		Count  int            `json:"count"`
	}
	res := mcpDispatchTool(context.Background(), "commandem_swarms", json.RawMessage(`{"limit":1}`))
	if err := json.Unmarshal([]byte(res.Content[0].Text), &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || list.Swarms[0].ID != s.ID || list.Swarms[0].WorkerCounts.Pending != 1 {
		t.Errorf("list = %+v, want the one swarm with one pending worker", list)
	}

	// The schema exposes no mutation argument.
	for _, d := range mcpToolDefinitions() {
		if d.Name != "commandem_swarms" {
			continue
		}
		props := d.InputSchema.(map[string]any)["properties"].(map[string]any)
		for k := range props {
			if k != "swarm" && k != "limit" {
				t.Errorf("commandem_swarms exposes unexpected argument %q", k)
			}
		}
	}

	if res := mcpDispatchTool(context.Background(), "commandem_swarms", json.RawMessage(`{"swarm":"sw-0000000000-000000000000"}`)); !res.IsError {
		t.Errorf("unknown swarm should be an error result")
	}
}

// TestMCPSwarmsResourceMirrorsTool pins the commandem://swarms resource
// (S11) to the commandem_swarms tool's own no-argument list: the resource
// decodes the tool's result rather than re-deriving it (mcpSwarmsResource),
// so the two can never drift -- and the resource must appear in the
// catalog, matching the recipes/skills precedent.
func TestMCPSwarmsResourceMirrorsTool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	s := swarm.New(swarm.OriginConduct, "resource parity check", time.Now())
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}

	var found bool
	for _, d := range mcpResourceDefinitions() {
		if d.URI == mcpURISwarms {
			found = true
		}
	}
	if !found {
		t.Fatal("commandem://swarms not listed in the resource catalog")
	}

	res, rerr := mcpReadResource(mcpURISwarms)
	if rerr != nil {
		t.Fatalf("read commandem://swarms errored: %+v", rerr)
	}
	tool := mcpDispatchTool(context.Background(), "commandem_swarms", json.RawMessage(`{}`))
	if tool.IsError {
		t.Fatalf("commandem_swarms tool error: %s", tool.Content[0].Text)
	}
	var fromResource, fromTool struct {
		Swarms []swarmListRow `json:"swarms"`
	}
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &fromResource); err != nil {
		t.Fatalf("decode resource: %v\n%s", err, res.Contents[0].Text)
	}
	if err := json.Unmarshal([]byte(tool.Content[0].Text), &fromTool); err != nil {
		t.Fatalf("decode tool: %v\n%s", err, tool.Content[0].Text)
	}
	if len(fromResource.Swarms) != 1 || len(fromTool.Swarms) != 1 || fromResource.Swarms[0].ID != fromTool.Swarms[0].ID || fromResource.Swarms[0].ID != s.ID {
		t.Errorf("resource = %+v, tool = %+v, want both to list the one seeded swarm %s", fromResource, fromTool, s.ID)
	}
}

// A token straddling the 280-rune goal cut must be redacted before the cut:
// cut first, the ghp_ body is too short for its 36-char pattern and leaks.
func TestMCPSwarmsListRedactsGoalBeforeCut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	const body = "Zq9Xw2Vb7Nm4Lk8Jh3Gf6Ds1Ap5Oi0Uy7TrE" // exactly 36 alnum
	if len(body) != 36 {
		t.Fatalf("token body is %d chars, want 36", len(body))
	}
	goal := strings.Repeat("plan ", 52) + "ghp_" + body // 260 runes, then the token
	s := swarm.New(swarm.OriginConduct, goal, time.Now())
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	res := mcpDispatchTool(context.Background(), "commandem_swarms", json.RawMessage(`{}`))
	if res.IsError {
		t.Fatalf("tool error: %s", res.Content[0].Text)
	}
	text := res.Content[0].Text
	for i := 0; i+8 <= len(body); i++ {
		if sub := body[i : i+8]; strings.Contains(text, sub) {
			t.Fatalf("goal leaked token fragment %q:\n%s", sub, text)
		}
	}
}
