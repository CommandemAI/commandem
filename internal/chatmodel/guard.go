// Package chatmodel decides which model id a chat start may pass to an agent.
// A Claude start never receives another agent's model id.
package chatmodel

import (
	"fmt"
	"io"
	"strings"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Catalog is an injected Claude model catalog. Loaded is false when the
// caller could not read one. IDs are the aliases and exact ids that catalog
// admits, the same set `commandem model --agent claude` lists.
type Catalog struct {
	Loaded bool
	IDs    []string
}

// StartModel returns the model id to pass into a chat start, plus a stderr
// notice when a Claude start drops a foreign id.
//
// agent "" and "claude" are Claude. Any other agent is unchanged. Empty and
// "default" stay as given (both mean Claude's own default). A kept id is
// returned unchanged. A rejected id becomes "" so the start uses that default.
func StartModel(agent, requested string, catalog Catalog) (string, string) {
	if agent != "" && agent != "claude" {
		return requested, ""
	}
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" || trimmed == "default" {
		return requested, ""
	}
	if claudeModelAllowed(trimmed, catalog) {
		return requested, ""
	}
	return "", fmt.Sprintf("commandem: model %q is not a Claude model; the Claude default is used.", trimmed)
}

// claudeModelAllowed reports whether id may be passed to a Claude start.
// Static aliases and claude-* ids stay allowed when no catalog is loaded, so a
// missing cache cannot drop opus, opusplan, sonnet[1m], or claude-sonnet-5-5.
// Prefixes that belong to another agent are rejected even if a catalog lists them.
func claudeModelAllowed(id string, catalog Catalog) bool {
	if foreignAgentModel(id) {
		return false
	}
	switch strings.ToLower(id) {
	case "opus", "sonnet", "haiku", "fable", "best", "opusplan",
		"sonnet[1m]", "opus[1m]", "fable[1m]":
		return true
	}
	if strings.HasPrefix(strings.ToLower(id), "claude-") {
		return true
	}
	if !catalog.Loaded {
		return false
	}
	for _, admitted := range catalog.IDs {
		if strings.EqualFold(strings.TrimSpace(admitted), id) {
			return true
		}
	}
	return false
}

func foreignAgentModel(id string) bool {
	lower := strings.ToLower(strings.TrimSpace(id))
	return strings.HasPrefix(lower, "gemini") ||
		strings.HasPrefix(lower, "gpt-") ||
		strings.HasPrefix(lower, "grok") ||
		strings.HasPrefix(lower, "codex")
}

// Apply runs StartModel and writes one notice line when a Claude start drops
// a model. configDir is the Claude config root (the account home). An
// unreadable catalog still rejects ids that are not Claude's.
func Apply(w io.Writer, agent, requested, configDir string) string {
	if agent != "" && agent != "claude" {
		return requested
	}
	model, notice := StartModel(agent, requested, Load(configDir))
	if notice != "" && w != nil {
		fmt.Fprintln(w, notice)
	}
	return model
}

// Load reads Claude's on-disk model catalog. It does not run a CLI. A missing
// or unreadable catalog is Catalog{Loaded: false}, not an error.
func Load(configDir string) Catalog {
	cat, err := claude.ModelsAt(configDir)
	if err != nil {
		return Catalog{}
	}
	ids := catalogIDs(cat)
	if len(ids) == 0 {
		return Catalog{}
	}
	return Catalog{Loaded: true, IDs: ids}
}

func catalogIDs(cat claude.ModelCatalog) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := strings.ToLower(id)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, id)
	}
	for _, id := range cat.Models {
		add(id)
	}
	for _, entry := range cat.Entries {
		add(entry.ID)
		add(entry.Alias)
	}
	for alias, target := range cat.AliasTargets {
		add(alias)
		add(target.ID)
	}
	for alias, target := range cat.ProviderAliasTargets {
		add(alias)
		add(target.Default)
		for _, id := range target.PerProvider {
			add(id)
		}
	}
	return out
}
