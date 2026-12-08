// Package agentspec declares passive coding-agent metadata. Its model lists
// describe existing selector defaults and discovery routes, not authenticated
// availability, version-qualified capabilities, or authorization to run tools.
package agentspec

// ApprovalChannel is vocabulary for future declarations. Defining these values
// does not assign an approval capability to any agent or transport.
type ApprovalChannel string

const (
	ApprovalHook      ApprovalChannel = "hook"
	ApprovalACP       ApprovalChannel = "acp"
	ApprovalAppServer ApprovalChannel = "app-server"
	ApprovalNone      ApprovalChannel = "none"
)

// ModelOption is a fallback selector choice, not a model entitlement.
type ModelOption struct {
	ID    string
	Label string
}

// ModelCatalog describes existing model-selection metadata. DiscoverCmd is
// Commandem argv, excluding the executable; an empty slice means no declared
// discovery route. EffortLevels excludes the caller's universal default
// sentinel. Neither static choices nor effort names certify vendor availability.
type ModelCatalog struct {
	Static       []ModelOption
	DiscoverCmd  []string
	EffortLevels []string
}

// SessionNotices is contextual session-start explanation copy. The caller
// chooses text from its existing runtime predicates; text does not arm hooks,
// confer authorization, or certify a provider's installed capabilities.
// Scalar values are independently copied with Spec and stay outside public JSON.
type SessionNotices struct {
	NativePermissions string
	HookDelegated     string
	NativeFullAccess  string
	PlanGated         string
	// FullAutoPreview is the Full mode disclosure when the sandbox and
	// Commandem approval gate both hold (a Preview).
	FullAutoPreview string
}

// Spec is a built-in agent's passive model and explanation declaration.
// Custom API and ACP
// profiles remain owned by their existing dynamic registries. Runtime routing
// and version-qualified evidence are intentionally not part of this projection.
type Spec struct {
	Name  string
	Label string
	// Summary is one plain sentence telling an owner what this agent is and
	// how it signs in. Display copy only; see Summary(id).
	Summary        string `json:"-"`
	Models         ModelCatalog
	SessionNotices SessionNotices `json:"-"`
}

// The order is stable presentation metadata, not a dispatch precedence rule.
// Claude's fallback aliases/efforts and the other effort vocabularies are
// transcribed from cmd/commandem/web_chat.go. Discovery routes are the existing
// cmdModelAgent branches in cmd/commandem/model.go. Provider-specific discovery
// and account selection remain in those adapters; no discovery runs here.
var builtins = []Spec{
	{
		Name: "claude", Label: "Claude",
		Models: ModelCatalog{
			Static: []ModelOption{
				{ID: "sonnet", Label: "sonnet"},
				{ID: "opus", Label: "opus"},
				{ID: "haiku", Label: "haiku"},
				// Exact pins, declaration version 2026-11-03. Each ID was
				// read from Claude Code 2.1.317's own model catalog cache
				// (cache/model-catalog/*-cc.json); none is guessed. The
				// aliases above are what `claude --model` documents
				// ('fable', 'opus', 'sonnet'; haiku is also a catalog alias).
				// Live resolution: `commandem model --agent claude --json`.
				{ID: "claude-fable-5-1", Label: "Fable 5.1"},
				{ID: "claude-opus-5-5", Label: "Opus 5.5"},
				{ID: "claude-sonnet-5-5", Label: "Sonnet 5.5"},
				{ID: "claude-haiku-5-5", Label: "Haiku 5.5"},
				{ID: "claude-sonnet-5", Label: "Sonnet 5"},
				{ID: "claude-haiku-4-5-20251001", Label: "Haiku 4.5"},
			},
			// Claude Code has no `models` subcommand; its own catalog cache is
			// the one real list, read by the Go-owned `model --agent claude`.
			DiscoverCmd: []string{"model", "--agent", "claude", "--json"},
			// `claude --help` (2.1.317): --effort (low, medium, high, xhigh, max).
			// `ultra` is NOT accepted, so it is deliberately absent.
			EffortLevels: []string{"low", "medium", "high", "xhigh", "max"},
		},
	},
	{
		Name: "codex", Label: "Codex",
		Models: ModelCatalog{
			DiscoverCmd:  []string{"model", "--agent", "codex", "--json"},
			EffortLevels: []string{"minimal", "low", "medium", "high", "xhigh", "max", "ultra"},
		},
	},
	{
		Name: "gemini", Label: "Gemini",
		// The Gemini CLI reports the models available to the signed-in account
		// in its ACP session/new response; `model --agent gemini` reads exactly
		// that (read-only, no prompt). No static list and no effort control.
		Models: ModelCatalog{DiscoverCmd: []string{"model", "--agent", "gemini", "--json"}},
	},
	{
		Name: "antigravity", Label: "Antigravity",
		Models: ModelCatalog{
			DiscoverCmd:  []string{"model", "--agent", "antigravity", "--json"},
			EffortLevels: []string{"low", "medium", "high"},
		},
		SessionNotices: SessionNotices{
			NativePermissions: "Antigravity uses native permissions with the terminal sandbox enabled; Commandem approval cards are unavailable.",
			HookDelegated:     "Antigravity approvals are handled by Commandem via .agents/hooks.json (best effort by name, not an OS boundary).",
			PlanGated:         "Antigravity Plan is read-only via Commandem's PreToolUse gate with the terminal sandbox enabled.",
			NativeFullAccess:  "Antigravity native bypass mode auto-approves all tools and disables the terminal sandbox; approval cards are unavailable.",
			FullAutoPreview:   "Antigravity Custom auto (Preview): OS sandbox on, Commandem approval gate on, guardrail floor enforced.",
		},
	},
	{Name: "goose", Label: "Goose"},
	{
		Name: "local", Label: "Local",
		Models: ModelCatalog{DiscoverCmd: []string{"model", "--agent", "local", "--json"}},
	},
	{
		// EXPERIMENTAL (Mission m-0dbd288f, docs/design-agent-portability.md):
		// native-agent routing only -- "Grok Build" is the coding-agent
		// executable this binds, distinct from any future model-only
		// "Grok Code Fast" API profile (which would be a separate
		// "api:<name>" provider entry, never this bare id). No static model
		// catalog: the models are whatever the installed CLI reports
		// (`grok models`, read-only; unknown when it cannot say), never a
		// static list. No effort levels: Grok exposes none Commandem has seen.
		Name: "grok", Label: "Grok Build (experimental)",
		Models: ModelCatalog{DiscoverCmd: []string{"model", "--agent", "grok", "--json"}},
		SessionNotices: SessionNotices{
			NativePermissions: "Grok Build is an EXPERIMENTAL Commandem binding. It only runs with a live human watching: every tool call Grok does not classify as read-only is gated by a real ACP session/request_permission round trip, with no plan mode and no effort override (an admission refusal, not a silent fallback). The model is one Grok reports for your account. One Grok conversation carries across turns and resumes after a restart when Grok advertises session load. Commandem requests Grok's native workspace sandbox. The spawn notice names the requested profile and its additional scope. A live round trip against a real, signed-in Grok session has not yet been separately verified; treat behavior claims as unverified until that canary runs.",
		},
	},
	{
		// EXPERIMENTAL: Meta Muse over its MSP `serve` transport,
		// docs/design-muse-adapter.md. No model/effort catalog: discovery needs
		// a signed-in session and is unverified.
		Name: "muse", Label: "Meta Muse (experimental)",
		SessionNotices: SessionNotices{
			NativePermissions: "Meta Muse is an EXPERIMENTAL Commandem binding (not yet verified against a signed-in model session). Default mode asks you before any command, file write or other tool call Muse does not already allow; Muse's own sandbox stays on. Plan mode is read-only, enforced by Commandem (every non-read request is denied) and by Muse's write and shell switches. Muse's own saved rules or LLM approval judge may settle a request before Commandem sees it; Commandem says so when it notices. No bypass, resume of foreign projects, named accounts, effort override or unattended use.",
		},
	},
}

