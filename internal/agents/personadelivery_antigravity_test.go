package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capturingAgy installs a fake `agy` that records its argv and, at spawn time,
// the persona agent file it can see (so a test proves the file existed while
// the process ran and was removed afterwards).
func capturingAgy(t *testing.T, project string) (capture string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	capture = filepath.Join(home, "argv.txt")
	t.Setenv("PERSONA_CAPTURE", capture)
	bin := filepath.Join(home, "agy")
	script := `#!/bin/sh
for a in "$@"; do printf 'ARG:%s\n' "$a"; done > "$PERSONA_CAPTURE"
for f in .agents/agents/*/agent.md; do [ -f "$f" ] && { echo "FILE:$f"; cat "$f"; } ; done >> "$PERSONA_CAPTURE"
echo '{"event":"init","conversation_id":"conv-1"}'
echo '{"event":"result","result":{"conversation_id":"conv-1","status":"SUCCESS","response":"ok"}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	return capture
}

func agyTurn(t *testing.T, project string, p *ChatPersona, resume string, newConv bool) (string, string, error) {
	t.Helper()
	capture := os.Getenv("PERSONA_CAPTURE")
	_ = os.Remove(capture)
	a, _ := LookupTurnAgent("antigravity")
	sid, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: project, Project: "t", Mode: "default", Persona: p, PersonaNewConversation: newConv}, resume, "hello world", func(ChatEvent) {})
	b, _ := os.ReadFile(capture)
	return string(b), sid, err
}

func agyPersona() *ChatPersona {
	return &ChatPersona{Slug: "reviewer", System: "Your codename is OTTER-2.", Capabilities: []string{"read", "grep"}, LimitDeclared: true, Tools: []string{"Read", "Grep"}}
}

// Creation: the agent file (persona text and tools) exists while agy runs,
// --agent names it, and it is gone afterwards. The conversation id is recorded.
func TestAntigravityPersonaAtConversationCreation(t *testing.T) {
	project := t.TempDir()
	capturingAgy(t, project)
	out, sid, err := agyTurn(t, project, agyPersona(), "", false)
	if err != nil || sid != "conv-1" {
		t.Fatalf("sid=%q err=%v\n%s", sid, err, out)
	}
	if !strings.Contains(out, "ARG:--agent\nARG:commandem-persona-reviewer") {
		t.Fatalf("--agent missing:\n%s", out)
	}
	if !strings.Contains(out, "Your codename is OTTER-2.") || !strings.Contains(out, "  - view_file") || !strings.Contains(out, "  - grep_search") || strings.Contains(out, "run_command") {
		t.Fatalf("agent file content at spawn time:\n%s", out)
	}
	if strings.Index(out, "ARG:--agent") > strings.Index(out, "ARG:-p") {
		t.Fatalf("--agent must precede the prompt:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(project, ".agents", "agents", "commandem-persona-reviewer")); !os.IsNotExist(err) {
		t.Fatalf("the generated agent file must be removed after the turn: %v", err)
	}
	if rec, ok := LookupPersonaRecord("antigravity", "conv-1"); !ok || rec.Hash != personaHash(agyPersona()) {
		t.Fatalf("record = %+v ok=%v", rec, ok)
	}
}

// Red controls: no persona sends no --agent and writes no file.
func TestAntigravityNoPersonaSendsNothing(t *testing.T) {
	project := t.TempDir()
	capturingAgy(t, project)
	out, _, err := agyTurn(t, project, nil, "", false)
	if err != nil || strings.Contains(out, "--agent") || strings.Contains(out, "FILE:") {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

// Resume: --agent is ignored by Antigravity, so it is never sent. A changed
// persona does not pretend to apply; an explicit new-conversation drops the
// resume id and creates the conversation with the persona.
func TestAntigravityPersonaOnResumeNeverPretends(t *testing.T) {
	project := t.TempDir()
	capturingAgy(t, project)
	if _, _, err := agyTurn(t, project, agyPersona(), "", false); err != nil {
		t.Fatal(err)
	}
	// Same persona resuming conv-1: nothing sent.
	out, _, err := agyTurn(t, project, agyPersona(), "conv-1", false)
	if err != nil || strings.Contains(out, "--agent") || strings.Contains(out, "FILE:") || !strings.Contains(out, "ARG:--conversation\nARG:conv-1") {
		t.Fatalf("same persona resume: err=%v\n%s", err, out)
	}
	// Different persona on the open conversation: not applied, conversation kept.
	other := agyPersona()
	other.System = "Your codename is WOLF-8."
	out, _, err = agyTurn(t, project, other, "conv-1", false)
	if err != nil || strings.Contains(out, "WOLF-8") || strings.Contains(out, "--agent") || !strings.Contains(out, "ARG:conv-1") {
		t.Fatalf("changed persona on resume must not apply and must keep the conversation: err=%v\n%s", err, out)
	}
	d := PersonaDeliveryFor("antigravity", PersonaRoute{Resuming: true, PriorHash: personaHash(agyPersona())}, other)
	if d.Enforcement != EnforcementUnsupported || !strings.Contains(d.Label, "Start a new conversation") || d.Active() {
		t.Fatalf("label must offer the new conversation and apply nothing: %+v", d)
	}
}

func TestAntigravityExplicitNewConversationStartsFreshWithPersona(t *testing.T) {
	project := t.TempDir()
	capturingAgy(t, project)
	if _, _, err := agyTurn(t, project, agyPersona(), "", false); err != nil {
		t.Fatal(err)
	}
	other := agyPersona()
	other.System = "Your codename is WOLF-8."
	capture := os.Getenv("PERSONA_CAPTURE")
	_ = os.Remove(capture)
	a, _ := LookupTurnAgent("antigravity")
	var out strings.Builder
	_ = ChatViaAgent(context.Background(), a, ChatOpts{WorkingDir: project, Project: "t", Mode: "default", Persona: other, PersonaNewConversation: true, ResumeID: "conv-1"},
		strings.NewReader(`{"text":"hello"}`+"\n"), &out)
	b, _ := os.ReadFile(capture)
	if strings.Contains(string(b), "--conversation") || !strings.Contains(string(b), "WOLF-8") || !strings.Contains(string(b), "ARG:--agent") {
		t.Fatalf("explicit new conversation must create with the new persona and not resume:\n%s", b)
	}
	if !strings.Contains(out.String(), "new Antigravity conversation") {
		t.Fatalf("the proxy must say it started a new conversation: %s", out.String())
	}
}

// Fail closed: a tool limit with nothing expressible refuses the creation turn.
func TestAntigravityUnexpressibleToolLimitRefuses(t *testing.T) {
	project := t.TempDir()
	capture := capturingAgy(t, project)
	p := &ChatPersona{Slug: "x", System: "s", LimitDeclared: true, Capabilities: []string{"glob"}}
	_, _, err := agyTurn(t, project, p, "", false)
	if err == nil || !strings.Contains(err.Error(), "tool limit") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(capture); !os.IsNotExist(statErr) {
		t.Fatal("agy must not start for a refused persona")
	}
}

// A hand-authored file of the same name is never overwritten.
func TestAntigravityDoesNotOverwriteAForeignAgentFile(t *testing.T) {
	project := t.TempDir()
	capturingAgy(t, project)
	dir := filepath.Join(project, ".agents", "agents", "commandem-persona-reviewer")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.md"), []byte("hand written"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := agyTurn(t, project, agyPersona(), "", false); err == nil || !strings.Contains(err.Error(), "not overwritten") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent.md")); string(b) != "hand written" {
		t.Fatalf("foreign file changed: %s", b)
	}
}

func TestAntigravityLabels(t *testing.T) {
	ins := PersonaDeliveryFor("antigravity", PersonaRoute{}, &ChatPersona{Slug: "d", System: "s"})
	if ins.Enforcement != EnforcementInstructed || !strings.Contains(ins.Label, "fixes a persona when a conversation is created") {
		t.Fatalf("%+v", ins)
	}
	lim := PersonaDeliveryFor("antigravity", PersonaRoute{}, agyPersona())
	if lim.Enforcement != EnforcementPartial || !strings.Contains(lim.Label, "other tools are not limited") {
		t.Fatalf("%+v", lim)
	}
	cleared := PersonaDeliveryFor("antigravity", PersonaRoute{Resuming: true, PriorHash: "abc"}, nil)
	if !strings.Contains(cleared.Label, "keeps the persona it was created with") {
		t.Fatalf("%+v", cleared)
	}
	if none := PersonaDeliveryFor("antigravity", PersonaRoute{Resuming: true}, nil); none.Label != "" {
		t.Fatalf("no persona and none recorded must be silent: %+v", none)
	}
}
