// Package llm is commandem's multi-provider model abstraction for the AI
// features (eval, eval-codebase, review). It can drive claude (via the
// claude CLI), gemini (gemini CLI, with an HTTP-API fallback), and openai
// (codex CLI, with an HTTP-API fallback). Providers are shelled CLIs +
// stdlib http fallbacks -- no provider SDKs -- consistent with the project's
// dependency discipline.
//
// This was extracted from package main (cmd/commandem/llm.go): a self-
// contained provider abstraction consumed by several verb files, it is
// domain logic that belongs in internal/, matching internal/agents and
// internal/autopilot. The verb files keep flags + printing.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/strutil"
)

// cliQueryTimeout bounds a CLI-provider subprocess (claude/gemini/codex). The
// Provider interface carries no context, so without this a wedged CLI (network
// stall, auth prompt, stuck model) hangs the caller forever -- `eval` fans
// these out and wg.Waits, the web handler invokes them. The HTTP-API providers
// already set an http.Client timeout; this gives the CLI legs the same ceiling.
const cliQueryTimeout = defaultCLIQueryTimeout

// Provider is an AI model backend. It is an INTERFACE (not a struct +
// switch) so verbs depend on the capability, and so a test can inject a fake
// provider to exercise the eval/review/--execute paths without shelling a
// real CLI or spending tokens. The concrete impls below are the built-ins.
type Provider interface {
	// Name is the provider id ("claude", "gemini", "openai").
	Name() string
	// Available reports whether the provider's CLI/credentials are configured.
	Available() bool
	// CostPerMillionTokens is the approximate USD cost per 1M input tokens.
	CostPerMillionTokens() float64
	// Query sends a prompt and returns the response text.
	Query(prompt string, maxTokens int) (string, error)
}

// QueryOptions configures one explicit model seat. Audit panels use this
// instead of relying on each vendor CLI's ambient defaults, so the resulting
// comparison and its persisted record are reproducible.
type QueryOptions struct {
	Model      string
	Effort     string
	Thinking   string
	Project    string
	WorkingDir string
	Account    string
	agentHome  string
}

// guardedProvider makes privacy preflight part of the Provider contract,
// including direct HTTP providers. Resolve never returns an unguarded cloud
// provider, so a new analysis verb cannot accidentally bypass the launch seam.
type guardedProvider struct {
	base Provider
	opts QueryOptions
}

func (p guardedProvider) Name() string                  { return p.base.Name() }
func (p guardedProvider) Available() bool               { return p.base.Available() }
func (p guardedProvider) CostPerMillionTokens() float64 { return p.base.CostPerMillionTokens() }
func (p guardedProvider) privacyCheck(prompt string) error {
	_, err := privacygate.Check(privacygate.Request{
		Project: p.opts.Project, WorkingDir: p.opts.WorkingDir,
		Provider: p.base.Name(), Account: p.opts.Account, Prompt: prompt,
		Unattended: true, TriggerKind: privacygate.TriggerLLMQuery, OpaqueWorkspace: p.base.Name() != "local" && p.base.Name() != "apple",
	})
	return err
}

func (p guardedProvider) Query(prompt string, maxTokens int) (string, error) {
	if err := p.privacyCheck(prompt); err != nil {
		return "", err
	}
	return p.base.Query(prompt, maxTokens)
}

// WithPrivacyContext binds a resolved provider to the target project. The
// provider remains guarded when opts are empty; this method improves policy
// attribution for verbs invoked outside the project's working directory.
func WithPrivacyContext(provider Provider, opts QueryOptions) Provider {
	if existing, ok := provider.(guardedProvider); ok {
		existing.opts.Project = opts.Project
		existing.opts.WorkingDir = opts.WorkingDir
		if opts.Account != "" {
			existing.opts.Account = opts.Account
		}
		return existing
	}
	return guardedProvider{base: provider, opts: opts}
}

type configuredProvider struct {
	base  Provider
	agent string
	opts  QueryOptions
}

func (p configuredProvider) Name() string { return p.base.Name() }
func (p configuredProvider) Available() bool {
	// The HTTP fallback can honor an explicit OpenAI model, but this package's
	// Chat Completions transport has no reasoning controls. Do not advertise a
	// configured Codex seat as ready unless the CLI that enforces them exists.
	if p.agent == "openai" && (p.opts.Effort != "" || p.opts.Thinking != "") && codexCLIPath() == "" {
		return false
	}
	return p.base.Available()
}
func (p configuredProvider) CostPerMillionTokens() float64 { return p.base.CostPerMillionTokens() }
func (p configuredProvider) Query(prompt string, maxTokens int) (string, error) {
	switch p.agent {
	case "claude":
		return queryClaudeConfigured(prompt, maxTokens, p.opts)
	case "openai":
		return queryOpenAIConfigured(prompt, maxTokens, p.opts)
	case "gemini":
		return queryGeminiConfigured(prompt, maxTokens, p.opts)
	case "local":
		if selected, ok := p.base.(profileProvider); ok {
			if p.opts.Model != "" {
				selected.profile.DefaultModel = p.opts.Model
			}
			return selected.Query(prompt, maxTokens)
		}
		if localBaseURL() == "" {
			return "", errors.New("COMMANDEM_LOCAL_LLM_URL not set (e.g. http://localhost:11434/v1)")
		}
		model := p.opts.Model
		if model == "" {
			model = localModel()
		}
		return queryOpenAICompatible(localBaseURL()+"/chat/completions",
			os.Getenv("COMMANDEM_LOCAL_LLM_KEY"), model, prompt, maxTokens)
	case "antigravity":
		return queryAntigravity(prompt, p.opts)
	default: // apple has no configurable model surface.
		return p.base.Query(prompt, maxTokens)
	}
}

