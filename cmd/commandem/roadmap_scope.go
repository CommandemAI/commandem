package main

import (
	"fmt"
	"io"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// roadmapVisibleProjectNames applies the same scope to the planning links as
// to Mission/campaign cards, including projects that have experiments but no
// Missions. An explicit empty set fails closed on a registry read error.
// The lifecycle collector's underlying alias/read policy remains unchanged.
func roadmapVisibleProjectNames(opts roadmap.Options) map[string]bool {
	names := map[string]bool{}
	configs, err := registry.Load()
	if err != nil {
		return names
	}
	visible, _ := roadmap.SelectProjects(configs, opts)
	for _, c := range visible {
		names[c.Name] = true
	}
	return names
}

func printRoadmapWorkbenchNote(w io.Writer, hidden int) {
	if hidden > 0 {
		fmt.Fprintf(w, "%d agent-workbench lane(s) hidden (--include-workbenches to show).\n", hidden)
	}
}
