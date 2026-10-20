package llm

// Local-model DISCOVERY. Every OpenAI-compatible server commandem's `local`
// provider talks to -- ollama, LM Studio, llama.cpp, vLLM -- also serves the
// OpenAI `GET /models` endpoint. That means we never have to make the user
// recite a model name from memory: we can ask the server what it actually has
// and let them pick from the real list.
//
// This is what makes switching models "as easy as switching models inside the
// service": `commandem model` reads this, `commandem model <name>` writes the
// choice to settings.toml (NOT an env var -- see support.Preferences.ApplyEnv
// for why that distinction is load-bearing for the GUI app).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultLocalEndpoints are the servers we probe when the user has configured
// nothing. Ordered by how likely a dev is to be running them. Getting this
// right is the difference between "it just found my models" and "read the docs
// to learn two env var names".
func DefaultLocalEndpoints() []string {
	return []string{
		"http://localhost:11434/v1", // ollama
		"http://localhost:1234/v1",  // LM Studio
		"http://localhost:8000/v1",  // vLLM
		"http://localhost:8080/v1",  // llama.cpp server
	}
}

// LocalServerName labels a known endpoint for humans ("" if unrecognized).
func LocalServerName(url string) string {
	switch {
	case strings.Contains(url, ":11434"):
		return "ollama"
	case strings.Contains(url, ":1234"):
		return "LM Studio"
	case strings.Contains(url, ":8000"):
		return "vLLM"
	case strings.Contains(url, ":8080"):
		return "llama.cpp"
	}
	return ""
}

// maxModelsBytes caps the /models response. A local server is trusted-ish, but
// an unbounded decode of a network response is never OK (same discipline as the
// fleet queue pull).
const maxModelsBytes = 1 << 20 // 1 MiB

// ListLocalModels asks an OpenAI-compatible server what models it serves.
func ListLocalModels(ctx context.Context, baseURL string) ([]string, error) {
	base := strings.TrimSuffix(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("no local server url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned %s", base+"/models", resp.Status)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxModelsBytes)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", base+"/models", err)
	}
	out := make([]string, 0, len(payload.Data))
	for _, m := range payload.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}

// DiscoverLocal probes the default endpoints and returns the first one that
// answers with at least one model. Bounded + fast: a dead port fails instantly,
// so the whole sweep costs nothing when nothing is running.
func DiscoverLocal(ctx context.Context) (url string, models []string, found bool) {
	for _, ep := range DefaultLocalEndpoints() {
		c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		ms, err := ListLocalModels(c, ep)
		cancel()
		if err == nil && len(ms) > 0 {
			return ep, ms, true
		}
	}
	return "", nil, false
}

// maxTryTokens bounds a "try it" reply: generous enough for a real demo
// answer, bounded so an exploratory tap never runs away on a slow model.
const maxTryTokens = 512

// TryResult is the outcome of ONE ad-hoc prompt sent to a SPECIFIC local
// model (`commandem model <name> --try "<prompt>"`). It is the zero-setup
// "does this model actually work, and how fast" check a model picker needs
// before anyone commits to a model as a default: no grading battery, no
// session, just one request and what it cost.
type TryResult struct {
	Server           string    `json:"server"`
	Model            string    `json:"model"`
	Prompt           string    `json:"prompt"`
	Reply            string    `json:"reply"`
	LatencySecs      float64   `json:"latency_secs"`
	PromptTokens     int       `json:"prompt_tokens,omitempty"`
	CompletionTokens int       `json:"completion_tokens,omitempty"`
	TokensPerSec     float64   `json:"tokens_per_sec,omitempty"`
	When             time.Time `json:"when"`
}

// TryModel sends one prompt to a specific model on a local OpenAI-compatible
// server and reports the reply, latency, and throughput. It sends directly to the configured server without provider fallback.
// That server may be remote or metered; this does not certify locality or cost.
func TryModel(ctx context.Context, serverURL, model, prompt string) (*TryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	base := strings.TrimSuffix(strings.TrimSpace(serverURL), "/")
	model = strings.TrimSpace(model)
	prompt = strings.TrimSpace(prompt)
	if base == "" || model == "" || prompt == "" || len(prompt) > 64<<10 {
		return nil, fmt.Errorf("try needs a local server, a model, and a prompt")
	}
	body, err := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens": maxTryTokens,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxModelsBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxModelsBytes {
		return nil, fmt.Errorf("try response exceeds 1 MiB")
	}
	latency := time.Since(start).Seconds()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("try server returned HTTP %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parsing %s response: %w", base+"/chat/completions", err)
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}
	result := &TryResult{
		Server:           base,
		Model:            model,
		Prompt:           prompt,
		Reply:            stripThink(out.Choices[0].Message.Content),
		LatencySecs:      latency,
		PromptTokens:     out.Usage.PromptTokens,
		CompletionTokens: out.Usage.CompletionTokens,
		When:             time.Now().UTC(),
	}
	if result.CompletionTokens > 0 && latency > 0 {
		result.TokensPerSec = float64(result.CompletionTokens) / latency
	}
	return result, nil
}

// TierForModel is the exported, pure form of the capability inference: given a
// model NAME, what tier do we treat it as? This is what decides whether a local
// model is promoted ahead of the fixed-small on-device `apple` model in the
// cost-first band (see localLeanCovers), so surfacing it in the picker turns an
// invisible routing rule into something the user can actually see and reason
// about before they choose.
func TierForModel(model string) string {
	if t := inferLocalTier(model); t != "" {
		return t
	}
	return "medium" // unknown name: assume mid-capable (matches EffectiveLocalTier)
}

// BeatsOnDevice reports whether a local model of this tier gets promoted ahead
// of `apple` for cheap tasks. Both are free, so the tie is broken on capability.
func BeatsOnDevice(tier string) bool {
	switch strings.ToLower(tier) {
	case "high", "medium":
		return true
	}
	return false
}
