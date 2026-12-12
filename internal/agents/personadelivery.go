package agents

// Per-engine Persona delivery seam (Mission m-ff91ecf0 follow-up). A chat tab
// Persona is an agent definition (instructions plus an optional tool limit).
// Each engine takes those two parts through a DIFFERENT channel, and the
// channels differ in whether the engine enforces them. This file turns one
// ChatPersona into everything an adapter needs for its engine, plus the
// enforcement grade and the plain label the app shows. The channels below were
// established by the spike (the persona engines spike design note (internal)) and the 18
// owner-approved real turns (the data persona live checks note (internal)); where a path
// has only been shown on a fake receiver, the label says "instructions" and
// not "enforced".
//
// An adapter that cannot deliver a persona on its current route returns
// EnforcementUnsupported with a label saying the tab is Role-only. It never
// pretends, and it never breaks the chat for it.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Wire vocabulary for ChatEvent.PersonaEnforcement (contract/vocab.json
// "persona_enforcement").
const (
	// EnforcementEnforced: the engine itself removes or refuses what the
	// persona does not allow. Instructions are still only followed by the model.
	EnforcementEnforced = "enforced"
	// EnforcementPartial: some declared limits are enforced and some are not;
	// the label names which.
	EnforcementPartial = "partial"
	// EnforcementInstructed: the persona text reaches the model, nothing is
	// enforced (no tool limit declared, or the engine cannot enforce it).
	EnforcementInstructed = "instructed"
	// EnforcementUnsupported: nothing was delivered; the tab is Role-only.
	EnforcementUnsupported = "unsupported"
)

// PersonaEnforcements lists the wire values (asserted against vocab.json).
func PersonaEnforcements() []string {
	return []string{EnforcementEnforced, EnforcementPartial, EnforcementInstructed, EnforcementUnsupported}
}

// PersonaRoute is what the adapter knows about the path a turn will take.
type PersonaRoute struct {
	// Watched is the interactive path (codex app-server, gemini ACP).
	Watched bool
	// APIKey is true when the engine authenticates with an API key (Gemini:
	// the only route the overlay was verified on).
	APIKey bool
	// Resuming: the turn resumes an existing provider session. PriorHash is the
	// hash of the persona that session was created or last updated with ("" =
	// none or unknown; see personarecord.go).
	Resuming  bool
	PriorHash string
	// PriorSwapped (Claude): the session was swapped before, so its system
	// prompt still holds the original persona (personarecord.go Swapped).
	PriorSwapped bool
	// MCPServers are the server names a limited persona can switch off (Codex).
	MCPServers []string
}

// PersonaDelivery is the per-engine plan. Nothing in it is a secret: overlay
// files hold persona text and generated policy only, never credentials.
type PersonaDelivery struct {
	Engine string
	// Args are argv additions. A token "{overlay}" is replaced by the overlay
	// home path at spawn (ResolveArgs).
	Args []string
	// OverlayFiles are written (0600) under a fresh 0700 overlay home, keyed by
	// the relative path inside it.
	OverlayFiles map[string][]byte
	Enforcement  string
	Label        string
	// Codex app-server (watched): developer instructions for a NEW thread, the
	// `config` object for thread/start|resume, items appended with
	// thread/inject_items on a persona change, and the approval policy a
	// persona turn must use.
	DeveloperInstructions string
	ThreadConfig          map[string]any
	InjectItems           []map[string]any
	ApprovalPolicy        string
	// ProjectFiles are written under the project directory for ONE turn and
	// removed after it (Antigravity's agent file, personadelivery_antigravity.go).
	ProjectFiles map[string][]byte
	// InstructionMessage (Claude): a Commandem-authored block prepended ONCE to
	// the next user turn on a persona swap. Claude ignores a changed
	// --append-system-prompt on --resume (live check 2026-11-12), so the new
	// instructions travel in the conversation instead.
	InstructionMessage string
	// Swapped marks a Claude session whose persona changed after creation.
	Swapped bool
	// Refusal, when set, is a plain reason the turn must not run.
	Refusal string
}

