package agents

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/localchat"
)

func TestChatSessionPolicyRetainsRestrictions(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	global := filepath.Join(state, "policy.toml")
	project := filepath.Join(root, "commandem.toml")
	write(global, "deny = ['synthetic-alpha']\nask = ['synthetic-old-ask']\n")
	write(project, "[policy]\ndeny = ['synthetic-project']\n")
	ctx := withChatSessionPolicy(context.Background(), root)
	write(global, "deny = ['synthetic-beta']\nask = ['synthetic-new-ask']\n")
	write(project, "[policy]\ndeny = ['synthetic-revised']\n")
	for _, cmd := range []string{"synthetic-alpha", "synthetic-beta", "synthetic-project", "synthetic-revised"} {
		if verdict, _ := effectiveChatSessionPolicy(ctx, root).Test(cmd); verdict != "deny" {
			t.Errorf("same-session policy for %s = %s, want deny", cmd, verdict)
		}
	}
	for _, cmd := range []string{"synthetic-old-ask", "synthetic-new-ask"} {
		if verdict, _ := effectiveChatSessionPolicy(ctx, root).Test(cmd); verdict != "ask" {
			t.Errorf("same-session policy for %s = %s, want ask", cmd, verdict)
		}
	}
	fresh := withChatSessionPolicy(context.Background(), root)
	if verdict, _ := effectiveChatSessionPolicy(fresh, root).Test("synthetic-alpha"); verdict == "deny" {
		t.Error("a new session retained the previous session's deny")
	}
}

type chatSessionPolicyProbe struct {
	fakeTurnAgent
	inspect func(context.Context, string)
}

func (p *chatSessionPolicyProbe) Command(ctx context.Context, dir, resume, prompt, model, mode, effort string) *exec.Cmd {
	p.inspect(ctx, dir)
	return p.fakeTurnAgent.Command(ctx, dir, resume, prompt, model, mode, effort)
}

func TestChatSessionPolicyLauncherKeepsPinAcrossTurns(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", state)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("deny = ['synthetic-alpha']\n")
	calls := 0
	probe := &chatSessionPolicyProbe{
		fakeTurnAgent: fakeTurnAgent{script: `printf '%s\n' '{"T":"result","Sid":"policy-fixture"}'`},
		inspect: func(ctx context.Context, dir string) {
			calls++
			if calls == 1 {
				write("deny = ['synthetic-beta']\n")
			}
			for _, command := range []string{"synthetic-alpha", "synthetic-beta"} {
				if verdict, _ := effectiveChatSessionPolicy(ctx, dir).Test(command); verdict != "deny" {
					t.Errorf("turn %d policy for %s = %s, want deny", calls, command, verdict)
				}
			}
		},
	}
	input := strings.NewReader("{\"text\":\"first\"}\n{\"text\":\"second\"}\n")
	if err := ChatViaAgent(t.Context(), probe, ChatOpts{Project: "policy-fixture", WorkingDir: root}, input, io.Discard); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("launched %d turns, want 2", calls)
	}
}

func pinThenRemoveProjectDeny(t *testing.T, ctx context.Context, root, rule string) context.Context {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Cleanup(interactionevents.FlushApprovalJournal)
	path := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(path, []byte("[policy]\ndeny = ['"+rule+"']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pinned := withChatSessionPolicy(ctx, root)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	return pinned
}

func TestChatSessionPolicyLocalApprovals(t *testing.T) {
	root := localToolFixture(t)
	ctx := pinThenRemoveProjectDeny(t, t.Context(), root, "printf")
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull}
	call := localchat.ToolCall{ID: "policy-fixture", Name: "shell", Arguments: `{"command":"printf fixture"}`}
	if result := handleLocalTool(ctx, opts, call, func(ChatEvent) {}); !result.IsError || !strings.Contains(result.Text, "denied by project policy") {
		t.Fatalf("local request did not retain policy deny: %+v", result)
	}
}

func TestChatSessionPolicyCodexApprovals(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	t.Setenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS", "1")
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx = pinThenRemoveProjectDeny(t, ctx, root, "Bash(touch denied-marker:*)")
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
	var declined bool
	_, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "wrapped-deny", func(event ChatEvent) {
		declined = declined || strings.Contains(event.Text, "decision=decline")
	})
	if err != nil || !declined {
		t.Fatalf("Codex request did not retain policy deny: declined=%t err=%v", declined, err)
	}
}

func TestChatSessionPolicyACPApprovals(t *testing.T) {
	geminiACPFixture(t)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx = pinThenRemoveProjectDeny(t, ctx, root, "go test")
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}
	denied, prompted := false, false
	_, err := runGeminiApprovalTurn(ctx, opts, "", "new", func(event ChatEvent) {
		if event.Event == "confirm" {
			prompted = true
			decisions <- decisionLine{ConfirmID: event.ConfirmID, Decision: "deny"}
		}
		denied = denied || (event.Event == "tool_result" && event.ToolError && strings.Contains(event.Text, "denied"))
	})
	if err != nil || !denied || prompted {
		t.Fatalf("ACP request did not retain policy deny: denied=%t prompted=%t err=%v", denied, prompted, err)
	}
}

