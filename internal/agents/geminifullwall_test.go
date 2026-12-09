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

// Pin: the wall file keeps its rule shape (shell tool, priority above the
// native allow rules, floor entries plus the owner deny) and the launch keeps
// handing it to Gemini as --policy beside --yolo. Written before the wall
// became a secondary wall behind the launcher floor, so the move cannot
// change it unseen.
func TestGeminiFullWallPinsRuleShapeAndPolicyArg(t *testing.T) {
	ctx, root := geminiFullPolicyFixture(t, "deny = ['synthetic-alpha']\n")
	eff := effectiveChatSessionPolicy(ctx, root)
	wall := geminiFullWallPolicy(eff)
	for _, want := range []string{`toolName = "run_shell_command"`, `decision = "deny"`, "priority = 900", "commandRegex = "} {
		if !strings.Contains(wall, want) {
			t.Errorf("wall missing %q:\n%s", want, wall)
		}
	}
	if n := strings.Count(wall, "[[rule]]"); n < 2 {
		t.Errorf("want floor entries plus the owner deny, got %d rules:\n%s", n, wall)
	}
	args := geminiFullWallArgs(eff)
	if len(args) != 2 || args[0] != "--policy" || !strings.HasSuffix(args[1], ".toml") {
		t.Fatalf("policy args %v", args)
	}
	if b, err := os.ReadFile(args[1]); err != nil || string(b) != wall {
		t.Errorf("policy file does not match the rendered wall (err %v)", err)
	}
	cmd := (geminiAgent{}).Command(ctx, root, "", "fixture", "", "bypassPermissions", "")
	joined := " " + strings.Join(cmd.Args, " ") + " "
	if !strings.Contains(joined, " --yolo ") || strings.Contains(joined, " -s ") || !strings.Contains(joined, " --policy ") {
		t.Errorf("Full launch args %q", joined)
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