// Registry returns independent declarations in stable order. All model slices
// are non-nil, including absent routes, so an empty declaration stays explicit.
func Registry() []Spec {
	result := make([]Spec, len(builtins))
	for i, spec := range builtins {
		result[i] = clone(spec)
	}
	return result
}

// summaries is the one-line description shown under an agent in pickers.
// It is display copy, kept beside the labels so every surface reads the same
// words. Keys cover the built-in chat agents plus the open-only terminal CLIs
// (copilot, aider) that internal/agentcli can launch but chat cannot drive.
var summaries = map[string]string{
	"claude":      "Anthropic's terminal agent (claude). Claude account or API key.",
	"codex":       "OpenAI's terminal agent (codex). ChatGPT account or API key.",
	"gemini":      "Google's terminal agent (gemini). API key or Google account.",
	"antigravity": "Google's agent app (agy). Its own sign-in.",
	"copilot":     "GitHub's terminal agent (copilot). GitHub account.",
	"aider":       "Open-source terminal pair programmer (aider). Bring your own model API key.",
	"goose":       "Block's open-source terminal agent (goose). Bring your own model provider.",
	"local":       "A model on your own machine, such as ollama or LM Studio. No sign-in.",
	"grok":        "xAI's terminal agent (grok), experimental. Its own sign-in.",
	"muse":        "Meta's terminal agent (muse), experimental. Its own sign-in.",
}

// Summary returns the one-line description for a built-in agent id, or "" for
// an unknown or dynamic (api:, acp:) profile.
func Summary(id string) string { return summaries[id] }

// Lookup returns an independent declaration for an exact built-in routing ID.
// It neither normalizes identities nor resolves custom profiles.
func Lookup(name string) (Spec, bool) {
	for _, spec := range builtins {
		if spec.Name == name {
			return clone(spec), true
		}
	}
	return Spec{}, false
}

func clone(spec Spec) Spec {
	spec.Summary = Summary(spec.Name)
	spec.Models.Static = append([]ModelOption{}, spec.Models.Static...)
	spec.Models.DiscoverCmd = append([]string{}, spec.Models.DiscoverCmd...)
	spec.Models.EffortLevels = append([]string{}, spec.Models.EffortLevels...)
	return spec
}
