package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdTag edits a single project's tags in the registry index (the
// editable filter labels). `commandem tags` (plural) lists tags in use;
// this (singular) mutates one project's set. Subcommands mirror group's.
func cmdTag(args []string) int {
	if len(args) == 0 {
		tagUsage(os.Stderr)
		return 2
	}
	rest := args[1:]
	switch args[0] {
	case "add":
		return tagAddRemoveSet(rest, "add")
	case "rm", "remove":
		return tagAddRemoveSet(rest, "rm")
	case "set":
		return tagAddRemoveSet(rest, "set")
	case "-h", "--help", "help":
		tagUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown tag subcommand %q\n", args[0])
		tagUsage(os.Stderr)
		return 2
	}
}

func tagUsage(w *os.File) {
	fmt.Fprint(w, `usage: commandem tag <subcommand>

  commandem tag add <project> <tag...>   add tags (union with existing)
  commandem tag rm  <project> <tag...>   remove tags
  commandem tag set <project> [tag...]   replace the project's tag set (none = clear)

The registry index is edited in place. For tags that survive a
`+"`commandem add`"+` re-sync, also set them in the project's commandem.toml.
`)
}

// tagAddRemoveSet resolves the project, computes the new tag list per
// mode, and rewrites it. set with no tags clears them.
func tagAddRemoveSet(args []string, mode string) int {
	if len(args) < 1 || (mode != "set" && len(args) < 2) {
		fmt.Fprintf(os.Stderr, "commandem: usage: commandem tag %s <project> <tag...>\n", mode)
		return 2
	}
	proj, code := resolveProject(args[0])
	if proj == nil {
		return code
	}
	cur := currentTags(proj.Name)
	want := args[1:]

	var final []string
	switch mode {
	case "set":
		final = want // UpdateTags de-dupes + trims
	case "add":
		final = append(append([]string{}, cur...), want...)
	case "rm":
		drop := map[string]bool{}
		for _, t := range want {
			drop[strings.ToLower(strings.TrimSpace(t))] = true
		}
		for _, t := range cur {
			if !drop[strings.ToLower(t)] {
				final = append(final, t)
			}
		}
	}
	if err := registry.UpdateTags(proj.Name, final); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(final) == 0 {
		fmt.Printf("%s: no tags.\n", proj.Name)
	} else {
		fmt.Printf("%s: %s\n", proj.Name, strings.Join(currentTags(proj.Name), ", "))
	}
	return 0
}

// currentTags reads a project's tags from the registry (empty if absent).
func currentTags(name string) []string {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	for _, c := range configs {
		if c.Name == name {
			return c.Tags
		}
	}
	return nil
}
