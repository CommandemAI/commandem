package main

// Unit tests for theater synergy #6 ("Operations on the Outpost",
// orchestration/evidence/theater-synergies-20261029/DESIGN.md option B;
// owner decision 2026-10-29): `op start <id> --node <name> --execute`
// dispatches an ALREADY-STAGED operation on a registered fleet node instead
// of resolving/running it locally. These exercise cmdOp's cobra wiring
// in-process against a FAKE node (httptest); the e2e counterpart
// (test/e2e/op_node_test.go) drives the real compiled binary.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/fleet"
)

// opNodeExecute runs the root command with args, capturing output through
// cmd.SetOut/SetErr (opStart/opStartRemote both write via
// cmd.OutOrStdout()/cmd.ErrOrStderr(), never bare fmt.Println, so this
// capture is complete -- no os.Pipe needed).
func opNodeExecute(t *testing.T, args ...string) (code int, out string) {
	t.Helper()
	var buf bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err == nil {
		return 0, buf.String()
	}
	var exit *exitErr
	if errors.As(err, &exit) {
		return exit.code, buf.String()
	}
	return 1, buf.String()
}

// fakeOutpostNode registers (via the real fleet.Add, into this test's
// COMMANDEM_HOME) a node backed by an httptest server, and returns the
// server plus pointers the handler fills in on each /api/dispatch POST.
func fakeOutpostNode(t *testing.T, name, token string) (srv *httptest.Server, gotAction, gotOp *string, posts *int) {
	t.Helper()
	gotAction, gotOp = new(string), new(string)
	posts = new(int)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"readiness": map[string]any{"status": "ready", "provider": "claude"},
			})
		case "/api/dispatch":
			*posts++
			var body struct {
				Action string            `json:"action"`
				Flags  map[string]string `json:"flags"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			*gotAction, *gotOp = body.Action, body.Flags["op"]
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	if err := fleet.Add(fleet.Node{Name: name, BaseURL: srv.URL, Token: token}); err != nil {
		t.Fatalf("register fake node: %v", err)
	}
	return srv, gotAction, gotOp, posts
}

const opNodeTestID = "op-1700000000-aabbccddeeff"

// TestOpStartNodeHappyPath proves the exact request shape reaching the
// node: op-start + the exact op id, nothing else -- this surface never
// carries a goal or task.
func TestOpStartNodeHappyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	_, gotAction, gotOp, posts := fakeOutpostNode(t, "box", "op-node-token-1234567890")

	code, out := opNodeExecute(t, "op", "start", opNodeTestID, "--node", "box", "--execute", "--yes")
	if code != 0 {
		t.Fatalf("op start --node: exit %d: %s", code, out)
	}
	if *gotAction != "op-start" || *gotOp != opNodeTestID {
		t.Errorf("node received action=%q op=%q, want op-start/%s", *gotAction, *gotOp, opNodeTestID)
	}
	if *posts != 1 {
		t.Fatalf("expected exactly 1 dispatch POST, got %d", *posts)
	}
	if !strings.Contains(out, "box") {
		t.Errorf("success output doesn't name the node: %q", out)
	}
}

// TestOpStartNodeRequiresExecute: there is nothing to authorize-only
// remotely (the node already holds the staged plan), so --node without
// --execute is refused before any network call.
func TestOpStartNodeRequiresExecute(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	_, _, _, posts := fakeOutpostNode(t, "box", "op-node-token-1234567890")

	code, out := opNodeExecute(t, "op", "start", opNodeTestID, "--node", "box", "--yes")
	if code == 0 || !strings.Contains(out, "--execute") {
		t.Errorf("op start --node without --execute: code=%d out=%q, want a refusal naming --execute", code, out)
	}
	if *posts != 0 {
		t.Errorf("refused call still reached the node: %d posts", *posts)
	}
}

// TestOpStartNodeRejectsMalformedID: the op id is the ONLY payload on this
// surface and the only validation standing between the request and a
// subprocess argv on the node side, so a malformed id is refused locally
// too, before ever contacting the node.
func TestOpStartNodeRejectsMalformedID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	_, _, _, posts := fakeOutpostNode(t, "box", "op-node-token-1234567890")

	for _, bad := range []string{"not-an-op-id", "op-1700000000", "--force"} {
		code, out := opNodeExecute(t, "op", "start", bad, "--node", "box", "--execute", "--yes")
		if code == 0 {
			t.Errorf("op id %q: accepted, want refusal (out=%q)", bad, out)
		}
	}
	// A bare `op start --node box` with NO id at all is the usage error
	// every other op action already gives for a missing positional.
	if code, out := opNodeExecute(t, "op", "start", "--node", "box", "--execute", "--yes"); code == 0 {
		t.Errorf("op start --node with no id: accepted, want usage refusal (out=%q)", out)
	}
	if *posts != 0 {
		t.Errorf("a malformed id still reached the node: %d posts", *posts)
	}
}

// TestOpStartNodeUnknownNodeRefused: a --node naming nothing registered is
// an actionable error, not a crash or a silent no-op.
func TestOpStartNodeUnknownNodeRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	code, out := opNodeExecute(t, "op", "start", opNodeTestID, "--node", "nonexistent", "--execute", "--yes")
	if code == 0 || !strings.Contains(out, "nonexistent") {
		t.Errorf("op start --node nonexistent: code=%d out=%q, want a refusal naming the node", code, out)
	}
}

// TestOpStartNodeManagedSurfaceRefused: op-start assumes the node has its
// own operation store (an Outpost node); a Managed Agents surface has
// none, so it is refused rather than silently misrouted.
func TestOpStartNodeManagedSurfaceRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := fleet.Add(fleet.Node{Name: "cloud", Kind: fleet.KindManaged, CredentialRef: "FAKE_MANAGED_KEY", EnvironmentID: "env-1"}); err != nil {
		t.Fatalf("register managed node: %v", err)
	}
	code, out := opNodeExecute(t, "op", "start", opNodeTestID, "--node", "cloud", "--execute", "--yes")
	if code == 0 || !strings.Contains(strings.ToLower(out), "managed") {
		t.Errorf("op start --node cloud (Managed): code=%d out=%q, want a refusal naming Managed Agents", code, out)
	}
}

// TestOpStartNodeDetachConflictRefused: --detach is applied automatically,
// server-side, for a remote dispatch -- passing it locally alongside
// --node would be misleading (it would detach the SENDER, not the node's
// own dispatch), so it is refused.
func TestOpStartNodeDetachConflictRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	_, _, _, posts := fakeOutpostNode(t, "box", "op-node-token-1234567890")
	code, out := opNodeExecute(t, "op", "start", opNodeTestID, "--node", "box", "--execute", "--yes", "--detach")
	if code == 0 || !strings.Contains(out, "--detach") {
		t.Errorf("op start --node --detach: code=%d out=%q, want a refusal naming --detach", code, out)
	}
	if *posts != 0 {
		t.Errorf("refused call still reached the node: %d posts", *posts)
	}
}

// TestOpStartNodeRefusedForUnattendedRunAndPlugin pins the existing
// cmdOp selfGated guardrail ("start" is already selfGated=true) also
// covering the --node path: an unattended agent run or a plugin-invoked
// commandem is refused before opStartRemote (or opStart) ever runs, so
// neither can self-authorize a remote dispatch any more than a local one.
func TestOpStartNodeRefusedForUnattendedRunAndPlugin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	_, _, _, posts := fakeOutpostNode(t, "box", "op-node-token-1234567890")

	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	code, out := opNodeExecute(t, "op", "start", opNodeTestID, "--node", "box", "--execute", "--yes")
	if code == 0 || !strings.Contains(out, "unattended") {
		t.Errorf("op start --node under COMMANDEM_AGENT_RUN: code=%d out=%q, want unattended refusal", code, out)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")

	t.Setenv("COMMANDEM_PLUGIN", "1")
	code, out = opNodeExecute(t, "op", "start", opNodeTestID, "--node", "box", "--execute", "--yes")
	if code == 0 || !strings.Contains(out, "plugin") {
		t.Errorf("op start --node under COMMANDEM_PLUGIN: code=%d out=%q, want plugin refusal", code, out)
	}
	t.Setenv("COMMANDEM_PLUGIN", "")

	if *posts != 0 {
		t.Errorf("a refused call still reached the node: %d posts", *posts)
	}
}
