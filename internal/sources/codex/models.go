package codex

// Model discovery through the Go-owned boundary (provider-audit finding 7,
// phase 395.4). Codex owns model availability: its CLI maintains
// models_cache.json under CODEX_HOME for the signed-in account, so shipping a
// second catalog would drift. The desktop used to read that file ONCE per
// launch in Swift, which made the list desktop-only and stale until process
// restart; reading it here puts the catalog behind `commandem model --agent
// codex --json`, where every client (desktop, iOS, scripts) shares one
// contract and a re-invocation is a refresh.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// ModelCatalog is the decoded, filtered catalog plus the vendor's own
// freshness stamp (FetchedAt is passed through verbatim; commandem does not
// interpret it, but a consumer showing the list should be able to say how old
// it is -- the usage-contract lesson: freshness is part of the data).
type ModelCatalog struct {
	Models    []string            `json:"models"`
	Efforts   map[string][]string `json:"efforts,omitempty"`
	FetchedAt string              `json:"fetched_at,omitempty"`
}

// modelsCachePath resolves CODEX_HOME the same way sessionsRoot does.
func modelsCachePath() (string, error) {
	return modelsCachePathAt("")
}

func modelsCachePathAt(root string) (string, error) {
	if root == "" {
		root = os.Getenv("CODEX_HOME")
	}
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, ".codex")
	}
	return filepath.Join(root, "models_cache.json"), nil
}

// Models reads Codex's local model catalog. A missing cache is a normal state
// (codex not installed / never run) and returns an empty catalog with no
// error; a MALFORMED cache is an error -- this is a read-only vendor file, so
// it is surfaced, never silently treated as empty (and never rewritten).
// Filtering mirrors the previous Swift reader byte-for-byte: visibility
// "hide" dropped, empty slugs dropped, duplicates dropped order-preserving.
func Models() (ModelCatalog, error) {
	return ModelsAt("")
}

func ModelsAt(home string) (ModelCatalog, error) {
	path, err := modelsCachePathAt(home)
	if err != nil {
		return ModelCatalog{}, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ModelCatalog{}, nil
	}
	if err != nil {
		return ModelCatalog{}, err
	}
	var raw struct {
		FetchedAt string `json:"fetched_at"`
		Models    []struct {
			Slug      string `json:"slug"`
			Reasoning []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return ModelCatalog{}, fmt.Errorf("parse %s: %w", path, err)
	}
	seen := map[string]bool{}
	out := ModelCatalog{FetchedAt: raw.FetchedAt, Efforts: map[string][]string{}}
	for _, m := range raw.Models {
		if m.Slug == "" || m.Visibility == "hide" || seen[m.Slug] {
			continue
		}
		seen[m.Slug] = true
		out.Models = append(out.Models, m.Slug)
		for _, r := range m.Reasoning {
			if r.Effort != "" {
				out.Efforts[m.Slug] = append(out.Efforts[m.Slug], r.Effort)
			}
		}
	}
	return out, nil
}
