package main

// LLM provider abstraction for polaris AI features.
// Supports: claude (default, via CLI), gemini (via API), openai (via API).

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

// LLMProvider represents a configured AI model backend.
type LLMProvider struct {
	Name string // "claude", "gemini", "openai"
}

// Query sends a prompt to the specified model and returns the response text.
// For claude: spawns `claude -p` subprocess (existing pattern).
// For gemini: HTTP POST to generativelanguage.googleapis.com.
// For openai: HTTP POST to api.openai.com/v1/chat/completions.
func (p LLMProvider) Query(prompt string, maxTokens int) (string, error) {
	switch p.Name {
	case "claude":
		return queryClaude(prompt, maxTokens)
	case "gemini":
		return queryGemini(prompt, maxTokens)
	case "openai":
		return queryOpenAI(prompt, maxTokens)
	default:
		return "", fmt.Errorf("unknown LLM provider: %s", p.Name)
	}
}

// Available returns true if the provider's credentials are configured.
func (p LLMProvider) Available() bool {
	switch p.Name {
	case "claude":
		return claudebin.Path() != ""
	case "gemini":
		return geminiCLIPath() != "" || os.Getenv("GOOGLE_AI_STUDIO_API_KEY") != ""
	case "openai":
		return openaiCLIPath() != "" || os.Getenv("OPENAI_API_KEY") != ""
	default:
		return false
	}
}

func geminiCLIPath() string {
	p, err := exec.LookPath("gemini")
	if err != nil {
		return ""
	}
	return p
}

func openaiCLIPath() string {
	p, err := exec.LookPath("openai")
	if err != nil {
		return ""
	}
	// Distinguish the new Go CLI (openai/tools/openai, supports
	// "responses create") from the old Python package CLI (openai
	// library, only has "api" subcommands). The Go CLI responds to
	// "openai responses --help" with exit 0; the Python one errors.
	cmd := exec.Command(p, "responses", "--help")
	if cmd.Run() != nil {
		return "" // old Python CLI; treat as unavailable
	}
	return p
}

// CostPerMillionTokens returns the approximate USD cost per 1M input tokens
// for this provider (used in dry-run estimates).
func (p LLMProvider) CostPerMillionTokens() float64 {
	switch p.Name {
	case "claude":
		return 3.0 // Sonnet pricing
	case "gemini":
		return 0.10 // Flash pricing
	case "openai":
		return 2.50 // GPT-4o pricing
	default:
		return 3.0
	}
}

// ResolveProvider parses a --model flag value and returns the provider.
// Valid values: "claude" (default), "gemini", "openai".
func ResolveProvider(model string) (LLMProvider, error) {
	switch strings.ToLower(model) {
	case "", "claude":
		return LLMProvider{Name: "claude"}, nil
	case "gemini":
		return LLMProvider{Name: "gemini"}, nil
	case "openai":
		return LLMProvider{Name: "openai"}, nil
	default:
		return LLMProvider{}, fmt.Errorf("unsupported model: %q (valid: claude, gemini, openai)", model)
	}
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
	cmd.Env = llmClaudeEnv()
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

// queryOpenAI prefers the openai CLI (Go binary, uses OPENAI_API_KEY from
// env automatically) and falls back to direct HTTP API.
func queryOpenAI(prompt string, maxTokens int) (string, error) {
	if bin := openaiCLIPath(); bin != "" {
		return queryOpenAICLI(bin, prompt, maxTokens)
	}
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		return "", errors.New("neither openai CLI nor OPENAI_API_KEY available")
	}
	return queryOpenAIAPI(apiKey, prompt, maxTokens)
}

func queryOpenAICLI(bin, prompt string, maxTokens int) (string, error) {
	cmd := exec.Command(bin,
		"responses", "create",
		"--model", "gpt-4.1",
		"--input", prompt,
		"--max-output-tokens", fmt.Sprintf("%d", maxTokens),
		"--transform", `output.#(type=="message").content.0.text`,
		"--raw-output",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("openai CLI failed: %s", msg)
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

// llmClaudeEnv strips nested-session markers (same pattern as agents/review).
func llmClaudeEnv() []string {
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		drop := false
		for _, v := range []string{"CLAUDECODE", "CLAUDE_CODE_SSE_PORT"} {
			if strings.HasPrefix(kv, v+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return claudebin.EnsurePATH(out)
}

// truncate cuts a string to at most n characters (for error messages).
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
