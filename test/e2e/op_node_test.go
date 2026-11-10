package e2e

// e2e coverage for theater synergy #6 ("Operations on the Outpost",
// orchestration/evidence/theater-synergies-20261029/DESIGN.md option B;
// owner decision 2026-10-29): `op start <id> --node <name> --execute`
// dispatches an operation ALREADY STAGED on a registered fleet node, over
// the node's own gated /api/dispatch, instead of resolving/running it
// locally. This drives the REAL compiled binary against a FAKE node
// (httptest) -- the cmd/commandem unit tests (op_node_test.go) already
// cover the finer-grained refusal paths against the in-process cobra tree.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestOpStartNodeDispatchesRemotely proves the exact request shape reaching
// a real registered node: op-start + the exact op id, nothing else -- this
// surface never carries a goal or task string.
func TestOpStartNodeDispatchesRemotely(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	const tok = "op-node-e2e-token-abcdefgh"
	var gotAction, gotOp string
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"readiness": map[string]any{"status": "ready", "provider": "claude"},
			})
		case "/api/dispatch":
			posts++
			var body struct {
				Action string            `json:"action"`
				Flags  map[string]string `json:"flags"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotAction, gotOp = body.Action, body.Flags["op"]
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	if out, stderr, code := c.run("fleet", "add", "box", srv.URL, "--token", tok); code != 0 {
		t.Fatalf("fleet add: exit %d:\n%s\n%s", code, out, stderr)
	}

	const opID = "op-1700000000-aabbccddeeff"
	out, stderr, code := c.run("op", "start", opID, "--node", "box", "--execute", "--yes")
	if code != 0 {
		t.Fatalf("op start --node: exit %d:\n%s\n%s", code, out, stderr)
	}
	if gotAction != "op-start" || gotOp != opID {
		t.Fatalf("node received action=%q op=%q, want op-start/%s", gotAction, gotOp, opID)
	}
	if posts != 1 {
		t.Fatalf("expected exactly 1 dispatch POST, got %d", posts)
	}
	if !strings.Contains(out, "box") {
		t.Errorf("success output doesn't name the node: %s", out)
	}
}

// TestOpStartNodeRefusals pins every guardrail that must hold on the
// Mac-triggered remote dispatch -- none of these should ever reach the
// fake node's dispatch endpoint.
func TestOpStartNodeRefusals(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	const tok = "op-node-e2e-refusal-token-abc"
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"readiness": map[string]any{"status": "ready", "provider": "claude"},
			})
		case "/api/dispatch":
			posts++
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	if out, stderr, code := c.run("fleet", "add", "box", srv.URL, "--token", tok); code != 0 {
		t.Fatalf("fleet add: exit %d:\n%s\n%s", code, out, stderr)
	}
	const opID = "op-1700000000-aabbccddeeff"

	// Without --execute: there is nothing to authorize-only remotely, so
	// this is refused before any network call.
	if _, stderr, code := c.run("op", "start", opID, "--node", "box", "--yes"); code == 0 || !strings.Contains(stderr, "--execute") {
		t.Errorf("op start --node without --execute: code=%d stderr=%q, want a refusal naming --execute", code, stderr)
	}

	// Unattended agent run: refused by the existing selfGated check -- the
	// SAME one a local op start/pause/resume/adjust/integrate already hits.
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "op", "start", opID, "--node", "box", "--execute", "--yes"); code == 0 || !strings.Contains(stderr, "unattended") {
		t.Errorf("op start --node under COMMANDEM_AGENT_RUN: code=%d stderr=%q, want unattended refusal", code, stderr)
	}

	// Plugin-invoked commandem: refused the same way.
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "op", "start", opID, "--node", "box", "--execute", "--yes"); code == 0 || !strings.Contains(stderr, "plugin") {
		t.Errorf("op start --node under COMMANDEM_PLUGIN: code=%d stderr=%q, want plugin refusal", code, stderr)
	}

	// An unregistered node is a named, actionable error.
	if _, stderr, code := c.run("op", "start", opID, "--node", "nowhere", "--execute", "--yes"); code == 0 || !strings.Contains(stderr, "nowhere") {
		t.Errorf("op start --node nowhere: code=%d stderr=%q, want a refusal naming the node", code, stderr)
	}

	// A malformed operation id is refused locally -- it is the only
	// payload (and the only validation) standing between this request and
	// a subprocess argv on the node.
	if _, stderr, code := c.run("op", "start", "not-an-op-id", "--node", "box", "--execute", "--yes"); code == 0 {
		t.Errorf("op start --node with a malformed id: code=%d stderr=%q, want refusal", code, stderr)
	}

	if posts != 0 {
		t.Fatalf("a refused call reached the node's dispatch endpoint %d time(s)", posts)
	}
}
