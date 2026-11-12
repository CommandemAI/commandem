// Package agentcli is the registry of interactive coding-agent CLIs commandem
// can dispatch a project to (P1 of the v2 "cross-project conductor" roadmap).
//
// Doctrine (ROADMAP "dispatch, don't reimplement"): commandem launches each
// vendor's NATIVE agentic CLI -- it does not reimplement any provider's stream
// protocol or tool-use loop. Each CLI owns its own permissions, tool-calling,
// and session handling; commandem is the conductor that routes the right agent
// to the right project. This is interactive DISPATCH only -- the in-app chat
// and the unattended runner/autopilot stay Claude-protocol-bound by design.
package agentcli

import (
	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/musebin"
	"os/exec"
	"strings"
)

// Agent is an interactive coding-agent CLI.
type Agent struct {
	Name    string   // routing id (lowercase): claude, codex, gemini, copilot, aider
	Bin     string   // executable looked up on PATH
	Args    []string // launch args for an interactive session (usually none)
	Label   string   // human label
	Install string   // hint shown when the CLI is missing
}

// registry is the built-in agent set, in a stable display order (claude first
// as the default). Adding an agent is a one-line append.
var registry = []Agent{
	{Name: "claude", Bin: "claude", Label: "Claude Code", Install: "https://claude.com/claude-code"},
	{Name: "codex", Bin: "codex", Label: "OpenAI Codex", Install: "npm i -g @openai/codex"},
	{Name: "gemini", Bin: "gemini", Label: "Gemini CLI", Install: "npm i -g @google/gemini-cli"},
	{Name: "copilot", Bin: "copilot", Label: "GitHub Copilot CLI", Install: "npm i -g @github/copilot"},
	{Name: "aider", Bin: "aider", Label: "Aider", Install: "pipx install aider-chat"},
	// Block's goose shares its binary name with pressly/goose (a database
	// migration tool, Homebrew formula "goose"); the install hint names the
	// right formula on purpose, and the chat adapter refuses the wrong binary.
	{Name: "goose", Bin: "goose", Label: "Goose (Block)", Install: "brew install block-goose-cli"},
	// EXPERIMENTAL (Mission m-0dbd288f): interactive terminal dispatch only,
	// launched with Grok's own plain/default-ask posture (no args) -- the
	// same "never grant full access by default" floor the chat adapter
	// applies, here satisfied by a live human sitting at the terminal
	// instead of a live ACP approval card.
	{Name: "grok", Bin: "grok", Label: "Grok Build (experimental)", Install: "curl -fsSL https://x.ai/cli/install.sh | bash"},
	// EXPERIMENTAL: interactive terminal dispatch launches Muse's plain TUI,
	// whose own defaults are approval ON and sandbox ON. Chat goes through
	// `muse serve` (internal/agents/museengine.go).
	{Name: "muse", Bin: "muse", Label: "Meta Muse (experimental)", Install: "curl -fsSL https://dev.meta.ai/install.sh | bash"},
}

// DefaultAgent is the fallback when nothing else resolves.
const DefaultAgent = "claude"

// Registry returns a copy of every known agent in display order.
func Registry() []Agent { return append([]Agent(nil), registry...) }

// Names returns the routing ids, for error messages / completion.
func Names() []string {
	out := make([]string, len(registry))
	for i, a := range registry {
		out[i] = a.Name
	}
	return out
}

