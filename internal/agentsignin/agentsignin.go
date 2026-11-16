// Package agentsignin is the FULL-ROSTER sign-in/account-check audit (owner
// request 2026-10-30: "do we not have sign-in support and verification
// processes for all supported agents?"). It is deliberately a different,
// WIDER scope than internal/providerparity's SignIn/AccountCheck surfaces:
// providerparity models the four CHAT/history providers (claude, codex,
// gemini, local); this package covers every agent commandem can DISPATCH to
// interactively (internal/agentcli's registry), plus the two agents that
// sit outside that registry (antigravity, local) and the open-ended
// declared-custom-CLI category ("acp:<name>").
//
// Each claim is a measured, honest statement about the VENDOR CLI's own
// surface, verified against the installed binary where one is present on
// this machine (never a network call, never a real sign-in) -- a Level of
// Unavailable means commandem has not wired a flow, not that none could
// exist; Degraded means a flow exists but is weaker than a real logged-in
// boolean (e.g. config-presence only); Supported means commandem drives the
// vendor's own interactive login and/or reports a real non-secret status.
package agentsignin

import "strings"

type Level string

const (
	Supported   Level = "supported"
	Degraded    Level = "degraded"
	Unavailable Level = "unavailable"
)

// Claim is one agent's sign-in/account-check posture. Detail explains the
// mechanism (or its absence) in the same honest-disclosure style
// providerparity.Support uses; it is never empty.
type Claim struct {
	SignIn             Level
	SignInDetail       string
	AccountCheck       Level
	AccountCheckDetail string
}

// claims is the audited table. Every entry was checked against this
// machine's installed binary (`--help`, and a passive config/credential
// path read where documented) on 2026-10-30, except where noted "not
// installed" below -- those three are the vendor's OWN documented behavior,
// unverified firsthand.
var claims = map[string]Claim{
	"claude": {
		SignIn: Supported, SignInDetail: "`claude auth login` (interactive OAuth/console); wired via model --agent claude --sign-in.",
		AccountCheck: Supported, AccountCheckDetail: "`claude auth status --json` parses into a logged-in/billing-kind projection with no raw credentials.",
	},
	"codex": {
		SignIn: Supported, SignInDetail: "`codex login` (interactive ChatGPT/API-key); wired via model --agent codex --sign-in.",
		AccountCheck: Supported, AccountCheckDetail: "`codex login status` is a single fixed-format line, parsed without exposing the key.",
	},
	"gemini": {
		SignIn: Supported, SignInDetail: "Launching the gemini CLI interactively runs its own first-use OAuth/API-key flow; wired via model --agent gemini --sign-in.",
		AccountCheck: Degraded, AccountCheckDetail: "Gemini CLI exposes no noninteractive status command; commandem reads only local profile settings (selectedAuthType / security.auth.selectedType), so sign-in itself stays unverified.",
	},
	"antigravity": {
		SignIn: Supported, SignInDetail: "Launching the antigravity CLI opens its own Google sign-in/consent flow in Terminal; wired via model --agent antigravity --sign-in, and per named profile via account --agent antigravity login <name> (profile HOME replaced; sign-in separation unverified).",
		AccountCheck: Degraded, AccountCheckDetail: "No dedicated status command: `model --agent antigravity` (its model-catalog fetch) doubles as an implicit connectivity probe -- a nonzero exit is the only signal, with no explicit logged-in boolean.",
	},
	"grok": {
		SignIn: Supported, SignInDetail: "EXPERIMENTAL: `grok login` (browser OAuth or --device-auth); wired via model --agent grok --sign-in (verified against installed grok 1.0.62 --help).",
		AccountCheck: Degraded, AccountCheckDetail: "EXPERIMENTAL: grok has no status/whoami command (verified against 1.0.62 --help, `doctor --json`, `inspect --json` -- none reports a logged-in field), so commandem reports only the documented credential cache's (<GROK_HOME>/auth.json) existence and mtime, never its content.",
	},
	"muse": {
		SignIn: Supported, SignInDetail: "EXPERIMENTAL: `muse login` (approve a code in the browser; META_API_KEY takes priority over it); wired via model --agent muse --sign-in. Verified against installed muse 1.4.15 --help; the login itself has not been completed by Commandem.",
		AccountCheck: Degraded, AccountCheckDetail: "EXPERIMENTAL: `muse usage --json` runs no model turn. Signed out it exits 1 with \"not logged in\" (verified); signed in, exit 0 with a JSON object is read as signed in, body discarded (output shape unverified). Anything else is unknown.",
	},
	"copilot": {
		SignIn: Unavailable, SignInDetail: "Not installed on this machine; unverified firsthand. GitHub Copilot CLI documents its own `gh auth login`-style flow, but commandem wires no sign-in for it yet.",
		AccountCheck: Unavailable, AccountCheckDetail: "Not installed on this machine; unverified firsthand. Commandem wires no status check for it.",
	},
	"aider": {
		SignIn: Unavailable, SignInDetail: "Not installed on this machine; unverified firsthand. Aider documents provider API keys via env vars/flags/config file rather than a single vendor OAuth login, so there is no one \"sign-in\" command to wire.",
		AccountCheck: Unavailable, AccountCheckDetail: "Not installed on this machine; unverified firsthand. No single account identity exists to check (it depends on whichever provider key is configured).",
	},
	"goose": {
		SignIn: Unavailable, SignInDetail: "Installed (1.51.0) and verified via --help: `goose configure` is an interactive MULTI-PROVIDER key/endpoint wizard (any backend, including a free local ollama server with no credential at all), not a single vendor login. Commandem wires no flow for it: there is no one identity a --sign-in button would establish.",
		AccountCheck: Unavailable, AccountCheckDetail: "`goose info --check` exists (\"Test provider connection and show status\") but actually calls the CONFIGURED provider, which can be a paid backend -- running it to build a status check would risk real spend, so it is deliberately not wired.",
	},
	"local": {
		SignIn: Unavailable, SignInDetail: "The local chat provider is a chosen OpenAI-compatible server URL (ollama/LM Studio/vLLM/llama.cpp); it has no account or login of its own.",
		AccountCheck: Unavailable, AccountCheckDetail: "No account to check; the local server has no identity.",
	},
	"acp": {
		SignIn: Unavailable, SignInDetail: "A declared custom ACP CLI (`commandem acp add`, routed as acp:<name>) is an arbitrary user binary commandem has no vendor-specific knowledge of; its own credential flow, if any, is the user's to run directly.",
		AccountCheck: Unavailable, AccountCheckDetail: "Same reason: no vendor-specific status signal exists for an arbitrary declared CLI.",
	},
}

// KnownAgents returns every key this audit has an explicit claim for
// (sorted would be nicer for display, but callers needing a stable key list
// use this as a set-membership source, not a rendered order).
func KnownAgents() []string {
	out := make([]string, 0, len(claims))
	for k := range claims {
		out = append(out, k)
	}
	return out
}

// For resolves an agent's claim. A declared custom ACP profile ("acp:<name>"
// in the same routing form commandem's agentcli.Lookup and `chat --agent
// acp:<name>` already use) normalizes to the single "acp" category claim --
// commandem has no per-profile vendor knowledge to differentiate one
// declared CLI from another.
func For(agent string) (Claim, bool) {
	key := strings.ToLower(strings.TrimSpace(agent))
	if strings.HasPrefix(key, "acp:") {
		key = "acp"
	}
	c, ok := claims[key]
	return c, ok
}
