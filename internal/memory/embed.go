package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Embeddings are OPTIONAL and local-first. When COMMANDEM_EMBED_MODEL is set (and
// a base URL is resolvable -- COMMANDEM_EMBED_URL, else the existing
// COMMANDEM_LOCAL_LLM_URL), memory upgrades from term-overlap to SEMANTIC (cosine)
// retrieval against an OpenAI-compatible /v1/embeddings endpoint (ollama /
// LM Studio / llama.cpp / vLLM). When unset or unreachable, retrieval degrades
// cleanly to term-overlap -- no hard dependency, nothing leaves the machine.
// Consistent with the internal/llm `local` provider doctrine: shelled/HTTP
// stdlib only, no provider SDK.

func embedURL() string {
	if u := strings.TrimRight(os.Getenv("COMMANDEM_EMBED_URL"), "/"); u != "" {
		return u
	}
	return strings.TrimRight(os.Getenv("COMMANDEM_LOCAL_LLM_URL"), "/")
}

func embedModel() string { return os.Getenv("COMMANDEM_EMBED_MODEL") }

// embedBackend resolves which embedding backend is active:
//   - "apple": COMMANDEM_EMBED_MODEL=apple AND the on-device polaris-embed helper
//     is installed (Apple Natural Language embeddings -- no server, no network).
//   - "remote": any other non-empty model name AND a base URL (the OpenAI-
//     compatible /v1/embeddings path -- ollama / LM Studio / vLLM).
//   - "": not configured -> callers degrade to term-overlap.
//
// It is EXPLICIT (no auto-detection): an empty COMMANDEM_EMBED_MODEL means
// "off", preserving the long-standing contract that unconfigured == term-overlap.
func embedBackend() string {
	switch strings.ToLower(strings.TrimSpace(embedModel())) {
	case "":
		return ""
	case "apple":
		if appleHelperPath() != "" {
			return "apple"
		}
		return "" // requested but the helper isn't installed: degrade cleanly
	default:
		if embedURL() != "" {
			return "remote"
		}
		return ""
	}
}

// appleHelperPath locates the polaris-embed helper: an explicit
// COMMANDEM_EMBED_HELPER, else next to the running binary (where build.sh installs
// it, ~/go/bin), else anywhere on PATH. "" if not found.
func appleHelperPath() string {
	if p := strings.TrimSpace(os.Getenv("COMMANDEM_EMBED_HELPER")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// Prefer the renamed helper; fall back to the legacy name so a not-yet-
	// rebuilt install (still ~/go/bin/polaris-embed) keeps working.
	for _, name := range []string{"commandem-embed", "polaris-embed"} {
		if exe, err := os.Executable(); err == nil {
			cand := filepath.Join(filepath.Dir(exe), name)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// embedApple shells the on-device helper: write the text on stdin, read a JSON
// float array on stdout. The first call may block while the model assets load,
// so the timeout is generous.
func embedApple(ctx context.Context, text string) ([]float32, error) {
	helper := appleHelperPath()
	if helper == "" {
		return nil, errors.New("memory: polaris-embed helper not found")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper)
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("memory: polaris-embed: %w", err)
	}
	var vec []float32
	if err := json.Unmarshal(bytes.TrimSpace(out), &vec); err != nil {
		return nil, fmt.Errorf("memory: polaris-embed bad output: %w", err)
	}
	if len(vec) == 0 {
		return nil, errors.New("memory: polaris-embed empty vector")
	}
	return vec, nil
}

func embedKey() string {
	if k := os.Getenv("COMMANDEM_EMBED_KEY"); k != "" {
		return k
	}
	return os.Getenv("COMMANDEM_LOCAL_LLM_KEY")
}

// EmbedAvailable reports whether semantic retrieval is configured: either the
// Apple on-device helper (COMMANDEM_EMBED_MODEL=apple) or a remote OpenAI-
// compatible endpoint (a model name + base URL). Cheap, no network.
func EmbedAvailable() bool {
	return embedBackend() != ""
}

// embedFn is the embedding backend, indirected so tests exercise the semantic
// ranking without a network. Production dispatches by embedBackend().
var embedFn = embedDispatch

// embedDispatch routes to the active backend (Apple helper or remote server).
func embedDispatch(ctx context.Context, text string) ([]float32, error) {
	switch embedBackend() {
	case "apple":
		return embedApple(ctx, text)
	case "remote":
		return embedRemote(ctx, text)
	default:
		return nil, errors.New("memory: embeddings not configured")
	}
}

// Embed returns the vector for text via the configured backend.
func Embed(ctx context.Context, text string) ([]float32, error) {
	vector, _, err := EmbedWithSpace(ctx, text)
	return vector, err
}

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