// Lookup returns the agent by routing name (case-insensitive). A name of the
// form "acp:<profile>" -- the same routing id `commandem chat --agent
// acp:<name>` already honors (Mission 806) -- resolves dynamically against a
// declared custom ACP CLI profile (internal/acpagent, `commandem acp add`)
// instead of the static registry above, so `open --agent acp:<name>` can
// launch the identical declared binary a chat session would, with zero
// per-CLI code here (the generic-adapter point of the acp_agents.toml
// registry). An undeclared or malformed acp: name is a plain "not found",
// handled identically to any other unknown routing id by every caller below.
func Lookup(name string) (Agent, bool) {
	for _, a := range registry {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	return lookupACP(name)
}

// lookupACP resolves "acp:<name>" against acp_agents.toml. Deliberately a
// plain (Agent{}, false) on any failure -- an acpagent.Load decode error, a
// missing profile -- so a broken or absent acp_agents.toml never panics or
// wedges dispatch; it just means the acp: name resolves like any other
// unknown agent.
func lookupACP(name string) (Agent, bool) {
	profileName, ok := acpagent.NameFromRouting(strings.ToLower(strings.TrimSpace(name)))
	if !ok {
		return Agent{}, false
	}
	profile, err := acpagent.Get(profileName)
	if err != nil {
		return Agent{}, false
	}
	return Agent{
		Name:    acpagent.RoutingName(profile.Name),
		Bin:     profile.Command,
		Args:    append([]string(nil), profile.Args...),
		Label:   profile.DisplayLabel(),
		Install: "declared in acp_agents.toml -- see `commandem acp ls`",
	}, true
}

// Resolve picks the agent to dispatch, in priority order: explicit flag value,
// then the project's commandem.toml `agent` field, then DefaultAgent. An unknown
// non-empty name is an error (so a typo fails loudly, never silently runs the
// wrong agent). Empty inputs fall through to the default.
func Resolve(flagValue, projectAgent string) (Agent, error) {
	return ResolveWithDefault(flagValue, projectAgent, "")
}

// ResolveWithDefault is Resolve with an explicit GLOBAL default inserted between
// the project field and the built-in DefaultAgent: flag > project > global >
// built-in. It is how the settings.toml `agent` pref participates in dispatch.
// The global default is applied by NAME with a forgiving contract: an explicit
// flag or project value that names an unknown agent still errors (a typo the
// user just typed should fail loudly), but an unknown GLOBAL default is IGNORED
// and falls through to the built-in default rather than wedging every dispatch
// (a stale pref must never break the fleet). Empty globalDefault = today's
// behavior exactly.
func ResolveWithDefault(flagValue, projectAgent, globalDefault string) (Agent, error) {
	name := strings.TrimSpace(flagValue)
	if name == "" {
		name = strings.TrimSpace(projectAgent)
	}
	explicit := name != "" // came from a flag or the project manifest
	if name == "" {
		name = strings.TrimSpace(globalDefault)
	}
	if name == "" {
		name = DefaultAgent
	}
	a, ok := Lookup(name)
	if !ok {
		if !explicit {
			// An unknown GLOBAL default (or nothing) -> built-in, never an error.
			def, _ := Lookup(DefaultAgent) // DefaultAgent is always registered
			return def, nil
		}
		return Agent{}, &UnknownAgentError{Name: name}
	}
	return a, nil
}

// Path returns the resolved binary path, or "" if the CLI isn't installed.
func (a Agent) Path() string {
	if a.Name == "gemini" {
		return geminibin.Path()
	}
	if a.Name == "grok" {
		return grokbin.Path()
	}
	if a.Name == "muse" {
		return musebin.Path()
	}
	p, err := exec.LookPath(a.Bin)
	if err != nil {
		return ""
	}
	return p
}

// Available reports whether the agent's CLI is on PATH.
func (a Agent) Available() bool { return a.Path() != "" }

// LaunchCommand is the shell command that starts an interactive session
// (bin + any args). The working-dir `cd` is added by the dispatcher.
func (a Agent) LaunchCommand() string {
	if len(a.Args) == 0 {
		return a.Bin
	}
	return a.Bin + " " + strings.Join(a.Args, " ")
}

// UnknownAgentError is returned by Resolve for an unrecognized name.
type UnknownAgentError struct{ Name string }

func (e *UnknownAgentError) Error() string {
	return "unknown agent \"" + e.Name + "\" (known: " + strings.Join(Names(), ", ") + ")"
}
