package agents

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func geminiFullPolicyFixture(t *testing.T, body string) (context.Context, string) {
	t.Helper()
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return withChatSessionPolicy(context.Background(), root), root
}

// Owner deny and ask rules must reach the native wall, not only the floor.
func TestGeminiFullWallKeepsOwnerDenyAndAsk(t *testing.T) {
	ctx, root := geminiFullPolicyFixture(t, "deny = ['synthetic-alpha']\nask = ['synthetic-beta']\n")
	wall := geminiFullWallPolicy(effectiveChatSessionPolicy(ctx, root))
	for _, want := range []string{"synthetic-alpha", "synthetic-beta", `decision = "ask_user"`} {
		if !strings.Contains(wall, want) {
			t.Errorf("wall missing %q:\n%s", want, wall)
		}
	}
	if strings.Count(wall, `decision = "ask_user"`) != 1 {
		t.Errorf("want exactly one ask rule:\n%s", wall)
	}
}

// Full must say, at spawn, what is lifted and what still asks.
func TestGeminiFullDisclosureNamesLiftsAndAsks(t *testing.T) {
	ctx, root := geminiFullPolicyFixture(t, "unsafe_allow = ['ssh']\nask = ['synthetic-beta']\n")
	text := strings.Join(geminiFullDisclosure(effectiveChatSessionPolicy(ctx, root)), "\n")
	for _, want := range []string{"Gemini Full", "lifted", "ssh", "still asks", "synthetic-beta"} {
		if !strings.Contains(text, want) {
			t.Errorf("disclosure missing %q:\n%s", want, text)
		}
	}
}

// The Full launch itself prints the disclosure on stderr.
func TestGeminiFullCommandDisclosesOnStderr(t *testing.T) {
	ctx, root := geminiFullPolicyFixture(t, "unsafe_allow = ['ssh']\nask = ['synthetic-beta']\n")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	(geminiAgent{}).Command(ctx, root, "", "fixture", "", "bypassPermissions", "")
	os.Stderr = old
	w.Close()
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), "Gemini Full") || !strings.Contains(string(out), "synthetic-beta") {
		t.Errorf("stderr lacks Full disclosure: %q", out)
	}
}
