package brief_test

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/brief"
)

// Every supported agent must follow every chat-facing directive. An agent
// either reads an instruction file that brief writes (claude, codex, gemini)
// or gets the composed text as a preamble on the first turn of each chat
// process. A preamble whose proxy hook lives in a reserved file is listed as
// pending with the exact line to add, so the gap is visible, never silent.

var chatHeadings = map[string]string{
	"ask-options":       "Ask with options, never prose questions",
	"american-spelling": "Use American spelling",
	"reply-headings":    "Format longer replies with headings",

	"no-publish":             "Repository visibility: never publish without approval",
	"causal":                 "Causal design: every change explains itself",
	"name-subagents-by-role": "Name sub-agents by their role",
	"name-things-not-ids":    "Name things by what they are, not by their id",
	"scannable-replies":      "Structure replies so they can be scanned",
}

func registeredAgents() []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range agentspec.Registry() {
		seen[s.Name] = true
		out = append(out, s.Name)
	}
	for _, a := range agentcli.Registry() {
		if !seen[a.Name] {
			out = append(out, a.Name)
		}
	}
	// Dynamic classes: user-declared HTTP profiles and custom ACP agents.
	return append(out, "api:example", "acp:example")
}

func TestChatFacingModulesAreTheExpectedSet(t *testing.T) {
	want := []string{"ask-options", "american-spelling", "reply-headings", "no-publish", "causal",
		"name-subagents-by-role", "name-things-not-ids", "scannable-replies"}
	if strings.Join(brief.ChatFacingModuleIDs, ",") != strings.Join(want, ",") {
		t.Fatalf("chat-facing modules = %v, want %v", brief.ChatFacingModuleIDs, want)
	}
}

func TestChatDirectiveTextFollowsEachModulesConfig(t *testing.T) {
	c := brief.DefaultModuleConfig()
	text := c.ChatDirectiveText()
	for id, h := range chatHeadings {
		if !strings.Contains(text, "## "+h) {
			t.Errorf("default text lacks module %s", id)
		}
	}
	if err := c.SetEnabled("reply-headings", false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.ChatDirectiveText(), "## "+chatHeadings["reply-headings"]) {
		t.Error("a disabled module still renders in the chat text")
	}
	if strings.Contains(c.ChatDirectiveText(), "## Isolate concurrent repository work") {
		t.Error("a workflow module leaked into the chat-facing text")
	}
}

func TestEveryRegisteredAgentReceivesEveryChatFacingModule(t *testing.T) {
	c := brief.DefaultModuleConfig()
	for _, agent := range registeredAgents() {
		d, ok := brief.DeliveryFor(agent)
		if !ok {
			t.Errorf("%s: no delivery decision for the chat-facing directives", agent)
			continue
		}
		switch d.Channel {
		case "pending-instruction-file":
			// A reader of a file brief does not write yet: visible, not silent.
			if d.File == "" || d.HookFile == "" || d.HookLine == "" {
				t.Errorf("%s: pending file delivery must name the file, the owner-decision site and the change", agent)
			}
		case "instruction-file":
			if d.File == "" {
				t.Errorf("%s: instruction-file delivery names no file", agent)
			}
			if got := brief.FirstTurnPreambleFor(c, agent); got != "" {
				t.Errorf("%s reads %s; it must not also get a preamble", agent, d.File)
			}
		case "first-turn-preamble":
			got := brief.FirstTurnPreambleFor(c, agent)
			for id, h := range chatHeadings {
				if !strings.Contains(got, "## "+h) {
					t.Errorf("%s: preamble lacks module %s", agent, id)
				}
			}
			if !d.Wired && (d.HookFile == "" || d.HookLine == "") {
				t.Errorf("%s: pending preamble hook must name its reserved file and exact line", agent)
			}
		default:
			t.Errorf("%s: unknown delivery channel %q", agent, d.Channel)
		}
	}
}

// The pending table is printed so a reviewer sees the open hooks.
func TestPendingPreambleHooksAreListed(t *testing.T) {
	for _, agent := range registeredAgents() {
		d, ok := brief.DeliveryFor(agent)
		if !ok {
			continue
		}
		if (d.Channel == "first-turn-preamble" && !d.Wired) || d.Channel == "pending-instruction-file" {
			t.Logf("PENDING %s (%s) -> %s: %s", agent, d.Channel, d.HookFile, d.HookLine)
		}
	}
}
