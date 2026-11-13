package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// claudePersonaFixture installs a fake claude that logs its argv and every
// stdin line, and answers each turn with a result. It stands in for the real
// binary (no Claude turn runs).
func claudePersonaFixture(t *testing.T) (home, argvLog, stdinLog string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_POWER_MODE", "")
	argvLog = filepath.Join(home, "argv")
	stdinLog = filepath.Join(home, "stdin")
	t.Setenv("CM_PERSONA_ARGV", argvLog)
	t.Setenv("CM_PERSONA_STDIN", stdinLog)
	bin := filepath.Join(home, "claude")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$CM_PERSONA_ARGV"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-a","model":"opus"}'
while IFS= read -r turn; do
  printf '%s\n' "$turn" >> "$CM_PERSONA_STDIN"
  printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-a","result":"ok"}'
done
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	return home, argvLog, stdinLog
}

var (
	personaOne = &ChatPersona{Slug: "one", System: "Your codename is LYNX-4.", Tools: []string{"Read"}, Capabilities: []string{"read"}, LimitDeclared: true}
	personaTwo = &ChatPersona{Slug: "two", System: "Your codename is TAPIR-6.", Tools: []string{"Read"}, Capabilities: []string{"read"}, LimitDeclared: true}
)

const swapMarker = "[Commandem notice: persona changed]"

// runPersonaChat sends the given turns and returns the hello event.
func runPersonaChat(t *testing.T, home string, opts ChatOpts, turns ...string) ChatEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	opts.Project, opts.WorkingDir, opts.NoSeed = "persona-fx", home, true
	var in strings.Builder
	for _, x := range turns {
		in.WriteString(`{"text":` + jsonQuote(x) + "}\n")
	}
	var out bytes.Buffer
	if err := Chat(ctx, opts, strings.NewReader(in.String()), &out); err != nil {
		t.Fatalf("chat: %v\n%s", err, out.String())
	}
	dec := json.NewDecoder(&out)
	for dec.More() {
		var e ChatEvent
		if dec.Decode(&e) != nil {
			break
		}
		if e.Event == "hello" {
			return e
		}
	}
	t.Fatalf("no hello in:\n%s", out.String())
	return ChatEvent{}
}

func jsonQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func readLog(t *testing.T, p string) string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return string(b)
}

func TestClaudePersonaSwapOnResumeInjectsBlockOnceAndGradesPartial(t *testing.T) {
	home, argvLog, stdinLog := claudePersonaFixture(t)
	if err := SavePersonaRecord("claude", "sess-a", personaOne); err != nil {
		t.Fatal(err)
	}
	hello := runPersonaChat(t, home, ChatOpts{ResumeID: "sess-a", Persona: personaTwo}, "first turn", "second turn")
	log := readLog(t, stdinLog)
	if n := strings.Count(log, swapMarker); n != 1 {
		t.Fatalf("swap block must appear exactly once, got %d:\n%s", n, log)
	}
	lines := strings.Split(strings.TrimSpace(log), "\n")
	if len(lines) < 1 || !strings.Contains(lines[0], swapMarker) || !strings.Contains(lines[0], "TAPIR-6") ||
		!strings.Contains(lines[0], "previous persona's instructions no longer apply") || !strings.Contains(lines[0], "first turn") {
		t.Fatalf("first user message lacks the framed block:\n%s", log)
	}
	for _, l := range lines[1:] {
		if strings.Contains(l, swapMarker) || strings.Contains(l, "TAPIR-6") {
			t.Fatalf("a later turn repeated the block: %s", l)
		}
	}
	if !strings.Contains(readLog(t, argvLog), "--append-system-prompt Your codename is TAPIR-6.") {
		t.Fatal("the new --append-system-prompt must still be sent")
	}
	if hello.PersonaEnforcement != EnforcementPartial || !strings.Contains(hello.PersonaLabel, "Tool limits enforced. New instructions were added to the conversation; the earlier persona's instructions remain in history.") {
		t.Fatalf("hello after swap: %q %q", hello.PersonaEnforcement, hello.PersonaLabel)
	}
	rec, ok := LookupPersonaRecord("claude", "sess-a")
	if !ok || rec.Hash != personaHash(personaTwo) || !rec.Swapped {
		t.Fatalf("delivery not recorded: %+v", rec)
	}
}

