package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources/claude"
)

// cmdImport bootstraps polaris from your EXISTING claude history: every project
// you've used claude in (a subdir of ~/.claude/projects/) is discovered by its
// real working_dir (read from a session's `cwd`) and registered -- no manual
// `add` per project. The lowest-friction on-ramp: install polaris, run
// `polaris import --apply`, and every project + its conversation graph is there.
//
// Dry-run-first (registry-writing): plain `import` lists what it would add;
// --apply registers them (observe-only entries -- no in-repo polaris.toml is
// written into your repos; `polaris init <p>` later if you want the full
// contract).
func cmdImport(cmd *cobra.Command, _ []string) int {
	apply, _ := cmd.Flags().GetBool("apply")
	jsonOut, _ := cmd.Flags().GetBool("json")

	discovered, err := claude.DiscoverProjects()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	// Skip working_dirs already registered.
	existing := map[string]bool{}
	if cfgs, lerr := registry.Load(); lerr == nil {
		for _, c := range cfgs {
			existing[filepath.Clean(c.WorkingDir)] = true
		}
	}
	var candidates []claude.Discovered
	for _, d := range discovered {
		if !existing[filepath.Clean(d.WorkingDir)] {
			candidates = append(candidates, d)
		}
	}

	if jsonOut {
		if candidates == nil {
			candidates = []claude.Discovered{}
		}
		return emitJSON(map[string]any{"candidates": candidates, "applied": apply})
	}

	if len(candidates) == 0 {
		fmt.Println("polaris: nothing to import — every project you've used claude in is already registered.")
		return 0
	}

	fmt.Printf("polaris: found %d project(s) from your claude history not yet in polaris:\n", len(candidates))
	for _, d := range candidates {
		fmt.Printf("  %-36s  %d session(s)  %s\n",
			filepath.Base(d.WorkingDir), d.SessionCount, d.WorkingDir)
	}

	if !apply {
		fmt.Println("\npolaris: dry run. Re-run with `polaris import --apply` to register them.")
		return 0
	}

	added := 0
	for _, d := range candidates {
		if _, rerr := registry.Register(registry.ProjectConfig{
			Name:       filepath.Base(d.WorkingDir),
			WorkingDir: d.WorkingDir,
		}); rerr != nil {
			fmt.Fprintf(os.Stderr, "polaris:   skip %s: %v\n", filepath.Base(d.WorkingDir), rerr)
			continue
		}
		added++
	}
	fmt.Printf("\npolaris: imported %d project(s). `polaris status` now includes them;\n", added)
	fmt.Println("polaris: `polaris sessions --graph <project>` shows each one's conversation graph,")
	fmt.Println("polaris: and `polaris remember <project> --import --execute` mines its lessons into memory.")
	return 0
}