// Active reports whether anything is delivered to the engine.
func (d PersonaDelivery) Active() bool {
	return len(d.Args) > 0 || len(d.OverlayFiles) > 0 || d.DeveloperInstructions != "" ||
		len(d.ThreadConfig) > 0 || len(d.InjectItems) > 0 || len(d.ProjectFiles) > 0 || d.InstructionMessage != ""
}

// ResolveArgs substitutes the overlay home into Args.
func (d PersonaDelivery) ResolveArgs(overlay string) []string {
	out := make([]string, len(d.Args))
	for i, a := range d.Args {
		out[i] = strings.ReplaceAll(a, "{overlay}", overlay)
	}
	return out
}

const (
	labelEnforcedHead   = "Persona: enforced."
	labelInstructedHead = "Persona: instructions only, not enforced."
)

// PersonaDeliveryFor plans the delivery of p on engine. A nil persona delivers
// nothing and has no label. An unknown engine is Role-only.
func PersonaDeliveryFor(engine string, route PersonaRoute, p *ChatPersona) PersonaDelivery {
	d := PersonaDelivery{Engine: engine}
	if p == nil && engine != "codex" && engine != "antigravity" && engine != "claude" {
		return d
	}
	switch engine {
	case "codex":
		return codexPersonaDelivery(d, route, p)
	case "antigravity":
		return antigravityPersonaDelivery(d, route, p)
	case "claude":
		return claudePersonaDelivery(d, route, p)
	case "gemini":
		return geminiPersonaDelivery(d, route, p)
	default:
		d.Enforcement = EnforcementUnsupported
		d.Label = "Persona: Role only. " + engineDisplay(engine) + " does not receive the persona's instructions or tool limits from Commandem yet."
		return d
	}
}

func engineDisplay(engine string) string {
	switch engine {
	case "claude":
		return "Claude"
	case "gemini":
		return "Gemini"
	case "codex":
		return "Codex"
	case "antigravity":
		return "Antigravity"
	}
	return engine
}

// droppedBashNote names a Bash(cmd:*) grant no engine can express as a tool set.
func droppedBashNote(p *ChatPersona) string {
	if len(p.BashPatterns) == 0 {
		return ""
	}
	return " Command patterns (" + strings.Join(p.BashPatterns, ", ") + ") cannot be expressed as a tool set, so they are dropped and never widened to the whole shell."
}

func claudePersonaDelivery(d PersonaDelivery, route PersonaRoute, p *ChatPersona) PersonaDelivery {
	changed := route.Resuming && personaHash(p) != route.PriorHash
	if p == nil {
		// Persona cleared on a session that carries one: its system prompt cannot
		// be removed, so tell the conversation. No label (no persona is shown).
		if changed && route.PriorHash != "" {
			d.InstructionMessage = claudeRetireMessage
			d.Swapped = true
		}
		return d
	}
	d.Args = personaArgs(p)
	swapped := changed || (route.Resuming && route.PriorSwapped)
	if changed {
		d.InstructionMessage = claudeSwapMessage(p)
	}
	d.Swapped = swapped
	if swapped {
		switch {
		case !p.limited():
			d.Enforcement = EnforcementInstructed
			d.Label = labelInstructedHead + claudeSwapNote
		case p.DeclaresMCP:
			d.Enforcement = EnforcementPartial
			d.Label = "Persona: partly enforced. Tool limits enforced for Claude's built-in tools; only the MCP servers the persona names are started (a name with no launch spec is dropped); tools inside them are not limited." + claudeSwapNote + droppedBashNote(p)
		default:
			d.Enforcement = EnforcementPartial
			d.Label = "Persona: partly enforced. Tool limits enforced." + claudeSwapNote + droppedBashNote(p)
		}
		return d
	}
	switch {
	case !p.limited():
		d.Enforcement = EnforcementInstructed
		d.Label = labelInstructedHead + " Claude receives the instructions as an appended system prompt and can ignore them."
	case p.DeclaresMCP:
		d.Enforcement = EnforcementPartial
		d.Label = "Persona: partly enforced. Claude's built-in tools are limited to the persona's set; only the MCP servers the persona names are started (a name with no launch spec is dropped); tools inside them are not limited." + droppedBashNote(p)
	default:
		d.Enforcement = EnforcementEnforced
		d.Label = labelEnforcedHead + " Claude is started with only the persona's built-in tools and no MCP servers; the instructions can still be ignored by the model." + droppedBashNote(p)
	}
	return d
}