// ResolveConfigured resolves an agent family plus its explicit seat options.
// Unsupported combinations fail before any tokens are spent; options are
// never accepted and then silently ignored.
func ResolveConfigured(agent string, opts QueryOptions) (Provider, error) {
	agent = strings.TrimSpace(agent)
	if profileName, ok := provider.AgentProfileName(agent); ok {
		opts.Model = trimDefault(opts.Model, false)
		opts.Effort = trimDefault(opts.Effort, true)
		opts.Thinking = trimDefault(opts.Thinking, true)
		if opts.Effort != "" || opts.Thinking != "" || opts.Account != "" {
			return nil, fmt.Errorf("API profile agents select identity in api:<profile>; account, effort, and thinking overrides are unsupported")
		}
		base, err := resolveProfile(profileName)
		if err != nil {
			return nil, err
		}
		if selected, ok := base.(profileProvider); ok && opts.Model != "" {
			selected.profile.DefaultModel = opts.Model
			base = selected
		}
		opts.Account = profileName
		return guardedProvider{base: base, opts: opts}, nil
	}
	agent = strings.ToLower(agent)
	if agent == "codex" {
		agent = "openai"
	}
	accountAgent := agent
	if accountAgent == "openai" {
		accountAgent = "codex"
	}
	if agentaccount.Supports(accountAgent) {
		profile, err := agentaccount.Resolve(accountAgent, opts.Account)
		if err != nil {
			return nil, err
		}
		opts.Account = profile.Name
		opts.agentHome = profile.RuntimeHome(accountAgent)
	}
	opts.Model = trimDefault(opts.Model, false)
	opts.Effort = trimDefault(opts.Effort, true)
	opts.Thinking = trimDefault(opts.Thinking, true)
	if err := validateQueryOptions(agent, opts); err != nil {
		return nil, err
	}
	if agent == "antigravity" {
		return guardedProvider{base: configuredProvider{base: antigravityProvider{}, agent: agent, opts: opts}, opts: opts}, nil
	}
	// Resolve explicit profiles before the ambient local endpoint so availability
	// and cost describe the same backend that will receive the query.
	if agent == "local" && strings.HasPrefix(opts.Model, "profile:") {
		base, err := rawResolve(opts.Model)
		if err != nil {
			return nil, err
		}
		return guardedProvider{base: base, opts: opts}, nil
	}
	base, err := rawResolve(agent)
	if err != nil {
		return nil, err
	}
	if selected, ok := base.(profileProvider); ok && opts.Model != "" {
		selected.profile.DefaultModel = opts.Model
		base = selected
	}
	// Preserve Claude's price estimate for a selected tier.
	if agent == "claude" && opts.Model != "" {
		base = claudeProvider{model: opts.Model}
	}
	return guardedProvider{base: configuredProvider{base: base, agent: agent, opts: opts}, opts: opts}, nil
}

func trimDefault(s string, lower bool) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "default") {
		return ""
	}
	if lower {
		s = strings.ToLower(s)
	}
	return s
}

func validateQueryOptions(agent string, opts QueryOptions) error {
	effortIn := func(values ...string) bool {
		if opts.Effort == "" {
			return true
		}
		for _, value := range values {
			if opts.Effort == value {
				return true
			}
		}
		return false
	}
	thinkingIn := func(values ...string) bool {
		if opts.Thinking == "" {
			return true
		}
		for _, value := range values {
			if opts.Thinking == value {
				return true
			}
		}
		return false
	}
	switch agent {
	case "claude":
		if !effortIn("low", "medium", "high", "xhigh", "max") {
			return fmt.Errorf("Claude effort %q is unsupported (valid: low, medium, high, xhigh, max)", opts.Effort)
		}
		if !thinkingIn("on", "off") {
			return fmt.Errorf("Claude thinking %q is unsupported (valid: on, off)", opts.Thinking)
		}
	case "openai":
		if !effortIn("minimal", "low", "medium", "high", "xhigh", "max", "ultra") {
			return fmt.Errorf("Codex effort %q is unsupported", opts.Effort)
		}
		if !thinkingIn("on", "off", "auto", "concise", "detailed") {
			return fmt.Errorf("Codex thinking %q is unsupported (valid: on, off, auto, concise, detailed)", opts.Thinking)
		}
	case "antigravity":
		if !effortIn("low", "medium", "high") {
			return fmt.Errorf("Antigravity effort %q is unsupported (valid: low, medium, high)", opts.Effort)
		}
		if opts.Thinking != "" {
			return fmt.Errorf("Antigravity CLI does not expose an explicit thinking switch")
		}
	case "gemini":
		if opts.Effort != "" || opts.Thinking != "" {
			return fmt.Errorf("Gemini CLI/API does not expose portable effort or thinking controls; select a model instead")
		}
	case "local":
		if opts.Effort != "" || opts.Thinking != "" {
			return fmt.Errorf("generic local OpenAI-compatible servers do not expose portable effort or thinking controls")
		}
	case "apple":
		if opts.Model != "" || opts.Effort != "" || opts.Thinking != "" {
			return fmt.Errorf("Apple on-device judge has no selectable model, effort, or thinking controls")
		}
	default:
		return fmt.Errorf("unsupported audit agent %q", agent)
	}
	return nil
}

