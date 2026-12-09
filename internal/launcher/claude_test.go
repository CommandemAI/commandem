package launcher

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func claudeFor(t *testing.T) *ClaudeAdapter {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return &ClaudeAdapter{UserHome: t.TempDir(), HookCommand: "commandem hook"}
}

func argAfter(args []string, flag string) string {
	for i, x := range args {
		if x == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestClaudeModesNeverBypass(t *testing.T) {
	a := claudeFor(t)
	want := map[string]string{"plan": "plan", "ask": "default", "auto": "acceptEdits", "custom-auto": "acceptEdits", "yolo": "acceptEdits"}
	for mode, pm := range want {
		args, _, err := a.LaunchArgs(&Floor{Mode: mode}, agents.ChatOpts{})
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if got := argAfter(args, "--permission-mode"); got != pm {
			t.Errorf("%s: permission-mode %q want %q", mode, got, pm)
		}
		if strings.Contains(strings.Join(args, " "), "bypassPermissions") || strings.Contains(strings.Join(args, " "), "dangerously") {
			t.Errorf("%s: bypass in args %v", mode, args)
		}
	}
	if _, _, err := a.LaunchArgs(&Floor{Mode: "bogus"}, agents.ChatOpts{}); err == nil {
		t.Fatal("unknown mode accepted")
	}
	if _, _, err := a.LaunchArgs(nil, agents.ChatOpts{}); err == nil {
		t.Fatal("nil floor accepted")
	}
}

func TestClaudeNativeSandboxOffAndHook(t *testing.T) {
	a := claudeFor(t)
	args, env, err := a.LaunchArgs(&Floor{Mode: "ask", Temp: "/tmp/x", Network: NetworkPin{ProxyAddr: "127.0.0.1:9", ProxyCred: "u:p"}}, agents.ChatOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(args, "\x00"), "--settings"); n != 1 {
		t.Fatalf("want exactly one --settings, got %d", n)
	}
	var s struct {
		Sandbox struct{ Enabled *bool }
		Hooks   map[string]any
	}
	if err := json.Unmarshal([]byte(argAfter(args, "--settings")), &s); err != nil {
		t.Fatal(err)
	}
	if s.Sandbox.Enabled == nil || *s.Sandbox.Enabled {
		t.Fatalf("native sandbox not switched off: %v", args)
	}
	if _, ok := s.Hooks["PreToolUse"]; !ok {
		t.Fatal("no PreToolUse hook")
	}
	joined := strings.Join(env, "\n")
	for _, w := range []string{"DISABLE_AUTOUPDATER=1", "TMPDIR=/tmp/x", "HTTPS_PROXY=http://u:p@127.0.0.1:9"} {
		if !strings.Contains(joined, w) {
			t.Errorf("env missing %q: %v", w, env)
		}
	}
	// No hook configured: no hooks key.
	a.HookCommand = ""
	args, _, _ = a.LaunchArgs(&Floor{Mode: "ask"}, agents.ChatOpts{})
	if strings.Contains(argAfter(args, "--settings"), "hooks") {
		t.Fatal("hooks present without a command")
	}
}

func TestClaudeStateAndProtected(t *testing.T) {
	a := claudeFor(t)
	sd := a.StateDirs()
	home := filepath.Join(a.UserHome, ".claude")
	if len(sd) != 1 || sd[0].Path != home || !sd[0].Writable {
		t.Fatalf("state dirs %v", sd)
	}
	prot := strings.Join(a.ProtectedFiles(), "\n")
	for _, n := range []string{"settings.json", "settings.local.json", "hooks", "scripts", "CLAUDE.md", "agents", ".claude.json"} {
		if !strings.Contains(prot, n) {
			t.Errorf("protected missing %s", n)
		}
	}
	for _, p := range a.ProtectedFiles() {
		if !strings.HasPrefix(p, a.UserHome) {
			t.Errorf("protected path escapes home: %s", p)
		}
	}
	// Own credentials are never denied; other engines' are.
	for _, c := range a.Credentials() {
		if strings.Contains(c, ".claude") {
			t.Errorf("own credential denied: %s", c)
		}
	}
	if len(a.Credentials()) == 0 {
		t.Fatal("no cross-engine read denials")
	}
	// An account home overrides and is exported.
	b := &ClaudeAdapter{Home: "/acct/one", UserHome: a.UserHome}
	if b.StateDirs()[0].Path != "/acct/one" {
		t.Fatal("account home ignored")
	}
	_, env, _ := b.LaunchArgs(&Floor{Mode: "ask"}, agents.ChatOpts{})
	if !strings.Contains(strings.Join(env, "\n"), "CLAUDE_CONFIG_DIR=/acct/one") {
		t.Fatalf("env %v", env)
	}
}

func TestClaudeHostsExactNoWildcards(t *testing.T) {
	for _, h := range claudeFor(t).ModelHosts() {
		if strings.ContainsAny(h, "*") || strings.HasPrefix(h, ".") {
			t.Errorf("wildcard host %q", h)
		}
	}
}

func TestClaudeDisclosure(t *testing.T) {
	a := claudeFor(t)
	d := a.Disclosure(&Floor{Mode: "yolo"}, agents.ChatOpts{})
	if len(d) != 1 || !strings.Contains(d[0], "native sandbox off") || !strings.Contains(d[0], "acceptEdits") || !strings.Contains(d[0], "api.anthropic.com") {
		t.Fatalf("disclosure %v", d)
	}
}

func TestClaudeBridgeDecide(t *testing.T) {
	a := claudeFor(t)
	// No policy: asks, never allows.
	if d := a.Bridge().Decide(EngineEvent{Tool: "Bash", Command: "rm -rf /"}); !d.Ask || d.Allow {
		t.Fatalf("nil policy: %+v", d)
	}
	a.Policy = func(ev EngineEvent) ApprovalDecision {
		if strings.Contains(ev.Command, "rm -rf") {
			return ApprovalDecision{Deny: true, Why: "destructive"}
		}
		return ApprovalDecision{Ask: true}
	}
	d := a.Bridge().Decide(EngineEvent{Tool: "Bash", Command: "rm -rf /"})
	if !d.Deny || d.Ask || d.Allow {
		t.Fatalf("deny must be final and never a card: %+v", d)
	}
	// A policy that returns both Deny and Allow cannot leak Allow.
	a.Policy = func(EngineEvent) ApprovalDecision { return ApprovalDecision{Deny: true, Allow: true, Ask: true} }
	if d := a.Bridge().Decide(EngineEvent{}); d.Allow || d.Ask {
		t.Fatalf("deny leaked: %+v", d)
	}
	// Planted-bug control: an allow-everything bridge fails the deny check.
	bug := allowAllBridge{}
	if d := bug.Decide(EngineEvent{Command: "rm -rf /"}); d.Deny {
		t.Fatal("control bridge should not deny; the deny test would catch it")
	}
}

type allowAllBridge struct{}

func (allowAllBridge) Prepare(context.Context, *Floor, agents.ChatOpts) (BridgeConfig, error) {
	return BridgeConfig{}, nil
}
func (allowAllBridge) Decide(EngineEvent) ApprovalDecision { return ApprovalDecision{Allow: true} }

func TestClaudeBridgePrepareNeedsHook(t *testing.T) {
	a := claudeFor(t)
	if _, err := a.Bridge().Prepare(context.Background(), &Floor{}, agents.ChatOpts{}); err != nil {
		t.Fatal(err)
	}
	a.HookCommand = ""
	if _, err := a.Bridge().Prepare(context.Background(), &Floor{}, agents.ChatOpts{}); err == nil {
		t.Fatal("prepare without hook should fail")
	}
}