func TestChatSessionPolicyMuseApprovals(t *testing.T) {
	result := runMuseFixture(t, museRunSpec{
		scenario: "approval-shell",
		policyContext: func(ctx context.Context, root string) context.Context {
			return pinThenRemoveProjectDeny(t, ctx, root, "touch")
		},
		decide: allow,
	})
	if result.err != nil || result.count("confirm") != 0 || result.effect() ||
		!strings.Contains(result.notices(), "explicit project/global policy rule") {
		t.Fatalf("Muse request did not retain policy deny: confirms=%d effect=%t notices=%q err=%v", result.count("confirm"), result.effect(), result.notices(), result.err)
	}
}

func TestChatSessionPolicyAntigravityApprovals(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = pinThenRemoveProjectDeny(t, ctx, root, "printf")
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", approvalTimeout: 50 * time.Millisecond}
	gate, err := newAntigravityApprovalGate(opts, func(ChatEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	defer gate.close()
	go gate.serve(ctx)
	conn := dialAntigravityHook(t, gate, `{"tool_name":"Bash","tool_input":{"command":"printf fixture"},"tool_use_id":"policy-fixture"}`)
	defer conn.Close()
	if decision := readAntigravityDecision(t, conn); decision.Decision != "deny" ||
		!strings.Contains(decision.Reason, "Explicit project/global deny rule") {
		t.Fatalf("Antigravity request did not retain policy deny: %+v", decision)
	}
}

func TestChatSessionPolicyGeminiWallRetainsDeniedRule(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	global := filepath.Join(state, "policy.toml")
	if err := os.WriteFile(global, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := withChatSessionPolicy(context.Background(), root)
	if err := os.WriteFile(global, []byte("unsafe_allow = ['ssh']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	wall := func(ctx context.Context) string {
		t.Helper()
		args := (geminiAgent{}).Command(ctx, root, "", "fixture", "", "bypassPermissions", "").Args
		for i, arg := range args {
			if arg == "--policy" && i+1 < len(args) {
				body, err := os.ReadFile(args[i+1])
				if err != nil {
					t.Fatal(err)
				}
				return string(body)
			}
		}
		t.Fatal("Gemini fixture did not supply a native wall")
		return ""
	}
	pinned := effectiveChatSessionPolicy(ctx, root)
	if len(pinned.RefusedLifts) != 1 {
		t.Fatalf("refused lifts = %+v, want one", pinned.RefusedLifts)
	}
	if got, want := wall(ctx), geminiFullWallPolicy(pinned); got != want {
		t.Error("Gemini wall differs from the session's pinned policy")
	}
	fresh := withChatSessionPolicy(context.Background(), root)
	if wall(fresh) == geminiFullWallPolicy(pinned) {
		t.Error("a new session did not honor the initial lift")
	}
}

func TestChatSessionPolicyUnattendedRunKeepsPinAcrossTurns(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", state)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("deny = ['synthetic-alpha']\n")
	ctx := WithRunSessionPolicy(t.Context(), root)
	probe := &chatSessionPolicyProbe{
		fakeTurnAgent: fakeTurnAgent{script: `printf '%s\n' '{"T":"result","Sid":"policy-fixture"}'`},
		inspect: func(ctx context.Context, dir string) {
			if verdict, _ := effectiveChatSessionPolicy(ctx, dir).Test("synthetic-alpha"); verdict != "deny" {
				t.Errorf("unattended turn lost its starting deny: %s", verdict)
			}
		},
	}
	for range 2 {
		if _, _, _, err := UnattendedTurn(ctx, probe, "fixture", root, "", "", "fixture", ""); err != nil {
			t.Fatal(err)
		}
		write("deny = ['synthetic-beta']\n")
	}
}

func TestChatSessionPolicyAntigravityDeferredLiftNotice(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	ctx := withChatSessionPolicy(t.Context(), root)
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte("unsafe_allow = ['ssh']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gate, err := newAntigravityApprovalGate(ChatOpts{Project: "fixture", WorkingDir: root}, func(ChatEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	defer gate.close()
	go gate.serve(ctx)
	conn := dialAntigravityHook(t, gate, `{"tool_name":"Bash","tool_input":{"command":"ssh fixture.invalid"},"tool_use_id":"deferred-lift"}`)
	defer conn.Close()
	if decision := readAntigravityDecision(t, conn); decision.Decision != "deny" ||
		!strings.Contains(decision.Reason, "saved; applies to new chats") {
		t.Fatalf("deferred lift changed the decision or lacked a notice: %+v", decision)
	}
}

func TestChatSessionPolicyLocalDeferredLiftNotice(t *testing.T) {
	root := localToolFixture(t)
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	ctx := withChatSessionPolicy(t.Context(), root)
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte("unsafe_allow = ['ssh']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull}
	call := localchat.ToolCall{ID: "deferred-lift", Name: "shell", Arguments: `{"command":"ssh"}`}
	if result := handleLocalTool(ctx, opts, call, func(ChatEvent) {}); !result.IsError ||
		!strings.Contains(result.Text, "saved; applies to new chats") {
		t.Fatalf("deferred lift changed the decision or lacked a notice: %+v", result)
	}
}
