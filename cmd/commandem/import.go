package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

// importCandidate is a project discovered in agent history, merged across every
// agent (claude / codex / gemini) that ran in that working_dir.
type importCandidate struct {
	WorkingDir   string   `json:"working_dir"`
	SessionCount int      `json:"session_count"`
	Agents       []string `json:"agents"`
}

// cmdImport bootstraps commandem from your EXISTING agent history: every project
// you've used a coding agent in -- claude (~/.claude/projects), codex
// (~/.codex/sessions), or gemini (~/.gemini) -- is discovered by its real
// working_dir and registered, no manual `add` per project. The lowest-friction
// on-ramp: install commandem, run `commandem import --apply`, and every project +
// its (now cross-agent) conversation graph is there.
//
// Dry-run-first (registry-writing): plain `import` lists what it would add;
// --apply registers them (observe-only entries -- no in-repo commandem.toml is
// written into your repos; `commandem init <p>` later if you want the full
// contract).
func cmdImport(cmd *cobra.Command, _ []string) int {
	apply, _ := cmd.Flags().GetBool("apply")
	jsonOut, _ := cmd.Flags().GetBool("json")

	// Merge discovery across every agent by working_dir.
	merged := map[string]*importCandidate{}
	add := func(wd string, n int, agent string) {
		wd = filepath.Clean(wd)
		c := merged[wd]
		if c == nil {
			c = &importCandidate{WorkingDir: wd}
			merged[wd] = c
		}
		c.SessionCount += n
		if !containsStr(c.Agents, agent) {
			c.Agents = append(c.Agents, agent)
		}
	}
	if discovered, err := claude.DiscoverProjects(); err == nil {
		for _, d := range discovered {
			add(d.WorkingDir, d.SessionCount, "claude")
		}
	}
	for _, d := range codex.DiscoverProjects() {
		add(d.WorkingDir, d.SessionCount, "codex")
	}
	for _, d := range gemini.DiscoverProjects() {
		add(d.WorkingDir, d.SessionCount, "gemini")
	}

	// Skip working_dirs already registered.
	existing := map[string]bool{}
	if cfgs, lerr := registry.Load(); lerr == nil {
		for _, c := range cfgs {
			existing[filepath.Clean(c.WorkingDir)] = true
		}
	}
	var candidates []importCandidate
	for wd, c := range merged {
		if existing[wd] {
			continue
		}
		sort.Strings(c.Agents)
		candidates = append(candidates, *c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].SessionCount > candidates[j].SessionCount
	})

	if jsonOut {
		if candidates == nil {
			candidates = []importCandidate{}
		}
		return emitJSON(map[string]any{"candidates": candidates, "applied": apply})
	}

	if len(candidates) == 0 {
		fmt.Println("commandem: nothing to import — every project you've used an agent in is already registered.")
		return 0
	}

	fmt.Printf("commandem: found %d project(s) from your agent history not yet in commandem:\n", len(candidates))
	for _, c := range candidates {
		fmt.Printf("  %-32s  %d session(s)  [%s]  %s\n",
			filepath.Base(c.WorkingDir), c.SessionCount, strings.Join(c.Agents, "/"), c.WorkingDir)
	}

	if !apply {
		fmt.Println("\ncommandem: dry run. Re-run with `commandem import --apply` to register them.")
		return 0
	}

	added := 0
	for _, c := range candidates {
		if _, rerr := registry.Register(registry.ProjectConfig{
			Name:       filepath.Base(c.WorkingDir),
			WorkingDir: c.WorkingDir,
		}); rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem:   skip %s: %v\n", filepath.Base(c.WorkingDir), rerr)
			continue
		}
		added++
	}
	fmt.Printf("\ncommandem: imported %d project(s). `commandem status` now includes them;\n", added)
	fmt.Println("commandem: `commandem sessions --graph <project>` shows each one's (cross-agent) conversation graph,")
	fmt.Println("commandem: and `commandem remember <project> --import --execute` mines its lessons into memory.")
	return 0
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
