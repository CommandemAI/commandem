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

	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/strutil"
)

// cliQueryTimeout bounds a CLI-provider subprocess (claude/gemini/codex). The
// Provider interface carries no context, so without this a wedged CLI (network
// stall, auth prompt, stuck model) hangs the caller forever -- `eval` fans
// these out and wg.Waits, the web handler invokes them. The HTTP-API providers
// already set an http.Client timeout; this gives the CLI legs the same ceiling.
const cliQueryTimeout = 180 * time.Second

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

// Resolve parses a --model flag value into a Provider. Valid values:
// "" / "claude" (default), "gemini", "openai", "local", and "auto" (route to
// the best AVAILABLE provider via Route -- see model routing below).
func Resolve(model string) (Provider, error) {
	switch strings.ToLower(model) {
	case "", "claude":
		return claudeProvider{}, nil
	case "haiku", "sonnet", "opus":
		return claudeProvider{model: strings.ToLower(model)}, nil
	case "gemini":
		return geminiProvider{}, nil
	case "openai":
		return openaiProvider{}, nil
	case "local":
		return localProvider{}, nil
	case "apple":
		return appleProvider{}, nil
	case "auto":
		p, _, err := Route(RoutePref{})
		return p, err
	default:
		return nil, fmt.Errorf("unsupported model: %q (valid: claude, gemini, openai, local, apple, auto)", model)
	}
}

