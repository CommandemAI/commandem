package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestPersonaArgsNilIsExactPriorArgv(t *testing.T) {
	if a := personaArgs(nil); a != nil {
		t.Fatalf("no persona must add nothing, got %v", a)
	}
	if a := personaArgs(&ChatPersona{Slug: "x"}); len(a) != 0 {
		t.Fatalf("an empty persona must add nothing, got %v", a)
	}
}

func TestPersonaArgsAppendsPromptAndToolLimit(t *testing.T) {
	a := personaArgs(&ChatPersona{System: "  You are the Reviewer.  ", Tools: []string{"Read", "Grep"}})
	want := []string{"--append-system-prompt", "You are the Reviewer.", "--tools", "Read,Grep", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`}
	if strings.Join(a, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q want %q", a, want)
	}
}

func TestPersonaPromptIsBounded(t *testing.T) {
	a := personaArgs(&ChatPersona{System: strings.Repeat("x", personaMaxSystemBytes*2)})
	if len(a) != 2 || len(a[1]) != personaMaxSystemBytes {
		t.Fatalf("prompt not clamped: %d", len(a[1]))
	}
}

// The persona must never widen the policy wall: chatArgs (the wall) is built
// independently and personaArgs appends only prompt + tool-set flags.
func TestPersonaNeverTouchesTheDenyWall(t *testing.T) {
	base := chatArgs(policy.EffectiveFor(""), "default", "sess-1", false, "", "", "", false, false, AutonomyStandard)
	for _, f := range personaArgs(&ChatPersona{System: "s", Tools: []string{"Bash"}}) {
		if f == "--disallowedTools" || f == "--allowedTools" || f == "--resume" {
			t.Fatalf("persona emitted wall/session flag %s", f)
		}
	}
	if !contains(base, "--resume") {
		t.Fatal("same-session resume flag must remain from chatArgs")
	}
}

// Switching persona mid-chat restarts claude on the SAME session: the argv the
// restart builds keeps --resume <id> (history) AND carries the new persona,
// and switching to a different persona changes only the persona flags.
func TestPersonaSwitchKeepsTheResumedSession(t *testing.T) {
	build := func(p *ChatPersona) []string {
		a := chatArgs(policy.EffectiveFor(""), "default", "sess-42", false, "", "", "", false, false, AutonomyStandard)
		return append(a, personaArgs(p)...)
	}
	before := build(&ChatPersona{System: "You are the Developer."})
	after := build(&ChatPersona{System: "You are the Reviewer.", Tools: []string{"Read"}})
	for _, argv := range [][]string{before, after} {
		i := argIndex(argv, "--resume")
		if i < 0 || argv[i+1] != "sess-42" {
			t.Fatalf("same session id must be resumed: %v", argv)
		}
		if contains(argv, "--fork-session") {
			t.Fatalf("a persona switch must not fork the session: %v", argv)
		}
	}
	if !contains(after, "You are the Reviewer.") || contains(after, "You are the Developer.") {
		t.Fatalf("new persona must replace the old: %v", after)
	}
}

func argIndex(a []string, s string) int {
	for i, v := range a {
		if v == s {
			return i
		}
	}
	return -1
}

// Audit fix: an empty allow-list must not mean "no limit". A declared limit
// that translated to nothing starts claude with `--tools ""` (no built-ins).
func TestPersonaDeclaredEmptyLimitDisablesTools(t *testing.T) {
	a := personaArgs(&ChatPersona{LimitDeclared: true})
	i := argIndex(a, "--tools")
	if i < 0 || a[i+1] != "" {
		t.Fatalf("declared empty limit must emit --tools \"\": %v", a)
	}
	// Red control: no limit declared emits no --tools at all.
	if b := personaArgs(&ChatPersona{System: "s"}); argIndex(b, "--tools") >= 0 {
		t.Fatalf("undeclared limit must not emit --tools: %v", b)
	}
}

// --tools does not restrict MCP tools, so a limited persona also strips MCP
// servers; one that names its own MCP servers is labelled partial instead.
func TestPersonaLimitStripsMCPUnlessDeclared(t *testing.T) {
	a := personaArgs(&ChatPersona{Tools: []string{"Read"}, LimitDeclared: true})
	if argIndex(a, "--strict-mcp-config") < 0 || argIndex(a, "--mcp-config") < 0 {
		t.Fatalf("limited persona must strip MCP: %v", a)
	}
	if b := personaArgs(&ChatPersona{System: "s"}); argIndex(b, "--strict-mcp-config") >= 0 {
		t.Fatalf("unlimited persona must keep the owner's MCP: %v", b)
	}
	// Audit M1: declaring servers narrows to those servers; it never restores
	// the ambient set (this test used to pin the opposite).
	d := PersonaDeliveryFor("claude", PersonaRoute{}, &ChatPersona{Tools: []string{"Read"}, LimitDeclared: true, DeclaresMCP: true,
		MCPAllowed: []string{"docs"}, MCPConfig: `{"mcpServers":{"docs":{"type":"http","url":"https://x.invalid"}}}`})
	if d.Enforcement != EnforcementPartial || argIndex(d.Args, "--strict-mcp-config") < 0 || !strings.Contains(strings.Join(d.Args, " "), "docs") {
		t.Fatalf("declared MCP must be partial and limited to the declared servers: %+v", d)
	}
}

func TestClaudePersonaLabels(t *testing.T) {
	cases := []struct {
		p    *ChatPersona
		want string
		enf  string
	}{
		{&ChatPersona{System: "s"}, "Persona: instructions only, not enforced.", EnforcementInstructed},
		{&ChatPersona{System: "s", Tools: []string{"Read"}, LimitDeclared: true}, "Persona: enforced.", EnforcementEnforced},
	}
	for _, c := range cases {
		d := PersonaDeliveryFor("claude", PersonaRoute{}, c.p)
		if d.Enforcement != c.enf || !strings.HasPrefix(d.Label, c.want) {
			t.Errorf("%+v -> %+v", c.p, d)
		}
	}
	bash := PersonaDeliveryFor("claude", PersonaRoute{}, &ChatPersona{Tools: []string{"Read"}, LimitDeclared: true, BashPatterns: []string{"Bash(git show:*)"}})
	if !strings.Contains(bash.Label, "never widened") {
		t.Fatalf("dropped Bash pattern must be named: %s", bash.Label)
	}
}

// S6c: MCP narrowing applies whether or not the persona also limits tools.
func TestPersonaDeclaredMCPNarrowsEvenWithoutAToolLimit(t *testing.T) {
	a := personaArgs(&ChatPersona{System: "s", DeclaresMCP: true, MCPAllowed: []string{"docs"},
		MCPConfig: `{"mcpServers":{"docs":{"type":"http","url":"https://x.invalid"}}}`})
	if argIndex(a, "--strict-mcp-config") < 0 || !strings.Contains(strings.Join(a, " "), "docs") {
		t.Fatalf("a persona that declares MCP servers must be limited to them without a tool limit too: %v", a)
	}
	if b := personaArgs(&ChatPersona{System: "s"}); argIndex(b, "--strict-mcp-config") >= 0 {
		t.Fatalf("no tool limit and no declared servers must keep the owner's MCP: %v", b)
	}
}
