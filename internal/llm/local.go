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
