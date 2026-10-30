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
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/codexbin"
)

// StructuredProvider is an OPTIONAL capability: a Provider that can
// constrain its response to a caller-supplied JSON Schema instead of
// relying on prose instructions + a tolerant parse. Checked via
// AsStructuredProvider (not a bare type assertion -- see its doc) so the
// base Provider interface, and every provider that doesn't implement it,
// are unchanged.
type StructuredProvider interface {
	Provider
	QueryStructured(prompt string, schema map[string]any, maxTokens int) (string, error)
}

// AsStructuredProvider reports whether provider -- or, when Resolve /
// ResolveConfigured / WithPrivacyContext wrapped it in guardedProvider /
// configuredProvider, its underlying base -- implements StructuredProvider.
// A bare `provider.(StructuredProvider)` type assertion can't see through
// those wrappers: they always implement Provider but must NEVER
// unconditionally implement StructuredProvider (that would defeat the
// per-provider fallback), so this does the recursive unwrap and returns a
// decorator that still applies the same privacy gate / configured-options
// dispatch Query() would have used.
func AsStructuredProvider(provider Provider) (StructuredProvider, bool) {
	switch p := provider.(type) {
	case guardedProvider:
		if inner, ok := AsStructuredProvider(p.base); ok {
			return guardedStructured{guarded: p, inner: inner}, true
		}
		return nil, false
	case configuredProvider:
		if p.agent == "claude" || p.agent == "openai" {
			return configuredStructured{configured: p}, true
		}
		return nil, false
	default:
		sp, ok := provider.(StructuredProvider)
		return sp, ok
	}
}

type guardedStructured struct {
	guarded guardedProvider
	inner   StructuredProvider
}

func (p guardedStructured) Name() string                  { return p.guarded.Name() }
func (p guardedStructured) Available() bool               { return p.guarded.Available() }
func (p guardedStructured) CostPerMillionTokens() float64 { return p.guarded.CostPerMillionTokens() }
func (p guardedStructured) Query(prompt string, maxTokens int) (string, error) {
	return p.guarded.Query(prompt, maxTokens)
}
func (p guardedStructured) QueryStructured(prompt string, schema map[string]any, maxTokens int) (string, error) {
	if err := p.guarded.privacyCheck(prompt); err != nil {
		return "", err
	}
	return p.inner.QueryStructured(prompt, schema, maxTokens)
}

type configuredStructured struct{ configured configuredProvider }

func (p configuredStructured) Name() string    { return p.configured.Name() }
func (p configuredStructured) Available() bool { return p.configured.Available() }
func (p configuredStructured) CostPerMillionTokens() float64 {
	return p.configured.CostPerMillionTokens()
}
func (p configuredStructured) Query(prompt string, maxTokens int) (string, error) {
	return p.configured.Query(prompt, maxTokens)
}
func (p configuredStructured) QueryStructured(prompt string, schema map[string]any, maxTokens int) (string, error) {
	switch p.configured.agent {
	case "claude":
		return queryClaudeStructuredConfigured(prompt, maxTokens, p.configured.opts, schema)
	case "openai":
		return queryOpenAIStructuredConfigured(prompt, maxTokens, p.configured.opts, schema)
	default:
		return "", fmt.Errorf("llm: %s does not support structured output", p.configured.agent)
	}
}

// claudeQueryArgsStructured mirrors claudeQueryArgs but adds --json-schema
// (claude CLI 2.1.281+: "JSON Schema for structured output validation").
// --output-format text (not json) keeps stdout as the raw, schema-conformant
// JSON the model emits -- no extra envelope to unwrap.
func claudeQueryArgsStructured(prompt string, opts QueryOptions, schemaJSON string) []string {
	args := []string{"-p", "--output-format", "text", "--json-schema", schemaJSON}
	if opts.Model != "" {
		args = append(args, "--model", opts.Model)
	}
	if opts.Effort != "" {
		args = append(args, "--effort", opts.Effort)
	}
	if opts.Thinking != "" {
		args = append(args, "--settings", fmt.Sprintf(`{"alwaysThinkingEnabled":%t}`, opts.Thinking == "on"))
	}
	// "--" end-of-options: see claudeQueryArgs in llm.go for why this is
	// load-bearing (a prompt starting with "-" otherwise reads as an
	// unrecognized claude option).
	return append(args, "--", prompt)
}

