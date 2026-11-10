package claude

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Models reads Claude Code's OWN local model catalog cache, the same file
// the installed CLI refreshes on launch and reads to populate its own
// /model picker. A prior hard-coded short_name/effort-tier list (sonnet /
// opus / haiku, low / medium / high) is what the phone's chat composer
// synced against, and it silently went stale the moment a real session ran
// a model or effort tier outside that set (e.g. Fable, or the xhigh/max
// effort tiers Opus 5.5 / Sonnet 5.5 already ship): the phone's picker
// couldn't offer the real choice, and more importantly `commandem web`'s
// own POST /api/chat validation rejected a tier it didn't recognize --
// so CONTINUING a desktop session on its own model/effort could 400. This
// mirrors the sibling internal/sources/codex/models.go pattern: stdlib
// JSON, a missing/unparsable cache is a normal empty catalog (never an
// error that would break chat), and the caller supplies a static fallback.
func Models() (ModelCatalog, error) { return ModelsAt("") }

// ModelCatalog is the subset of Claude Code's model-catalog cache the phone
// composer and the mobile web surface need: the CURRENT ("main" section,
// not a retired "overflow" generation) model short names, in the catalog's
// own display order, plus each one's effort tiers (also catalog-ordered).
type ModelCatalog struct {
	FetchedAt int64
	// Models is the ordered list of distinct, lowercased short names
	// ("opus", "fable", "sonnet", "haiku", ...) -- the alias form
	// `claude --model` accepts and the id the chat composer already sends.
	Models []string
	// Efforts maps a short name to its distinct effort-tier ids.
	Efforts map[string][]string
	// Entries retains every catalog row (main AND overflow) in catalog order.
	// AliasTargets below carries default resolution; row aliases can repeat
	// across generations. Models/Efforts keep their main-section-only meaning.
	Entries []ModelEntry
	// AliasTargets resolves the catalog's default provider targets. Explicit
	// provider_alias_targets take precedence over row short names; an older
	// catalog without a mapping can still identify aliases from its main rows.
	AliasTargets map[string]ModelAliasTarget
	// ProviderAliasTargets retains provider-specific overrides. The default
	// resolution above is catalog metadata, not proof of a live session's model.
	ProviderAliasTargets map[string]ProviderAliasTarget
}

type ModelAliasTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ProviderAliasTarget struct {
	Default     string            `json:"default,omitempty"`
	PerProvider map[string]string `json:"per_provider,omitempty"`
}

// ModelEntry is one row of Claude Code's own model catalog.
type ModelEntry struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Alias   string   `json:"alias"`
	Section string   `json:"section"`
	Efforts []string `json:"efforts,omitempty"`
}

// ModelsAt reads the catalog from one explicit Claude config root (empty
// root resolves via CLAUDE_CONFIG_DIR / the user's home, like the sibling
// projectsRootAt / StatsCachePathAt helpers in this package).
func ModelsAt(configDir string) (ModelCatalog, error) {
	root, err := claudeConfigDirAt(configDir)
	if err != nil {
		return ModelCatalog{}, err
	}
	dir := filepath.Join(root, "cache", "model-catalog")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return ModelCatalog{}, nil
	}
	if err != nil {
		return ModelCatalog{}, err
	}
	// The signed "published-*" records (a base64-wrapped release manifest,
	// a different shape entirely) are not what Claude Code actually reads
	// for its own picker; the surface catalog this install uses is any
	// other "*-cc.json" file. A fresh install can hold none yet (empty
	// catalog, no error -- the caller's static fallback applies); more
	// than one is possible across an upgrade, so the newest fetchedAt wins.
	var best ModelCatalog
	var bestFetched int64
	found := false
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, "published-") || !strings.HasSuffix(name, "-cc.json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil {
			continue
		}
		cat, fetchedAt, parseErr := parseModelCatalogFile(data)
		if parseErr != nil {
			continue
		}
		if !found || fetchedAt > bestFetched {
			best, bestFetched, found = cat, fetchedAt, true
		}
	}
	return best, nil
}

type rawModelCatalogFile struct {
	FetchedAt int64 `json:"fetchedAt"`
	Catalog   struct {
		Surface string `json:"surface"`
		Config  struct {
			ProviderAliasTargets map[string]ProviderAliasTarget `json:"provider_alias_targets"`
			Models               []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				ShortName string `json:"short_name"`
				Section   string `json:"section"`
				Thinking  struct {
					Type          string `json:"type"`
					EffortOptions []struct {
						ID string `json:"id"`
					} `json:"effort_options"`
				} `json:"thinking"`
			} `json:"models"`
		} `json:"config"`
	} `json:"catalog"`
}