type antigravityProvider struct{}

func (antigravityProvider) Name() string                  { return "antigravity" }
func (antigravityProvider) Available() bool               { return antigravitybin.Path() != "" }
func (antigravityProvider) CostPerMillionTokens() float64 { return 0 }
func (antigravityProvider) Query(prompt string, maxTokens int) (string, error) {
	_ = maxTokens
	return queryAntigravity(prompt, QueryOptions{})
}

// Resolve parses a --model flag value into a Provider. Valid values:
// "" / "claude" (default), "gemini", "openai", "local", and "auto" (route to
// the best AVAILABLE provider via Route -- see model routing below).
func Resolve(model string) (Provider, error) {
	if strings.EqualFold(strings.TrimSpace(model), "auto") {
		p, _, err := Route(RoutePref{})
		return p, err
	}
	base, err := rawResolve(model)
	if err != nil {
		return nil, err
	}
	return guardedProvider{base: base}, nil
}

func rawResolve(model string) (Provider, error) {
	if strings.HasPrefix(model, "profile:") {
		return resolveProfile(strings.TrimPrefix(model, "profile:"))
	}
	switch strings.ToLower(model) {
	case "", "claude":
		return claudeProvider{}, nil
	case "haiku", "sonnet", "opus", "fable":
		return claudeProvider{model: strings.ToLower(model)}, nil
	case "gemini":
		return geminiProvider{}, nil
	case "openai":
		return openaiProvider{}, nil
	case "local":
		if name := profileEnv(); name != "" {
			return resolveProfile(name)
		}
		return localProvider{}, nil
	case "apple":
		return appleProvider{}, nil
	case "antigravity":
		return antigravityProvider{}, nil
	default:
		return nil, fmt.Errorf("unsupported model: %q (valid: claude, gemini, openai, antigravity, local, apple, auto)", model)
	}
}

// RoutePref expresses what a routed task needs. Quality "high" prefers the
// strongest coding model; "low" prefers the cheapest. Local forces a local
// provider (no cloud egress). MaxCost (USD per 1M input tokens; 0 = no cap)
// filters out anything pricier.
type RoutePref struct {
	Prefer  string  // explicit role provider; unavailable bindings fail closed
	Quality string  // "high" | "low" | "" (default high)
	Local   bool    // require a local provider
	MaxCost float64 // USD per 1M input tokens; 0 = unlimited
}

// resolveForRoute is the Resolve indirection Route uses so a test can inject
// fake providers with controlled availability/cost. Set in init() to Resolve
// (a direct `= Resolve` initializer would be a static cycle: Resolve -> Route
// -> resolveForRoute).
var resolveForRoute func(string) (Provider, error)

func init() { resolveForRoute = Resolve }

// Route is commandem's model router: it picks the best AVAILABLE provider for a
// task by a fixed policy and returns it with a one-line reason. `--model auto`
// resolves through here, so every eval/review/analysis verb can let commandem
// choose; `commandem route` exposes the same decision for inspection. It never
// spends tokens -- it reads only each provider's Available() and cost.
//
// Policy (first available wins, after the Local + MaxCost filters):
//   - Local: only the local provider qualifies.
//   - high quality:  claude > openai > gemini > local > apple (best coding first).
//   - medium:        local > gemini > apple > openai > claude (balanced).
//   - low/cost:      apple > local > gemini > openai > claude (cheapest first).
//
// Complexity-aware callers set Quality from EstimateComplexity (trivial/simple
// -> low, moderate -> medium, hard -> high). If the operator's local server is
// capable enough for the band (EffectiveLocalTier, auto-detected from the model
// name or COMMANDEM_LOCAL_LLM_TIER), local is promoted to the front.
func Route(pref RoutePref) (Provider, string, error) {
	avail := func(name string) Provider {
		p, err := resolveForRoute(name)
		if err != nil || !p.Available() {
			return nil
		}
		if pref.MaxCost > 0 && p.CostPerMillionTokens() > pref.MaxCost {
			return nil
		}
		return p
	}

	if pref.Prefer != "" {
		name := strings.ToLower(strings.TrimSpace(pref.Prefer))
		if name == "codex" {
			name = "openai"
		}
		if pref.Local && name != "local" && name != "apple" {
			return nil, "", fmt.Errorf("preferred provider %s conflicts with local requirement", name)
		}
		if p := avail(name); p != nil {
			return p, "preferred: " + name, nil
		}
		return nil, "", fmt.Errorf("preferred provider %s unavailable within constraints", name)
	}
	if pref.Local {
		if p := avail("local"); p != nil {
			return p, "local required: no cloud egress", nil
		}
		return nil, "", fmt.Errorf("local provider required but not configured (set COMMANDEM_LOCAL_LLM_URL + COMMANDEM_LOCAL_LLM_MODEL)")
	}

	var order []string
	var why string
	switch {
	case strings.EqualFold(pref.Quality, "low"):
		// Cost-first: on-device (free, private) before local server before the
		// cloud CLIs. `apple` is the zero-config on-device path (no ollama).
		order = []string{"apple", "local", "gemini", "openai", "claude"}
		why = "cost-first"
	case strings.EqualFold(pref.Quality, "medium"):
		// Balanced: a capable local server, then a cheap cloud model, before the
		// small on-device model and the pricier clouds. Moderate tasks don't
		// need Opus but want more than a 4K-window on-device model.
		order = []string{"local", "gemini", "apple", "openai", "claude"}
		why = "balanced"
	default:
		// Quality-first: strongest coding model first; the small on-device
		// model is a last resort, only if nothing better is available.
		order = []string{"claude", "openai", "gemini", "local", "apple"}
		why = "quality-first"
	}
	// Lean on local: if the operator's local model is capable enough for this
	// band (auto-detected from its name, or COMMANDEM_LOCAL_LLM_TIER), prefer it.
	if localLeanCovers(pref.Quality) {
		order = promoteLocal(order)
		why += " (local-preferred)"
	}
	for _, name := range order {
		if p := avail(name); p != nil {
			return p, fmt.Sprintf("%s: %s ($%.2f/1M)", why, name, p.CostPerMillionTokens()), nil
		}
	}
	return nil, "", fmt.Errorf("no provider available within constraints (run `commandem eval --check`)")
}