func TestClaudePersonaRelaunchAfterSwapDoesNotReinjectAndKeepsPartial(t *testing.T) {
	home, _, stdinLog := claudePersonaFixture(t)
	_ = SavePersonaRecord("claude", "sess-a", personaOne)
	runPersonaChat(t, home, ChatOpts{ResumeID: "sess-a", Persona: personaTwo}, "one")
	if err := os.Remove(stdinLog); err != nil {
		t.Fatal(err)
	}
	hello := runPersonaChat(t, home, ChatOpts{ResumeID: "sess-a", Persona: personaTwo}, "after relaunch")
	if log := readLog(t, stdinLog); strings.Contains(log, swapMarker) {
		t.Fatalf("a relaunch re-injected the block:\n%s", log)
	}
	if hello.PersonaEnforcement != EnforcementPartial {
		t.Fatalf("a swapped session must stay partial after relaunch, got %q", hello.PersonaEnforcement)
	}
}

func TestClaudePersonaAtCreationInjectsNothingAndKeepsOriginalGrade(t *testing.T) {
	home, _, stdinLog := claudePersonaFixture(t)
	hello := runPersonaChat(t, home, ChatOpts{Persona: personaOne}, "hello")
	if log := readLog(t, stdinLog); strings.Contains(log, swapMarker) || strings.Contains(log, "LYNX-4") {
		t.Fatalf("session creation must not inject the persona into the conversation:\n%s", log)
	}
	if hello.PersonaEnforcement != EnforcementEnforced || !strings.HasPrefix(hello.PersonaLabel, labelEnforcedHead) {
		t.Fatalf("creation grade changed: %q %q", hello.PersonaEnforcement, hello.PersonaLabel)
	}
	if rec, ok := LookupPersonaRecord("claude", "sess-a"); !ok || rec.Hash != personaHash(personaOne) || rec.Swapped {
		t.Fatalf("creation not recorded: %+v ok=%v", rec, ok)
	}
	// Resuming with the SAME persona later is not a swap.
	_ = os.Remove(stdinLog)
	h2 := runPersonaChat(t, home, ChatOpts{ResumeID: "sess-a", Persona: personaOne}, "again")
	if strings.Contains(readLog(t, stdinLog), swapMarker) || h2.PersonaEnforcement != EnforcementEnforced {
		t.Fatalf("same-persona resume treated as a swap: %q", h2.PersonaEnforcement)
	}
}

func TestClaudePersonaNewConversationChoiceStartsFreshSession(t *testing.T) {
	home, argvLog, stdinLog := claudePersonaFixture(t)
	_ = SavePersonaRecord("claude", "sess-a", personaOne)
	hello := runPersonaChat(t, home, ChatOpts{ResumeID: "sess-a", Persona: personaTwo, PersonaNewConversation: true}, "hi")
	if strings.Contains(readLog(t, argvLog), "--resume") || strings.Contains(readLog(t, stdinLog), swapMarker) {
		t.Fatalf("new-chat choice must not resume or inject:\nargv=%s", readLog(t, argvLog))
	}
	if hello.PersonaEnforcement != EnforcementEnforced {
		t.Fatalf("a fresh session keeps the creation grade, got %q", hello.PersonaEnforcement)
	}
}

func TestClaudePersonaSwapPlanUnit(t *testing.T) {
	// Unknown prior (no record) on a resume with a persona counts as a swap.
	d := PersonaDeliveryFor("claude", PersonaRoute{Resuming: true}, personaTwo)
	if d.InstructionMessage == "" || d.Enforcement != EnforcementPartial {
		t.Fatalf("%+v", d)
	}
	// Unlimited persona after a swap is instructions-only, never "tool limits enforced".
	free := &ChatPersona{Slug: "f", System: "Be brief."}
	d = PersonaDeliveryFor("claude", PersonaRoute{Resuming: true, PriorHash: "x"}, free)
	if d.Enforcement != EnforcementInstructed || strings.Contains(d.Label, "Tool limits enforced") {
		t.Fatalf("%+v", d)
	}
	// The block is bounded to the same cap.
	big := &ChatPersona{Slug: "b", System: strings.Repeat("x", personaMaxSystemBytes*2)}
	if m := claudeSwapMessage(big); len(m) > personaMaxSystemBytes+1024 {
		t.Fatalf("block not bounded: %d", len(m))
	}
	// Clearing a persona on a session that carries one retires it once.
	d = PersonaDeliveryFor("claude", PersonaRoute{Resuming: true, PriorHash: "x"}, nil)
	if d.InstructionMessage == "" || d.Label != "" {
		t.Fatalf("%+v", d)
	}
	if d = PersonaDeliveryFor("claude", PersonaRoute{Resuming: true}, nil); d.InstructionMessage != "" {
		t.Fatalf("no prior persona, nothing to retire: %+v", d)
	}
}