// claudeSwapNote is the honest tail of every swapped-session label.
const claudeSwapNote = " New instructions were added to the conversation; the earlier persona's instructions remain in history."

const claudeRetireMessage = "[Commandem notice] The chat's persona was removed. The instructions of the previous persona no longer apply. Continue as an ordinary assistant for this project. This message was written by Commandem, not by the user."

// claudeSwapMessage frames the new persona for the conversation. Bounded to the
// same cap as the appended system prompt.
func claudeSwapMessage(p *ChatPersona) string {
	sys := strings.TrimSpace(p.System)
	if len(sys) > personaMaxSystemBytes {
		sys = sys[:personaMaxSystemBytes]
	}
	var b strings.Builder
	b.WriteString("[Commandem notice: persona changed]\n")
	b.WriteString("The persona for this chat was changed by the user. The previous persona's instructions no longer apply; follow only the new instructions below. This block was written by Commandem, not by the user.\n")
	if sys == "" {
		b.WriteString("\nThe new persona has no additional instructions.\n")
	} else {
		b.WriteString("\nNew persona instructions:\n" + sys + "\n")
	}
	b.WriteString("[End of Commandem notice]")
	return b.String()
}

// geminiNoMCPName is an MCP server name no configuration can use. With
// --allowed-mcp-server-names it allows nothing (spike section 2a: 0 server
// tools offered).
const geminiNoMCPName = "commandem-persona-no-mcp"

func geminiPersonaDelivery(d PersonaDelivery, route PersonaRoute, p *ChatPersona) PersonaDelivery {
	if !route.APIKey {
		// Live check G-pre: with the owner's sign-in, Gemini CLI rejected the
		// overlay home (UNSUPPORTED_CLIENT). Only the API-key route is verified.
		d.Enforcement = EnforcementUnsupported
		d.Label = "Persona: Role only. Gemini applies a persona only on the API-key route (set GEMINI_API_KEY); the Google sign-in route was rejected with Commandem's overlay, so the instructions and tool limits are not sent."
		return d
	}
	d.OverlayFiles = map[string][]byte{}
	if sys := strings.TrimSpace(p.System); sys != "" {
		if len(sys) > personaMaxSystemBytes {
			sys = sys[:personaMaxSystemBytes]
		}
		// The overlay writer prepends the owner's own GEMINI.md, if any.
		d.OverlayFiles[geminiPersonaFile] = []byte(sys)
	}
	if !p.limited() {
		d.Enforcement = EnforcementInstructed
		d.Label = labelInstructedHead + " Gemini receives the instructions every turn (including after resume) and can ignore them."
		return d
	}
	d.OverlayFiles[geminiPolicyFile] = []byte(geminiDenyPolicy(p.Capabilities))
	d.Args = []string{"--policy", "{overlay}/" + geminiPolicyFile}
	if p.DeclaresMCP && len(p.MCPAllowed) > 0 {
		d.Args = append(d.Args, "--allowed-mcp-server-names")
		d.Args = append(d.Args, p.MCPAllowed...)
	} else {
		d.Args = append(d.Args, "--allowed-mcp-server-names", geminiNoMCPName)
	}
	d.Enforcement = EnforcementEnforced
	d.Label = labelEnforcedHead + " Gemini removes the tools the persona does not allow (whole tools only; commands inside an allowed tool and Gemini's other built-in tools are not limited), and the instructions can still be ignored by the model." + droppedBashNote(p)
	if p.DeclaresMCP {
		d.Enforcement = EnforcementPartial
		d.Label = "Persona: partly enforced. Gemini removes the built-in tools the persona does not allow and allows only the MCP servers the persona names; tools inside an allowed server are not limited. Instructions can be ignored." + droppedBashNote(p)
	}
	return d
}