func queryClaudeStructuredConfigured(prompt string, maxTokens int, opts QueryOptions, schema map[string]any) (string, error) {
	bin := claudebin.Path()
	if bin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	schemaJSON, err := json.Marshal(schema)
	if err != nil {
		return "", fmt.Errorf("marshal schema: %w", err)
	}
	_ = maxTokens // claude -p has no --max-tokens flag; same as queryClaudeConfigured
	return runClaudeCLI(bin, claudeQueryArgsStructured(prompt, opts, string(schemaJSON)), opts.agentHome)
}

func (p claudeProvider) QueryStructured(prompt string, schema map[string]any, maxTokens int) (string, error) {
	return queryClaudeStructuredConfigured(prompt, maxTokens, QueryOptions{Model: p.model}, schema)
}

// codexQueryArgsStructured mirrors codexQueryArgs but adds --output-schema
// (codex CLI 0.154.0+: "Path to a JSON Schema file describing the model's
// final response shape").
func codexQueryArgsStructured(prompt string, opts QueryOptions, schemaFile string) []string {
	args := []string{"exec", "--ephemeral", "-s", "read-only", "--skip-git-repo-check", "--output-schema", schemaFile}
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
	// "--" end-of-options: see codexQueryArgs in llm.go for why this is
	// load-bearing (a prompt starting with "-" otherwise reads as an
	// unrecognized codex option).
	return append(args, "--", prompt)
}

func queryCodexCLIStructuredConfigured(bin, prompt string, opts QueryOptions, schema map[string]any) (string, error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("codex")
	if maintenanceErr != nil {
		return "", maintenanceErr
	}
	defer releaseMaintenance()

	schemaJSON, err := json.Marshal(schema)
	if err != nil {
		return "", fmt.Errorf("marshal schema: %w", err)
	}
	f, err := os.CreateTemp("", "commandem-codex-schema-*.json")
	if err != nil {
		return "", fmt.Errorf("write schema file: %w", err)
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(schemaJSON); err != nil {
		f.Close()
		return "", fmt.Errorf("write schema file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("write schema file: %w", err)
	}
	timeout, err := effectiveCLIQueryTimeout()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, codexQueryArgsStructured(prompt, opts, f.Name())...)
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

func queryOpenAICompatibleStructured(url, apiKey, model, prompt string, maxTokens int, schema map[string]any) (string, error) {
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "commandem_structured_review",
				"schema": schema,
				"strict": true,
			},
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

func queryOpenAIStructuredConfigured(prompt string, maxTokens int, opts QueryOptions, schema map[string]any) (string, error) {
	if bin := codexCLIPath(); bin != "" {
		return queryCodexCLIStructuredConfigured(bin, prompt, opts, schema)
	}
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		return "", errors.New("neither codex CLI nor OPENAI_API_KEY available")
	}
	if opts.Effort != "" || opts.Thinking != "" {
		return "", errors.New("Codex effort/thinking controls require the codex CLI; the OpenAI Chat Completions fallback only supports model selection")
	}
	model := opts.Model
	if model == "" {
		model = "gpt-4o"
	}
	return queryOpenAICompatibleStructured("https://api.openai.com/v1/chat/completions", apiKey, model, prompt, maxTokens, schema)
}

func (openaiProvider) QueryStructured(prompt string, schema map[string]any, maxTokens int) (string, error) {
	return queryOpenAIStructuredConfigured(prompt, maxTokens, QueryOptions{}, schema)
}
