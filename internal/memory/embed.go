package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// Embeddings are OPTIONAL and local-first. When POLARIS_EMBED_MODEL is set (and
// a base URL is resolvable -- POLARIS_EMBED_URL, else the existing
// POLARIS_LOCAL_LLM_URL), memory upgrades from term-overlap to SEMANTIC (cosine)
// retrieval against an OpenAI-compatible /v1/embeddings endpoint (ollama /
// LM Studio / llama.cpp / vLLM). When unset or unreachable, retrieval degrades
// cleanly to term-overlap -- no hard dependency, nothing leaves the machine.
// Consistent with the internal/llm `local` provider doctrine: shelled/HTTP
// stdlib only, no provider SDK.

func embedURL() string {
	if u := strings.TrimRight(os.Getenv("POLARIS_EMBED_URL"), "/"); u != "" {
		return u
	}
	return strings.TrimRight(os.Getenv("POLARIS_LOCAL_LLM_URL"), "/")
}

func embedModel() string { return os.Getenv("POLARIS_EMBED_MODEL") }

func embedKey() string {
	if k := os.Getenv("POLARIS_EMBED_KEY"); k != "" {
		return k
	}
	return os.Getenv("POLARIS_LOCAL_LLM_KEY")
}

// EmbedAvailable reports whether semantic retrieval is configured (an embedding
// model name + a resolvable base URL). Cheap env check, no network.
func EmbedAvailable() bool {
	return embedModel() != "" && embedURL() != ""
}

// embedFn is the embedding backend, indirected so tests exercise the semantic
// ranking without a network. Production points at the OpenAI-compatible server.
var embedFn = embedRemote

// Embed returns the vector for text via the configured endpoint.
func Embed(ctx context.Context, text string) ([]float32, error) { return embedFn(ctx, text) }

func embedRemote(ctx context.Context, text string) ([]float32, error) {
	base := embedURL()
	if base == "" || embedModel() == "" {
		return nil, errors.New("memory: embeddings not configured")
	}
	body, _ := json.Marshal(map[string]any{"model": embedModel(), "input": text})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if k := embedKey(); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("memory: embeddings http %d", resp.StatusCode)
	}
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 || len(out.Data[0].Embedding) == 0 {
		return nil, errors.New("memory: empty embedding response")
	}
	return out.Data[0].Embedding, nil
}
