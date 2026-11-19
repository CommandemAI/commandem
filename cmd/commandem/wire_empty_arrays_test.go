package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"testing"
)

func TestAuditEmptySessionsEncodeArraysForStrictClients(t *testing.T) {
	for _, agent := range []string{"codex", "gemini"} {
		for _, all := range []bool{false, true} {
			t.Run(agent+map[bool]string{false: "-selected", true: "-all"}[all], func(t *testing.T) {
				roleFixture(t, "")
				args := []string{"sessions", "role-fixture", "--agent", agent, "--json"}
				if all {
					args = append(args, "--all-accounts")
				}
				code, out, diag := roleVerb(t, args...)
				if code != 0 {
					t.Fatalf("listing failed: code=%d out=%s diag=%s", code, out, diag)
				}
				var wire map[string]json.RawMessage
				if err := json.Unmarshal([]byte(out), &wire); err != nil {
					t.Fatal(err)
				}
				if string(wire["sessions"]) != "[]" {
					t.Errorf("empty successful %s sessions must be an array: %s", agent, out)
				}
			})
		}
	}
}

func TestAuditEmptyGraphArraysForStrictClients(t *testing.T) {
	for _, data := range [][]sessiongraph.SessionData{nil, {{ID: "one"}}} {
		g := sessiongraph.Generate("fixture", data, nil, nil)
		if len(g.Nodes) != len(data) || len(g.Edges) != 0 {
			t.Fatalf("treatment graph wrong: %+v", g)
		}
		raw, err := json.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if string(wire["edges"]) != "[]" {
			t.Errorf("empty graph edges must be an array: %s", raw)
		}
		if len(data) == 0 && string(wire["nodes"]) != "[]" {
			t.Errorf("empty graph nodes must be an array: %s", raw)
		}
	}
}