// Models lists the provider ids Resolve understands, in a stable order. Used
// by the switch-safety self-check (SelfCheck) so every backend is exercised.
func Models() []string {
	return []string{"claude", "gemini", "openai", "antigravity", "local", "apple"}
}

// claudeProvider drives the `claude` CLI. An empty model uses the CLI default;
// "haiku"/"sonnet"/"opus" pass `--model <m>` so cheap tiers are reachable (a
// short tap-reply doesn't need Opus -- owner). Cost reflects the tier so the
// router can prefer the cheap one.
type claudeProvider struct{ model string }

func (claudeProvider) Name() string    { return "claude" }
func (claudeProvider) Available() bool { return claudebin.Path() != "" }
func (p claudeProvider) CostPerMillionTokens() float64 {
	model := strings.ToLower(p.model)
	// Retain the existing approximate family estimate when audit defaults
	// pin a version. The canonical pin table also owns this identity mapping;
	// these legacy estimates are not a live billing-price discovery.
	for family, pinned := range defaultClaudeAuditModels {
		if model == pinned {
			model = family
			break
		}
	}
	switch model {
	case "haiku":
		return 0.8
	case "opus", "fable": // fable priced as the top tier: a router heuristic, not billing
		return 15.0
	default: // sonnet / default
		return 3.0
	}
}
func (p claudeProvider) Query(prompt string, maxTokens int) (string, error) {
	return queryClaude(prompt, maxTokens, p.model)
}

type geminiProvider struct{}

func (geminiProvider) Name() string { return "gemini" }

// Automatic routing requires an API key so an unverified local CLI login
// cannot draw background work. Explicit Gemini requests also support cached
// CLI authentication, validated by Gemini itself.
func (geminiProvider) Available() bool {
	return os.Getenv("GEMINI_API_KEY") != "" ||
		os.Getenv("GOOGLE_AI_STUDIO_API_KEY") != "" ||
		os.Getenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY") != ""
}
func (geminiProvider) CostPerMillionTokens() float64 { return 0.10 } // Flash pricing
func (geminiProvider) Query(prompt string, maxTokens int) (string, error) {
	return queryGemini(prompt, maxTokens)
}

type openaiProvider struct{}

func (openaiProvider) Name() string { return "openai" }
func (openaiProvider) Available() bool {
	return codexCLIPath() != "" || os.Getenv("OPENAI_API_KEY") != ""
}
func (openaiProvider) CostPerMillionTokens() float64 { return 2.50 } // GPT-4o pricing
func (openaiProvider) Query(prompt string, maxTokens int) (string, error) {
	return queryOpenAI(prompt, maxTokens)
}

// localProvider talks to a local model server over the OpenAI-compatible
// /chat/completions API -- ollama, LM Studio, llama.cpp, and vLLM all expose
// it, so a single provider covers every common local runtime. Point
// COMMANDEM_LOCAL_LLM_URL at the server's base (e.g. http://localhost:11434/v1
// for ollama, http://localhost:1234/v1 for LM Studio); COMMANDEM_LOCAL_LLM_MODEL
// names the model; COMMANDEM_LOCAL_LLM_KEY is the bearer token if the server
// requires one (most local servers don't).
type localProvider struct{}

func (localProvider) Name() string                  { return "local" }
func (localProvider) Available() bool               { return localBaseURL() != "" }
func (localProvider) CostPerMillionTokens() float64 { return 0 } // local = no API cost
func (localProvider) Query(prompt string, maxTokens int) (string, error) {
	return queryLocal(prompt, maxTokens)
}

