package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestFullOrdinaryCommandsDoNotDependOnSavedGrants(t *testing.T) {
	root := t.TempDir()
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	if err := os.Mkdir(filepath.Join(state, "permissions.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("[policy]\ndeny = ['git status']\nask = ['git diff']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	events := make(chan ChatEvent, 16)
	g, err := newPermGate(func(e ChatEvent) { events <- e }, "fixture", false)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	g.fullOrdinaryAuto = true
	g.workingDir = root
	g.conversation = "fixture"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)
	for _, tc := range []struct{ command, verdict string }{
		{"cd /tmp/example && sed -n 270,310p internal/agents/sharedpermissions.go", "allow"},
		{"grep -rn -E 'Swarm|Monitor|Gemini CLI' some/dir", "allow"},
		{"git add X && git commit -q -F - <<'EOF'\nfixture message\nEOF", "allow"},
		{"git status", "deny"},
	} {
		payload, err := json.Marshal(map[string]any{
			"tool_name": "Bash", "tool_input": map[string]string{"command": tc.command},
			"tool_use_id": tc.command,
		})
		if err != nil {
			t.Fatal(err)
		}
		conn := dialHook(t, g, string(payload))
		got := readDecision(t, conn)
		_ = conn.Close()
		if got.Decision != tc.verdict {
			t.Errorf("%q: decision %q, want %q (%s)", tc.command, got.Decision, tc.verdict, got.Reason)
		}
	}
	select {
	case event := <-events:
		t.Fatalf("unexpected card or event: %s", event.Event)
	default:
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	if ordinaryFullCommandAllowed(eff, "git diff") || ordinaryFullCommandAllowed(eff, "ssh fixture.invalid") {
		t.Fatal("explicit Ask and hard-floor commands must stay on their existing decision path")
	}
}
