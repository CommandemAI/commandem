package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Under Claude's own Auto mode (owner scope, 2026-12-08) the gate answers only
// where the owner's rules or the hard floor say something; every other call
// defers, so Claude's Auto classifier decides it. A deferred call must never
// raise an owner card.
func TestPermGateClaudeAutoDefersOrdinaryCalls(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte(
		"deny = ['Bash(make deploy:*)']\nask = ['Bash(make release:*)']\nallow = ['Bash(make test:*)']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ev := make(chan ChatEvent, 32)
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "testproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()
	g.bindWorkingDir(root)
	g.claudeAuto = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)

	noCard := func(name string) {
		t.Helper()
		select {
		case e := <-ev:
			if e.Event == "confirm" {
				t.Fatalf("%s: raised an owner card %+v", name, e)
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	for _, tc := range []struct{ name, payload, want string }{
		{"ordinary command defers", `{"tool_name":"Bash","tool_input":{"command":"ls -la"},"tool_use_id":"a1"}`, "defer"},
		{"ordinary edit defers", `{"tool_name":"Write","tool_input":{"file_path":"` + filepath.Join(root, "main.go") + `"},"tool_use_id":"a2"}`, "defer"},
		{"liftable floor defers", `{"tool_name":"Bash","tool_input":{"command":"git push origin main"},"tool_use_id":"a3"}`, "defer"},
		{"owner deny denies", `{"tool_name":"Bash","tool_input":{"command":"make deploy prod"},"tool_use_id":"a4"}`, "deny"},
		{"hard floor denies", `{"tool_name":"Bash","tool_input":{"command":"git commit --no-verify -m x"},"tool_use_id":"a5"}`, "deny"},
		{"owner allow allows", `{"tool_name":"Bash","tool_input":{"command":"make test ./..."},"tool_use_id":"a6"}`, "allow"},
	} {
		c := dialHook(t, g, tc.payload)
		if d := readDecision(t, c); d.Decision != tc.want {
			t.Errorf("%s: decision %q (%s), want %s", tc.name, d.Decision, d.Reason, tc.want)
		}
		c.Close()
		noCard(tc.name)
	}

	// The owner's Ask still reaches the owner as a card.
	c := dialHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"make release v1"},"tool_use_id":"a7"}`)
	if e := waitConfirm(t, ev); e.ConfirmID != "a7" {
		t.Fatalf("owner ask card = %+v", e)
	}
	g.resolve("a7", "allow", "", "", "")
	if d := readDecision(t, c); d.Decision != "allow" {
		t.Fatalf("owner ask answered allow, hook got %q", d.Decision)
	}
	c.Close()
}