func localBaseURL() string {
	return strings.TrimRight(os.Getenv("COMMANDEM_LOCAL_LLM_URL"), "/")
}

func localModel() string {
	if m := os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"); m != "" {
		return m
	}
	return "local-model"
}

func queryLocal(prompt string, maxTokens int) (string, error) {
	base := localBaseURL()
	if base == "" {
		return "", errors.New("COMMANDEM_LOCAL_LLM_URL not set (e.g. http://localhost:11434/v1)")
	}
	// Local servers mimic the OpenAI Chat Completions shape, so the request +
	// the parser are shared with the openai provider.
	return queryOpenAICompatible(base+"/chat/completions",
		os.Getenv("COMMANDEM_LOCAL_LLM_KEY"), localModel(), prompt, maxTokens)
}

func geminiCLIPath() string { return geminibin.Path() }

func codexCLIPath() string { return codexbin.Path() }

// queryClaude spawns `claude -p` with the given prompt. An empty model uses the
// CLI default; a named tier (haiku/sonnet/opus) is passed as `--model`.
func queryClaude(prompt string, maxTokens int, model string) (string, error) {
	return queryClaudeConfigured(prompt, maxTokens, QueryOptions{Model: model})
}

func claudeQueryArgs(prompt string, opts QueryOptions) []string {
	args := []string{"-p", "--output-format", "text"}
	if opts.Model != "" {
		args = append(args, "--model", opts.Model)
	}
	if opts.Effort != "" {
		args = append(args, "--effort", opts.Effort)
	}
	if opts.Thinking != "" {
		args = append(args, "--settings", fmt.Sprintf(`{"alwaysThinkingEnabled":%t}`, opts.Thinking == "on"))
	}
	// "--" end-of-options: the prompt is the final positional even when it
	// starts with "-" (SKILL.md front matter "---", a markdown list, a
	// diff) -- without it, claude's own argv parser reads such a prompt as
	// an unrecognized option and errors before ever reaching the model.
	// internal/agents' claudeArgs/withStreamJSON already carries this exact
	// fix (added 2026-08-29 for a memory seed starting with "---
	// REFERENCE: ..."); this mirrors it here. claude honors "--" (verified).
	return append(args, "--", prompt)
}

func queryClaudeConfigured(prompt string, maxTokens int, opts QueryOptions) (string, error) {
	bin := claudebin.Path()
	if bin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	// NB: the `claude` CLI (a coding agent, not the raw API) has no
	// --max-tokens flag -- passing it errors ("unknown option '--max-tokens'").
	// maxTokens is advisory only for this provider; the model decides length.
	_ = maxTokens
	return runClaudeCLI(bin, claudeQueryArgs(prompt, opts), opts.agentHome)
}

