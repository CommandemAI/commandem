package agents

// Antigravity persona delivery. Established by the live checks
// (the data persona live checks note (internal), A1-A6) on agy 1.5.7:
//
//	--agent <slug> with a project-local .agents/agents/<slug>/agent.md applies
//	  the persona text and the `tools:` frontmatter, but ONLY when a
//	  conversation is CREATED (A1 persona applied, A4 tool limit applied).
//	--agent on a --conversation resume is IGNORED (A3 and the disambiguating
//	  A6, where no earlier marker existed).
//
// So a persona is a property of a conversation, fixed at creation. A pick on an
// open Antigravity chat does not pretend to apply: the conversation keeps what
// it has and the label says so. The owner may explicitly start a NEW
// conversation with the persona (history is not carried); the proxy honors that
// only when the app set COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION.
//
// The agent file is written into the project only for the creation turn and
// removed when that turn ends, so it never lingers as an untracked file in the
// owner's repository. Whether a conversation keeps its persona after the file
// is removed was NOT live-tested (the checks kept the file); that is recorded
// as open in the data document.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PersonaAntigravityTools maps a portable capability to the Antigravity tool
// name used in agent frontmatter. bash and write are the names the live turns
// observed (run_command, write_file); read/grep/edit are the documented names
// in internal/agentdef/compile (not exercised live). A wrong name only makes
// the persona's tool set narrower, never wider.
var PersonaAntigravityTools = map[string]string{
	"read": "view_file", "grep": "grep_search", "edit": "replace_file_content",
	"bash": "run_command", "write": "write_file",
}

const antigravityPersonaMarker = "# commandem-chat-persona: generated for one conversation start, removed afterwards"

func antigravityAgentName(slug string) string { return "commandem-persona-" + slug }

func antigravityAgentRel(slug string) string {
	return filepath.Join(".agents", "agents", antigravityAgentName(slug), "agent.md")
}

// antigravityAgentFile renders the agent.md the live checks verified.
func antigravityAgentFile(p *ChatPersona, tools []string) []byte {
	var b strings.Builder
	b.WriteString("---\n" + antigravityPersonaMarker + "\n")
	fmt.Fprintf(&b, "name: %s\ndescription: Commandem chat tab persona\n", antigravityAgentName(p.Slug))
	if p.limited() {
		b.WriteString("tools:\n")
		for _, t := range tools {
			fmt.Fprintf(&b, "  - %s\n", t)
		}
	}
	b.WriteString("---\n\n")
	sys := strings.TrimSpace(p.System)
	if len(sys) > personaMaxSystemBytes {
		sys = sys[:personaMaxSystemBytes]
	}
	b.WriteString(sys + "\n")
	return []byte(b.String())
}

const antigravityFixed = " Antigravity fixes a persona when a conversation is created."

func antigravityPersonaDelivery(d PersonaDelivery, route PersonaRoute, p *ChatPersona) PersonaDelivery {
	changed := route.Resuming && personaHash(p) != route.PriorHash
	if p == nil {
		if route.Resuming && route.PriorHash != "" {
			d.Enforcement = EnforcementUnsupported
			d.Label = "Persona: not changed." + antigravityFixed + " This conversation keeps the persona it was created with. Start a new conversation to drop it (history is not carried)."
		}
		return d
	}
	if changed {
		d.Enforcement = EnforcementUnsupported
		d.Label = "Persona: not applied." + antigravityFixed + " This conversation keeps what it has. Start a new conversation to use this persona (history is not carried), or leave it unchanged."
		return d
	}
	if route.Resuming {
		// Same persona as at creation: nothing to send, state what it is.
		return antigravityGrade(d, p)
	}
	var tools []string
	has := map[string]bool{}
	for _, c := range p.Capabilities {
		if n := PersonaAntigravityTools[c]; n != "" && !has[n] {
			has[n] = true
			tools = append(tools, n)
		}
	}
	sort.Strings(tools)
	if p.limited() && len(tools) == 0 {
		// Fail closed: an empty `tools:` list is not known to mean "no tools".
		d.Refusal = "This persona's tool limit names no tool Antigravity can express, and an empty tool list is not known to remove tools. The conversation was not started so it cannot run with more tools than the persona allows."
		d.Enforcement = EnforcementUnsupported
		d.Label = "Persona: not applied. Its tool limit cannot be expressed for Antigravity."
		return d
	}
	d.ProjectFiles = map[string][]byte{antigravityAgentRel(p.Slug): antigravityAgentFile(p, tools)}
	d.Args = []string{"--agent", antigravityAgentName(p.Slug)}
	return antigravityGrade(d, p)
}

func antigravityGrade(d PersonaDelivery, p *ChatPersona) PersonaDelivery {
	if p.limited() {
		d.Enforcement = EnforcementPartial
		d.Label = "Persona: partly enforced. Antigravity is started with only the file, search, edit and shell tools the persona allows; its other tools are not limited." + antigravityFixed + " The instructions can be ignored." + droppedBashNote(p)
	} else {
		d.Enforcement = EnforcementInstructed
		d.Label = labelInstructedHead + " Antigravity receives the instructions when the conversation is created and can ignore them." + antigravityFixed
	}
	return d
}

// writeProjectFiles writes the delivery's project files (0600) and returns a
// cleanup that removes them and any directory it created. An existing file
// that is not ours is never overwritten.
func writeProjectFiles(dir string, files map[string][]byte) (func(), error) {
	var created []string
	cleanup := func() {
		for i := len(created) - 1; i >= 0; i-- {
			_ = os.Remove(created[i]) // files, then now-empty directories
		}
	}
	for rel, data := range files {
		if !safeOverlayRel(rel) {
			cleanup()
			return func() {}, fmt.Errorf("refusing persona file path %q", rel)
		}
		dst := filepath.Join(dir, rel)
		if old, err := os.ReadFile(dst); err == nil && !strings.Contains(string(old), antigravityPersonaMarker) {
			cleanup()
			return func() {}, fmt.Errorf("%s already exists and is not a Commandem persona file; it was not overwritten", rel)
		}
		// Create missing parent directories, remembering each so cleanup can
		// remove exactly what was added.
		var missing []string
		for p := filepath.Dir(dst); p != dir && p != filepath.Dir(p); p = filepath.Dir(p) {
			if _, err := os.Stat(p); err == nil {
				break
			}
			missing = append(missing, p)
		}
		for i := len(missing) - 1; i >= 0; i-- {
			if err := os.Mkdir(missing[i], 0o755); err != nil {
				cleanup()
				return func() {}, err
			}
			created = append(created, missing[i])
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			cleanup()
			return func() {}, err
		}
		created = append(created, dst)
	}
	return cleanup, nil
}