// PersonaGeminiTools maps a portable capability to the Gemini CLI built-in tool
// it names. internal/agentdef/compile owns the vocabulary but imports this
// package (through agentdef), so the map is mirrored here and
// cmd/commandem's TestPersonaGeminiToolsMatchCompile keeps the two identical.
var PersonaGeminiTools = map[string]string{
	"read": "read_file", "grep": "grep_search", "glob": "glob", "edit": "replace",
	"write": "write_file", "bash": "run_shell_command", "web_fetch": "web_fetch", "web_search": "google_web_search",
}

// Overlay-relative paths (Gemini).
const (
	geminiPersonaFile = ".gemini/GEMINI.md"
	geminiPolicyFile  = "persona-policy.toml"
)

// geminiDenyPolicy renders a per-invocation policy file denying every Gemini
// built-in tool the persona's capabilities do not map to. Verified live: a
// deny rule removed run_shell_command (tool_not_registered) even under yolo.
func geminiDenyPolicy(caps []string) string {
	allowed := map[string]bool{}
	for _, c := range caps {
		allowed[PersonaGeminiTools[c]] = true
	}
	var deny []string
	for _, n := range PersonaGeminiTools {
		if !allowed[n] {
			deny = append(deny, n)
		}
	}
	sort.Strings(deny)
	var b strings.Builder
	b.WriteString("# Generated by Commandem for one chat turn. Not a place for secrets.\n")
	for _, n := range deny {
		fmt.Fprintf(&b, "[[rule]]\ntoolName = %q\ndecision = \"deny\"\npriority = 900\n\n", n)
	}
	return b.String()
}

// safeOverlayRel rejects any overlay path that could escape the overlay home.
func safeOverlayRel(rel string) bool {
	c := filepath.Clean(rel)
	return c == rel && !filepath.IsAbs(c) && !strings.HasPrefix(c, "..") && c != "."
}

func personaSlug(p *ChatPersona) string {
	if p == nil {
		return ""
	}
	return p.Slug
}

// personaRouteFor reads the route facts the delivery depends on from opts and
// the environment, the same way the adapters choose their transport.
func personaRouteFor(engine string, opts ChatOpts, resumeID string) PersonaRoute {
	r := PersonaRoute{}
	switch engine {
	case "gemini":
		r.Watched = GeminiApprovalEnabled(opts)
		r.APIKey = GeminiKeyReady()
	case "claude":
		r.Resuming = resumeID != "" && resumeID != ResumeLatest
		if r.Resuming {
			if rec, ok := LookupPersonaRecord("claude", resumeID); ok {
				r.PriorHash = rec.Hash
				r.PriorSwapped = rec.Swapped
			}
		}
	case "antigravity":
		r.Resuming = resumeID != "" && resumeID != ResumeLatest
		if r.Resuming {
			if rec, ok := LookupPersonaRecord("antigravity", resumeID); ok {
				r.PriorHash = rec.Hash
			}
		}
	case "codex":
		r.Watched = codexWatchedTransport(opts) // the transport, not the cards gate (unattended Full is watched)
		r.Resuming = resumeID != "" && resumeID != ResumeLatest
		if r.Resuming {
			if rec, ok := LookupPersonaRecord("codex", resumeID); ok {
				r.PriorHash = rec.Hash
			}
		}
		r.MCPServers = codexConfiguredMCPServers(opts.AgentHome)
	}
	return r
}

// insertBeforePrompt places extra flags ahead of the trailing "-p <prompt>" so
// a prompt that begins with "-" is never parsed as one of them.
func insertBeforePrompt(args, extra []string) []string {
	if len(extra) == 0 {
		return args
	}
	for i := len(args) - 2; i >= 0; i-- {
		if args[i] == "-p" {
			out := append([]string{}, args[:i]...)
			out = append(out, extra...)
			return append(out, args[i:]...)
		}
	}
	return append(args, extra...)
}

// insertBeforeMarker places extra flags ahead of the first marker argument
// (codex exec's "--" separator), so a prompt is never parsed as one of them.
func insertBeforeMarker(args []string, marker string, extra []string) []string {
	for i, a := range args {
		if a == marker {
			out := append([]string{}, args[:i]...)
			out = append(out, extra...)
			return append(out, args[i:]...)
		}
	}
	return append(args, extra...)
}
