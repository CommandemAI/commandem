package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/manifestfix"
	"github.com/CommandemAI/commandem/internal/registry"
)

// manifestProblem is one registered project whose commandem.toml does not
// parse, with the named cause (git conflict markers and their line spans, or a
// TOML line and column) and the fix. Additive: `doctor --json` carries these
// under "manifest_problems".
type manifestProblem struct {
	Project string               `json:"project"`
	Path    string               `json:"path"`
	Kind    string               `json:"kind"`
	Message string               `json:"message"`
	Fix     string               `json:"fix"`
	Regions []manifestfix.Region `json:"regions,omitempty"`
}

// sweepManifestProblems reads each project's manifest once (read-only).
func sweepManifestProblems(projects []registry.ProjectConfig) []manifestProblem {
	out := []manifestProblem{}
	for _, p := range projects {
		path := registry.ManifestPath(p.WorkingDir)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue // a missing manifest is classify()'s finding, not this one
		}
		d := manifestfix.Diagnose(raw)
		if d.Kind == manifestfix.KindOK {
			continue
		}
		out = append(out, manifestProblem{
			Project: p.Name, Path: path, Kind: d.Kind,
			Message: d.Message(filepath.Base(path)),
			Fix:     d.Fix(p.Name, manifestfix.MergeInProgress(p.WorkingDir)),
			Regions: d.Regions,
		})
	}
	return out
}

func printManifestProblems(ps []manifestProblem) {
	if len(ps) == 0 {
		return
	}
	fmt.Println()
	fmt.Println("commandem.toml does not parse (policy falls back to the last-known-good snapshot, or refuses, until repaired):")
	for _, p := range ps {
		fmt.Printf("!  %-26s  %s\n", p.Project, p.Message)
		fmt.Printf("   file: %s\n", p.Path)
		fmt.Printf("   fix:  %s\n", p.Fix)
	}
}