// runClaudeCLI runs the `claude` CLI binary with the given argv (already
// built by claudeQueryArgs / claudeQueryArgsStructured) and agentHome
// (CLAUDE_CONFIG_DIR override for a named account Profile), returning
// trimmed stdout. Shared by queryClaudeConfigured and
// queryClaudeStructuredConfigured -- only the argv differs.
func runClaudeCLI(bin string, args []string, agentHome string) (string, error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("claude")
	if maintenanceErr != nil {
		return "", maintenanceErr
	}
	defer releaseMaintenance()

	timeout, err := effectiveCLIQueryTimeout()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// Keep the option terminator, but carry the prompt on stdin. Large audit
	// diffs exceed exec ARG_MAX; stdin also keeps leading dashes as data.
	// The builders retain their guarded final prompt for compatibility with
	// pure argument construction callers; only actual process argv drops it.
	var input *strings.Reader
	if n := len(args); n >= 2 && args[n-2] == "--" {
		input = strings.NewReader(args[n-1])
		args = args[:n-1]
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if input != nil {
		cmd.Stdin = input
	}
	cmd.Env = claudebin.CleanEnvAt(agentHome)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("claude timed out after %s", timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("claude failed: %s", msg)
	}
	// os/exec ignores a stdin EPIPE after a successful child exit. Refuse
	// success when bytes were never copied; this is not a read receipt from
	// the real model, whose consumption remains provider-owned.
	if input != nil && input.Len() != 0 {
		return "", errors.New("claude input transport incomplete")
	}
	return strings.TrimSpace(stdout.String()), nil
}

// queryGemini prefers the HTTP API when an API key is available -- it is a direct
// REST call (~seconds) versus the gemini CLI's node startup + up-to-
// the configurable CLI timeout latency, and the CLI's headless `-p` REQUIRES the same
// key anyway (its OAuth login does not cover -p), so the CLI has no auth
// advantage when a key exists. The CLI is the fallback: used first only when NO
// key is set (relying on the CLI's own login), and as a backstop if the HTTP call
// errors. The HTTP key prefers GEMINI_API_KEY (the current AI-Studio flow) and
// falls back to the legacy GOOGLE_AI_STUDIO_API_KEY.
func queryGemini(prompt string, maxTokens int) (string, error) {
	return queryGeminiConfigured(prompt, maxTokens, QueryOptions{})
}

func queryGeminiConfigured(prompt string, maxTokens int, opts QueryOptions) (string, error) {
	if opts.agentHome != "" {
		if bin := geminiCLIPath(); bin != "" {
			return queryGeminiCLIConfiguredAt(bin, prompt, opts.Model, opts.agentHome)
		}
		return "", errors.New("named Gemini Profiles require the gemini CLI")
	}
	studio := os.Getenv("GEMINI_API_KEY")
	if studio == "" {
		studio = os.Getenv("GOOGLE_AI_STUDIO_API_KEY")
	}
	// Gemini Enterprise Agent Platform (Vertex AI in express mode): the AQ.-prefix
	// express key. It CANNOT reach the AI Studio API (generativelanguage.google...
	// returns 403 "blocked"), only the Vertex global endpoint. Preferred when the
	// AI Studio key is absent, or explicitly via GEMINI_USE_ENTERPRISE=1 (to reach
	// the Vertex model catalog). Owner 2026-09-06.
	ent := os.Getenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY")
	if ent != "" && (studio == "" || os.Getenv("GEMINI_USE_ENTERPRISE") != "") {
		return queryGeminiVertexModel(ent, prompt, maxTokens, opts.Model)
	}
	if studio != "" {
		// With a key, HTTP is AUTHORITATIVE: it is fast (~seconds) and the CLI
		// needs the same key + is far slower (node startup, up to a 3m timeout),
		// so a CLI "fallback" when HTTP errors just turns a fast failure into a
		// 3-minute hang. Return the HTTP result directly, success or error.
		return queryGeminiAPIModel(studio, prompt, maxTokens, opts.Model)
	}
	if bin := geminiCLIPath(); bin != "" {
		return queryGeminiCLIConfigured(bin, prompt, opts.Model)
	}
	return "", errors.New("no gemini credentials: set GEMINI_API_KEY (AI Studio), GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY (Vertex express), or the gemini CLI")
}

// queryGeminiCLI runs the gemini CLI in headless mode. The prompt is the VALUE
// of -p (the CLI takes `--prompt <text>`, not a trailing positional), and there
// is no token-cap flag (the old `--max-tokens` was rejected by the CLI, which
// broke this path entirely). Re-verify the flags on a gemini CLI upgrade.
// geminiCLIArgs is the headless argv (extracted so a test can assert it never
// regresses to the unsupported --max-tokens / positional-prompt form).
//
// Audited 2026-10-15 for the leading-dash-prompt bug fixed in
// claudeQueryArgs/codexQueryArgs (a prompt starting with "-" misread as an
// option when it lands as a bare trailing positional): this builder is
// already safe by construction, since the prompt is always a flag VALUE
// (immediately follows "-p"), never a standalone positional -- TestGeminiCLIArgs
// pins that shape.
func geminiCLIArgs(prompt string) []string {
	return geminiCLIArgsModel(prompt, "")
}

func geminiCLIArgsModel(prompt, model string) []string {
	args := []string{"--output-format", "text"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "-p", prompt)
}

func queryGeminiCLI(bin, prompt string) (string, error) {
	return queryGeminiCLIConfigured(bin, prompt, "")
}

func queryGeminiCLIConfigured(bin, prompt, model string) (string, error) {
	return queryGeminiCLIConfiguredAt(bin, prompt, model, "")
}

func queryGeminiCLIConfiguredAt(bin, prompt, model, agentHome string) (string, error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("gemini")
	if maintenanceErr != nil {
		return "", maintenanceErr
	}
	defer releaseMaintenance()

	timeout, err := effectiveCLIQueryTimeout()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, geminiCLIArgsModel(prompt, model)...)
	// Preserve cached login and bridge the optional AI Studio key.
	cmd.Env = geminibin.EnvAt(bin, agentHome)
	if os.Getenv("GEMINI_API_KEY") == "" {
		if k := os.Getenv("GOOGLE_AI_STUDIO_API_KEY"); k != "" {
			cmd.Env = append(cmd.Env, "GEMINI_API_KEY="+k)
		}
	}
	// Headless trust: the gemini CLI (0.44+) refuses to run a `-p` prompt in a
	// directory it hasn't interactively "trusted", so WITHOUT this every commandem
	// gemini call fails the CLI and wastes a subprocess before the HTTP fallback.
	// Relax the folder-trust gate for OUR subprocess only (scoped to this cmd.Env,
	// never the user's shell). Respect an explicit user value if they set one.
	if os.Getenv("GEMINI_CLI_TRUST_WORKSPACE") == "" {
		cmd.Env = append(cmd.Env, "GEMINI_CLI_TRUST_WORKSPACE=true")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("gemini CLI timed out after %s", timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("gemini CLI failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func queryGeminiAPI(apiKey, prompt string, maxTokens int) (string, error) {
	return queryGeminiAPIModel(apiKey, prompt, maxTokens, "")
}

func queryGeminiAPIModel(apiKey, prompt string, maxTokens int, selectedModel string) (string, error) {
	// gemini-flash-latest is a stable ALIAS that always resolves to the current
	// flash model, so it can't rot the way a pinned "gemini-2.0-flash" did (that
	// version now 404s -- "no longer available to new users"). Override with
	// GEMINI_MODEL for a specific/pro model.
	model := selectedModel
	if model == "" {
		model = os.Getenv("GEMINI_MODEL")
	}
	if model == "" {
		model = "gemini-flash-latest"
	}
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + model + ":generateContent?key=" + apiKey
	// Thinking-model headroom: the current gemini flash/pro models (gemini 3)
	// spend output tokens REASONING before the visible answer, so a small
	// maxOutputTokens returns MAX_TOKENS-truncated near-empty text (measured: a
	// 100-token cap yielded 10 chars). Floor the cap so a short-answer caller
	// (a commit subject, a classification) still leaves the model room to think
	// and actually emit. The model stops on its own well before this (finish=STOP).
	return geminiPost(url, prompt, maxTokens)
}

// queryGeminiVertex calls the Gemini Enterprise Agent Platform (Vertex AI in
// EXPRESS MODE): the global aiplatform.googleapis.com endpoint with the express
// API key in the query string. Same generateContent request/response contract as
// AI Studio, so it shares geminiPost -- only the URL + key source differ. Vertex
// uses VERSIONED model names (gemini-2.5-flash), NOT the AI Studio aliases
// (gemini-flash-latest 404s here); GEMINI_ENTERPRISE_MODEL / GEMINI_MODEL override.
func queryGeminiVertex(apiKey, prompt string, maxTokens int) (string, error) {
	return queryGeminiVertexModel(apiKey, prompt, maxTokens, "")
}

func queryGeminiVertexModel(apiKey, prompt string, maxTokens int, selectedModel string) (string, error) {
	model := selectedModel
	if model == "" {
		model = os.Getenv("GEMINI_ENTERPRISE_MODEL")
	}
	if model == "" {
		model = os.Getenv("GEMINI_MODEL")
	}
	if model == "" || strings.Contains(model, "latest") {
		model = "gemini-2.5-flash" // express-mode default; aliases don't resolve
	}
	url := "https://aiplatform.googleapis.com/v1/publishers/google/models/" + model + ":generateContent?key=" + apiKey
	return geminiPost(url, prompt, maxTokens)
}

// geminiPost is the shared generateContent core (AI Studio + Vertex express).
// Floors maxTokens for thinking-model headroom, POSTs, and parses.
func geminiPost(url, prompt string, maxTokens int) (string, error) {
	// Thinking-model headroom: gemini 3 flash/pro spend output tokens REASONING
	// before the visible answer, so a small cap returns near-empty MAX_TOKENS
	// text (measured: a 100-token cap yielded 10 chars). Floor generously.
	// (An earlier comment credited this floor with fixing the R1 the study's
	// gemini empty-response confound -- that was WRONG and is corrected here:
	// those 42 empties were 429 QUOTA EXHAUSTION on gemini-3.1-pro-preview,
	// not truncation. Re-verified 2026-09-06.)
	if maxTokens < 2048 {
		maxTokens = 2048
	}
	body := map[string]any{
		// role:"user" is REQUIRED by the Vertex express endpoint ("Please use a
		// valid role: user, model") and accepted (ignored) by AI Studio, so the
		// shared body carries it for both.
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]any{{"text": prompt}}},
		},
		"generationConfig": map[string]any{
			"maxOutputTokens": maxTokens,
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal gemini request: %w", err)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("gemini request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read gemini response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini API error (HTTP %d): %s", resp.StatusCode, truncate(string(respBody), 200))
	}
	return parseGeminiResponse(respBody)
}

// parseGeminiResponse extracts text from the Gemini API response JSON.
func parseGeminiResponse(body []byte) (string, error) {
	var result struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parse gemini response: %w", err)
	}
	if len(result.Candidates) == 0 || len(result.Candidates[0].Content.Parts) == 0 {
		return "", errors.New("gemini returned no content")
	}
	return strings.TrimSpace(result.Candidates[0].Content.Parts[0].Text), nil
}

