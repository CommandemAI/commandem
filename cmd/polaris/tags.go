package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/registry"
)

// filterByTag returns only projects whose Tags contain tag
// (case-insensitive). An empty tag returns the original slice unchanged.
func filterByTag(projects []project.Project, tag string) []project.Project {
	if tag == "" {
		return projects
	}
	lower := strings.ToLower(tag)
	var out []project.Project
	for _, p := range projects {
		for _, t := range p.Tags {
			if strings.ToLower(t) == lower {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// filterConfigsByTag returns only configs whose Tags contain tag
// (case-insensitive). An empty tag returns the original slice unchanged.
func filterConfigsByTag(configs []registry.ProjectConfig, tag string) []registry.ProjectConfig {
	if tag == "" {
		return configs
	}
	lower := strings.ToLower(tag)
	var out []registry.ProjectConfig
	for _, c := range configs {
		for _, t := range c.Tags {
			if strings.ToLower(t) == lower {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// tagCount is one entry in the `polaris tags` output.
type tagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// cmdTags lists all tags in use across registered projects with counts.
func cmdTags(args []string) int {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Println("No projects in the polaris registry.")
		return 0
	}

	counts := map[string]int{}
	for _, c := range configs {
		for _, t := range c.Tags {
			counts[t]++
		}
	}
	if len(counts) == 0 {
		fmt.Println("No tags defined. Add `tags = [\"...\"]` to a project's polaris.toml.")
		return 0
	}

	// Sort alphabetically by tag name.
	tags := make([]tagCount, 0, len(counts))
	for t, n := range counts {
		tags = append(tags, tagCount{Tag: t, Count: n})
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i].Tag < tags[j].Tag })

	fmt.Printf("Tags across %d projects:\n\n", len(configs))
	for _, tc := range tags {
		noun := "projects"
		if tc.Count == 1 {
			noun = "project"
		}
		fmt.Printf("  %-20s (%d %s)\n", tc.Tag, tc.Count, noun)
	}
	return 0
}