var errNotClaudeCodeCatalog = errors.New("model catalog file is not a claude-code (cc) surface")

func parseModelCatalogFile(data []byte) (ModelCatalog, int64, error) {
	var raw rawModelCatalogFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return ModelCatalog{}, 0, err
	}
	if raw.Catalog.Surface != "cc" {
		return ModelCatalog{}, 0, errNotClaudeCodeCatalog
	}
	out := ModelCatalog{FetchedAt: raw.FetchedAt, Efforts: map[string][]string{}}
	seen := map[string]bool{}
	for _, m := range raw.Catalog.Config.Models {
		if id := strings.TrimSpace(m.ID); id != "" {
			entry := ModelEntry{ID: id, Name: strings.TrimSpace(m.Name),
				Alias: strings.ToLower(strings.TrimSpace(m.ShortName)), Section: m.Section}
			if m.Thinking.Type == "effort" {
				for _, opt := range m.Thinking.EffortOptions {
					if opt.ID != "" {
						entry.Efforts = append(entry.Efforts, opt.ID)
					}
				}
			}
			out.Entries = append(out.Entries, entry)
		}
		// "overflow" entries are prior-generation models Claude Code still
		// lists under a "more" affordance; "main" is the current-generation
		// set the phone's picker and the session-adoption matcher need.
		if m.Section != "main" {
			continue
		}
		short := strings.ToLower(strings.TrimSpace(m.ShortName))
		if short == "" || seen[short] {
			continue
		}
		seen[short] = true
		out.Models = append(out.Models, short)
		if m.Thinking.Type != "effort" {
			continue
		}
		for _, opt := range m.Thinking.EffortOptions {
			if opt.ID != "" {
				out.Efforts[short] = append(out.Efforts[short], opt.ID)
			}
		}
	}
	out.ProviderAliasTargets = raw.Catalog.Config.ProviderAliasTargets
	out.AliasTargets = resolveModelAliasTargets(out.Entries, out.ProviderAliasTargets)
	return out, raw.FetchedAt, nil
}

func resolveModelAliasTargets(entries []ModelEntry, explicit map[string]ProviderAliasTarget) map[string]ModelAliasTarget {
	byID := make(map[string]ModelEntry)
	resolved := make(map[string]ModelAliasTarget)
	for _, entry := range entries {
		previous, found := byID[entry.ID]
		if !found || previous.Section != "main" && entry.Section == "main" {
			byID[entry.ID] = entry
		}
		if entry.Section == "main" && entry.Alias != "" {
			if _, found := resolved[entry.Alias]; !found {
				resolved[entry.Alias] = ModelAliasTarget{ID: entry.ID, Name: entry.Name}
			}
		}
	}
	for alias, target := range explicit {
		// A provider-only mapping cannot establish a default. In particular,
		// do not fall back to a differently named row or an overflow generation.
		delete(resolved, alias)
		if id := strings.TrimSpace(target.Default); id != "" {
			resolved[alias] = ModelAliasTarget{ID: id, Name: byID[id].Name}
		}
	}
	return resolved
}

// CommonEfforts returns the effort tiers shared by the catalog's models, for
// a caller that needs one flat list (e.g. a synthetic "default" entry with
// no per-model mapping of its own). Every "main" model has shared identical
// tiers in practice; this takes the first non-empty list encountered rather
// than asserting that, so a future divergence degrades to "one model's
// tiers" instead of an error.
func (c ModelCatalog) CommonEfforts() []string {
	for _, short := range c.Models {
		if effs := c.Efforts[short]; len(effs) > 0 {
			return effs
		}
	}
	return nil
}

func claudeConfigDirAt(configDir string) (string, error) {
	if strings.TrimSpace(configDir) != "" {
		if !filepath.IsAbs(configDir) {
			return "", errors.New("CLAUDE_CONFIG_DIR must be absolute")
		}
		return filepath.Clean(configDir), nil
	}
	if configured := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", errors.New("CLAUDE_CONFIG_DIR must be absolute")
		}
		return filepath.Clean(configured), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}