// queryOpenAI prefers the codex CLI and falls back to the HTTP API.
func queryOpenAI(prompt string, maxTokens int) (string, error) {
	return queryOpenAIConfigured(prompt, maxTokens, QueryOptions{})
}

func queryOpenAIConfigured(prompt string, maxTokens int, opts QueryOptions) (string, error) {
	if bin := codexCLIPath(); bin != "" {
		return queryCodexCLIConfigured(bin, prompt, opts)
	}
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		return "", errors.New("neither codex CLI nor OPENAI_API_KEY available")
	}
	if opts.Effort != "" || opts.Thinking != "" {
		return "", errors.New("Codex effort/thinking controls require the codex CLI; the OpenAI Chat Completions fallback only supports model selection")
	}
	return queryOpenAIAPIModel(apiKey, prompt, maxTokens, opts.Model)
}

func queryCodexCLI(bin, prompt string) (string, error) {
	return queryCodexCLIConfigured(bin, prompt, QueryOptions{})
}

func codexQueryArgs(prompt string, opts QueryOptions) []string {
	args := []string{"exec", "--ephemeral", "-s", "read-only", "--skip-git-repo-check"}
	if opts.Model != "" {
		args = append(args, "-m", opts.Model)
	}
	if opts.Effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+opts.Effort)
	}
	if opts.Thinking != "" {
		summary := opts.Thinking
		switch summary {
		case "on":
			summary = "detailed"
		case "off":
			summary = "none"
		}
		args = append(args, "-c", "model_reasoning_summary="+summary)
	}
	// "--" end-of-options -- same reasoning as claudeQueryArgs above (a
	// prompt starting with "-" otherwise reads as an unrecognized codex
	// option); internal/agents/agentproxy.go's codex turn args already
	// carry this exact fix.
	return append(args, "--", prompt)
}

