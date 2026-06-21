// Package llm is polaris's multi-provider model abstraction for the AI
// features (eval, eval-codebase, review). It can drive claude (via the
// claude CLI), gemini (gemini CLI, with an HTTP-API fallback), and openai
// (codex CLI, with an HTTP-API fallback). Providers are shelled CLIs +
// stdlib http fallbacks -- no provider SDKs -- consistent with the project's
// dependency discipline.
//
// This was extracted from package main (cmd/polaris/llm.go): a self-
// contained provider abstraction consumed by several verb files, it is
// domain logic that belongs in internal/, matching internal/agents and
// internal/autopilot. The verb files keep flags + printing.
package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/claudebin"
)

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
// "" / "claude" (default), "gemini", "openai".
func Resolve(model string) (Provider, error) {
	switch strings.ToLower(model) {
	case "", "claude":
		return claudeProvider{}, nil
	case "gemini":
		return geminiProvider{}, nil
	case "openai":
		return openaiProvider{}, nil
	default:
		return nil, fmt.Errorf("unsupported model: %q (valid: claude, gemini, openai)", model)
	}
}

type claudeProvider struct{}

func (claudeProvider) Name() string                  { return "claude" }
func (claudeProvider) Available() bool               { return claudebin.Path() != "" }
func (claudeProvider) CostPerMillionTokens() float64 { return 3.0 } // Sonnet pricing
func (claudeProvider) Query(prompt string, maxTokens int) (string, error) {
	return queryClaude(prompt, maxTokens)
}

type geminiProvider struct{}

func (geminiProvider) Name() string { return "gemini" }
func (geminiProvider) Available() bool {
	return geminiCLIPath() != "" || os.Getenv("GOOGLE_AI_STUDIO_API_KEY") != ""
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

// queryClaude spawns `claude -p` with the given prompt and max tokens.
func queryClaude(prompt string, maxTokens int) (string, error) {
	bin := claudebin.Path()
	if bin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	cmd := exec.Command(bin,
		"-p",
		"--output-format", "text",
		"--max-tokens", fmt.Sprintf("%d", maxTokens),
		prompt,
	)
	cmd.Env = claudebin.CleanEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("claude failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// queryGemini prefers the gemini CLI (subprocess, uses Google auth) and
// falls back to the HTTP API with GOOGLE_AI_STUDIO_API_KEY.
func queryGemini(prompt string, maxTokens int) (string, error) {
	if bin := geminiCLIPath(); bin != "" {
		return queryGeminiCLI(bin, prompt, maxTokens)
	}
	apiKey := os.Getenv("GOOGLE_AI_STUDIO_API_KEY")
	if apiKey == "" {
		return "", errors.New("neither gemini CLI nor GOOGLE_AI_STUDIO_API_KEY available")
	}
	return queryGeminiAPI(apiKey, prompt, maxTokens)
}

func queryGeminiCLI(bin, prompt string, maxTokens int) (string, error) {
	cmd := exec.Command(bin,
		"-p",
		"--output-format", "text",
		"--max-tokens", fmt.Sprintf("%d", maxTokens),
		prompt,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("gemini CLI failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func queryGeminiAPI(apiKey, prompt string, maxTokens int) (string, error) {
	url := "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash:generateContent?key=" + apiKey
	body := map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]any{{"text": prompt}}},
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
	cmd := exec.Command(bin, "exec", prompt)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("codex CLI failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func queryOpenAIAPI(apiKey, prompt string, maxTokens int) (string, error) {
	url := "https://api.openai.com/v1/chat/completions"
	body := map[string]any{
		"model":      "gpt-4o",
		"max_tokens": maxTokens,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal openai request: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("openai request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("openai request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read openai response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("openai API error (HTTP %d): %s", resp.StatusCode, truncate(string(respBody), 200))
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
	return s[:n] + "..."
}
