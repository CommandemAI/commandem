package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentspec"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

// claudePinDrift compares the exact claude model IDs pinned in
// internal/agentspec against the CLI's own catalog cache entries. stale are
// pinned IDs the cache no longer lists at all; unpinned are CURRENT ("main")
// cache IDs the pin list lacks. Pure: no I/O, no network.
func claudePinDrift(pinned []string, entries []claudesrc.ModelEntry) (stale, unpinned []string) {
	inCache := map[string]bool{}
	for _, e := range entries {
		inCache[e.ID] = true
	}
	isPinned := map[string]bool{}
	for _, id := range pinned {
		isPinned[id] = true
		if !inCache[id] {
			stale = append(stale, id)
		}
	}
	for _, e := range entries {
		if e.Section == "main" && !isPinned[e.ID] {
			unpinned = append(unpinned, e.ID)
		}
	}
	sort.Strings(stale)
	sort.Strings(unpinned)
	return stale, unpinned
}

// claudeModelPinsDependency is an informational doctor --deps row. It returns
// ok=false (row omitted) when the cache is absent: nothing to compare. Drift is
// a warn on a non-required row, never a failure.
func claudeModelPinsDependency(entries []claudesrc.ModelEntry) (depCheck, bool) {
	if len(entries) == 0 {
		return depCheck{}, false
	}
	var pinned []string
	if spec, ok := agentspec.Lookup("claude"); ok {
		for _, o := range spec.Models.Static {
			if strings.HasPrefix(o.ID, "claude-") {
				pinned = append(pinned, o.ID)
			}
		}
	}
	stale, unpinned := claudePinDrift(pinned, entries)
	if len(stale) == 0 && len(unpinned) == 0 {
		return dep("claude-model-pins", depOK, false, "pinned IDs match Claude Code's model cache", ""), true
	}
	var parts []string
	if len(unpinned) > 0 {
		parts = append(parts, "in cache but not pinned: "+strings.Join(unpinned, ", "))
	}
	if len(stale) > 0 {
		parts = append(parts, "pinned but not in cache: "+strings.Join(stale, ", "))
	}
	return dep("claude-model-pins", depWarn, false,
		fmt.Sprintf("pinned model IDs differ from Claude Code's cache (%s)", strings.Join(parts, "; ")),
		"update the exact pins in internal/agentspec/spec.go (informational; nothing is broken)"), true
}