func queryCodexCLIConfigured(bin, prompt string, opts QueryOptions) (string, error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("codex")
	if maintenanceErr != nil {
		return "", maintenanceErr
	}
	defer releaseMaintenance()

	timeout, err := effectiveCLIQueryTimeout()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, codexQueryArgs(prompt, opts)...)
	cmd.Env = codexbin.EnvAt(bin, opts.agentHome)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("codex CLI timed out after %s", timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("codex CLI failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func queryOpenAIAPI(apiKey, prompt string, maxTokens int) (string, error) {
	return queryOpenAIAPIModel(apiKey, prompt, maxTokens, "")
}

func queryOpenAIAPIModel(apiKey, prompt string, maxTokens int, selectedModel string) (string, error) {
	model := selectedModel
	if model == "" {
		model = "gpt-4o"
	}
	return queryOpenAICompatible("https://api.openai.com/v1/chat/completions",
		apiKey, model, prompt, maxTokens)
}

// Audited 2026-10-15 for the leading-dash-prompt bug (see claudeQueryArgs):
// already safe, since the prompt is always the VALUE of "-p", never a bare
// trailing positional.
func antigravityQueryArgs(prompt string, opts QueryOptions) []string {
	args := []string{"--output-format", "text", "--disable-slash-commands", "--sandbox", "--mode", "plan", "--new-project"}
	if opts.Model != "" {
		args = append(args, "--model", opts.Model)
	}
	if opts.Effort != "" {
		args = append(args, "--effort", opts.Effort)
	}
	return append(args, "-p", prompt)
}

func queryAntigravity(prompt string, opts QueryOptions) (string, error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("antigravity")
	if maintenanceErr != nil {
		return "", maintenanceErr
	}
	defer releaseMaintenance()

	timeout, err := effectiveCLIQueryTimeout()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := antigravitybin.Command(ctx, antigravityQueryArgs(prompt, opts)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("Antigravity timed out after %s", timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("Antigravity failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// queryOpenAICompatible POSTs to any OpenAI Chat-Completions-shaped endpoint
// (the real OpenAI API or a local server) and parses the shared response
// shape. apiKey may be empty (most local servers need no auth). The timeout is
// generous because a local model on CPU can be slow to first token.
func queryOpenAICompatible(url, apiKey, model, prompt string, maxTokens int) (string, error) {
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("API error (HTTP %d): %s", resp.StatusCode, truncate(string(respBody), 200))
	}

	return parseOpenAIResponse(respBody)
}

// parseOpenAIResponse extracts text from the OpenAI Chat Completions response.
func parseOpenAIResponse(body []byte) (string, error) {
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parse openai response: %w", err)
	}
	if len(result.Choices) == 0 {
		return "", errors.New("openai returned no choices")
	}
	return strings.TrimSpace(result.Choices[0].Message.Content), nil
}

// truncate cuts a string to at most n characters (for error messages).
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strutil.Ellipsis(s, n)
}

// ProviderStatus is one provider's readiness, for the switch-safety self-check.
type ProviderStatus struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Live      bool   `json:"live"` // a live canary was attempted
	OK        bool   `json:"ok"`   // canary returned non-empty text
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Sample    string `json:"sample,omitempty"` // truncated canary response
	Err       string `json:"error,omitempty"`
}

// canaryPrompt is the tiny probe SelfCheck sends in live mode -- cheap, and a
// non-empty reply is all the round-trip needs to prove.
const canaryPrompt = "Reply with exactly: OK"

// SelfCheck reports each provider's readiness so you can confirm a model
// switch (claude -> openai -> gemini -> local -> claude) will work in THIS
// environment. With live=false it only reports Available() (no token spend);
// with live=true it also sends a canary prompt to every available provider and
// verifies a non-empty round-trip. Because Provider is stateless -- each Query
// is independent, output normalized to a string -- a clean result for every
// provider means any switch order, including back to claude, is safe: there is
// no cross-provider state to corrupt.
func SelfCheck(live bool) []ProviderStatus {
	out := make([]ProviderStatus, 0, len(Models()))
	for _, name := range Models() {
		p, err := Resolve(name)
		if err != nil {
			continue
		}
		st := ProviderStatus{Name: name, Available: p.Available()}
		if live && st.Available {
			start := time.Now()
			resp, qerr := p.Query(canaryPrompt, 16)
			st.Live = true
			st.LatencyMS = time.Since(start).Milliseconds()
			if qerr != nil {
				st.Err = qerr.Error()
			} else {
				trimmed := strings.TrimSpace(resp)
				st.OK = trimmed != ""
				st.Sample = truncate(trimmed, 60)
			}
		}
		out = append(out, st)
	}
	return out
}
