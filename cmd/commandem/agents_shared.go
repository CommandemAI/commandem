package main

// The shared persona library: <support>/agents/*.md, same file format as a
// project's .claude/agents. It is a fleet-level scope beside the per-project
// one. Project files win by name and are never moved; the default `agents`
// listing never includes shared rows (its --json shape is frozen), only
// `--with-shared` does, and `--shared` addresses the library itself.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func sharedAgentsDir() string { return support.Path("agents") }

// mergeSharedAgents appends the shared library's agents whose name (case
// insensitive) no project agent uses, marked source "shared" and read-only
// (write paths through a project never see them). An unreadable library
// leaves the project rows as they were.
func mergeSharedAgents(project []agentFile) []agentFile {
	shared, err := loadAgentFilesDir(sharedAgentsDir())
	if err != nil {
		return project
	}
	taken := make(map[string]bool, len(project))
	for _, a := range project {
		taken[strings.ToLower(a.Name)] = true
	}
	for _, a := range shared {
		if taken[strings.ToLower(a.Name)] {
			continue
		}
		a.Source, a.ReadOnly = "shared", true
		project = append(project, a)
	}
	return project
}

type agentsSharedListing struct {
	Dir    string      `json:"dir"`
	Agents []agentFile `json:"agents"`
}

// cmdAgentsShared handles `agents --shared`: list, or --create into the library.
func cmdAgentsShared(cmd *cobra.Command, args []string, asJSON bool) int {
	for _, f := range []string{"rename", "show", "edit", "delete", "template", "set", "validate", "source", "compile"} {
		if v, _ := cmd.Flags().GetString(f); v != "" {
			fmt.Fprintf(os.Stderr, "commandem: --shared supports listing and --create only (not --%s).\n", f)
			return 2
		}
	}
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: --shared takes no project pattern; the library is shared by every project.")
		return 2
	}
	dir := sharedAgentsDir()
	if raw, _ := cmd.Flags().GetString("create"); raw != "" {
		name := normalizeAgentName(raw)
		if name == "" {
			fmt.Fprintf(os.Stderr, "commandem: %q is not a usable agent name (need letters/digits).\n", raw)
			return 2
		}
		path := filepath.Join(dir, name+".md")
		if _, err := os.Lstat(path); err == nil {
			fmt.Fprintf(os.Stderr, "commandem: a shared agent named %q already exists in %s.\n", name, dir)
			return 1
		}
		description, _ := cmd.Flags().GetString("description")
		model, _ := cmd.Flags().GetString("model")
		toolsRaw, _ := cmd.Flags().GetString("tools")
		instructions, _ := cmd.Flags().GetString("instructions")
		content := buildAgentMarkdown(name, description, model, splitTools(toolsRaw), instructions)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: create %s: %v\n", dir, err)
			return 1
		}
		if err := store.WriteAtomic(path, []byte(content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", path, err)
			return 1
		}
		fmt.Printf("Created shared agent %q (every project can list it with `agents <project> --with-shared`).\n", name)
		return 0
	}
	files, err := loadAgentFilesDir(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if files == nil {
		files = []agentFile{}
	}
	if asJSON {
		return emitJSON(map[string]agentsSharedListing{"shared_agents": {Dir: dir, Agents: files}})
	}
	fmt.Printf("Shared personas (%s)\n", dir)
	if len(files) == 0 {
		fmt.Println("  none yet; create one with `commandem agents --shared --create <name>`")
	}
	for _, a := range files {
		fmt.Printf("  %s  %s\n", a.Name, a.Description)
	}
	return 0
}