// RoutePref expresses what a routed task needs. Quality "high" prefers the
// strongest coding model; "low" prefers the cheapest. Local forces a local
// provider (no cloud egress). MaxCost (USD per 1M input tokens; 0 = no cap)
// filters out anything pricier.
type RoutePref struct {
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
func Models() []string { return []string{"claude", "gemini", "openai", "local", "apple"} }

// claudeProvider drives the `claude` CLI. An empty model uses the CLI default;
// "haiku"/"sonnet"/"opus" pass `--model <m>` so cheap tiers are reachable (a
// short tap-reply doesn't need Opus -- owner). Cost reflects the tier so the
// router can prefer the cheap one.
type claudeProvider struct{ model string }

func (claudeProvider) Name() string    { return "claude" }
func (claudeProvider) Available() bool { return claudebin.Path() != "" }
func (p claudeProvider) CostPerMillionTokens() float64 {
	switch strings.ToLower(p.model) {
	case "haiku":
		return 0.8
	case "opus":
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

// Available requires a usable API KEY, not merely the CLI on PATH. commandem only
// queries gemini HEADLESSLY (queryGemini shells `gemini -p` or the HTTP API),
// and both need a key -- GEMINI_API_KEY for the CLI, GOOGLE_AI_STUDIO_API_KEY
// for the HTTP fallback. A keyless CLI reports "available" but fails every query,
// which made auto-routing (Route / --model auto) pick a dead provider. An
// explicit `--model gemini` still uses Resolve (bypasses Available), so a
// CLI-only setup can still opt in directly.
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

func geminiCLIPath() string {
	p, err := exec.LookPath("gemini")
	if err != nil {
		return ""
	}
	return p
}

func codexCLIPath() string {
	p, err := exec.LookPath("codex")
	if err != nil {
		return ""
	}
	return p
}

// queryClaude spawns `claude -p` with the given prompt. An empty model uses the
// CLI default; a named tier (haiku/sonnet/opus) is passed as `--model`.
func queryClaude(prompt string, maxTokens int, model string) (string, error) {
	bin := claudebin.Path()
	if bin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliQueryTimeout)
	defer cancel()
	// NB: the `claude` CLI (a coding agent, not the raw API) has no
	// --max-tokens flag -- passing it errors ("unknown option '--max-tokens'").
	// maxTokens is advisory only for this provider; the model decides length.
	_ = maxTokens
	args := []string{"-p", "--output-format", "text"}
	if m := strings.TrimSpace(model); m != "" {
		args = append(args, "--model", m)
	}
	args = append(args, prompt)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = claudebin.CleanEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("claude timed out after %s", cliQueryTimeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("claude failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// queryGemini prefers the HTTP API when an API key is available -- it is a direct
// REST call (~seconds) versus the gemini CLI's node startup + up-to-
// cliQueryTimeout (180s) latency, and the CLI's headless `-p` REQUIRES the same
// key anyway (its OAuth login does not cover -p), so the CLI has no auth
// advantage when a key exists. The CLI is the fallback: used first only when NO
// key is set (relying on the CLI's own login), and as a backstop if the HTTP call
// errors. The HTTP key prefers GEMINI_API_KEY (the current AI-Studio flow) and
// falls back to the legacy GOOGLE_AI_STUDIO_API_KEY.
func queryGemini(prompt string, maxTokens int) (string, error) {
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
		return queryGeminiVertex(ent, prompt, maxTokens)
	}
	if studio != "" {
		// With a key, HTTP is AUTHORITATIVE: it is fast (~seconds) and the CLI
		// needs the same key + is far slower (node startup, up to a 3m timeout),
		// so a CLI "fallback" when HTTP errors just turns a fast failure into a
		// 3-minute hang. Return the HTTP result directly, success or error.
		return queryGeminiAPI(studio, prompt, maxTokens)
	}
	if bin := geminiCLIPath(); bin != "" {
		return queryGeminiCLI(bin, prompt)
	}
	return "", errors.New("no gemini credentials: set GEMINI_API_KEY (AI Studio), GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY (Vertex express), or the gemini CLI")
}

// queryGeminiCLI runs the gemini CLI in headless mode. The prompt is the VALUE
// of -p (the CLI takes `--prompt <text>`, not a trailing positional), and there
// is no token-cap flag (the old `--max-tokens` was rejected by the CLI, which
// broke this path entirely). Re-verify the flags on a gemini CLI upgrade.
// geminiCLIArgs is the headless argv (extracted so a test can assert it never
// regresses to the unsupported --max-tokens / positional-prompt form).
func geminiCLIArgs(prompt string) []string {
	return []string{"--output-format", "text", "-p", prompt}
}

func queryGeminiCLI(bin, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cliQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, geminiCLIArgs(prompt)...)
	// Key bridge: the gemini CLI's headless -p path REQUIRES GEMINI_API_KEY
	// (its OAuth "Login with Google" only covers interactive use -- verified
	// against gemini 0.44.1: even auth.selectedType=oauth-personal still
	// demands the env key for -p). GEMINI_API_KEY and GOOGLE_AI_STUDIO_API_KEY
	// are the same Google AI Studio key under two names, so if the user set
	// only the latter (commandem's HTTP-fallback var), mirror it into
	// GEMINI_API_KEY for the subprocess -- then ONE key makes the preferred
	// CLI path work, not just the HTTP fallback.
	cmd.Env = os.Environ()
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
			return "", fmt.Errorf("gemini CLI timed out after %s", cliQueryTimeout)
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
	// gemini-flash-latest is a stable ALIAS that always resolves to the current
	// flash model, so it can't rot the way a pinned "gemini-2.0-flash" did (that
	// version now 404s -- "no longer available to new users"). Override with
	// GEMINI_MODEL for a specific/pro model.
	model := os.Getenv("GEMINI_MODEL")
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
	model := os.Getenv("GEMINI_ENTERPRISE_MODEL")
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
	if bin := codexCLIPath(); bin != "" {
		return queryCodexCLI(bin, prompt)
	}
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		return "", errors.New("neither codex CLI nor OPENAI_API_KEY available")
	}
	return queryOpenAIAPI(apiKey, prompt, maxTokens)
}

func queryCodexCLI(bin, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cliQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "exec", prompt)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("codex CLI timed out after %s", cliQueryTimeout)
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
	return queryOpenAICompatible("https://api.openai.com/v1/chat/completions",
		apiKey, "gpt-4o", prompt, maxTokens)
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
