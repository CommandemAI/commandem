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
	for _, f := range []string{"rename", "template", "set", "validate", "source", "compile"} {
		if v, _ := cmd.Flags().GetString(f); v != "" {
			fmt.Fprintf(os.Stderr, "commandem: --shared supports list, --create, --show, --edit and --delete only (not --%s).\n", f)
			return 2
		}
	}
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: --shared takes no project pattern; the library is listed in every project.")
		return 2
	}
	dir := sharedAgentsDir()
	if raw, _ := cmd.Flags().GetString("show"); raw != "" {
		return showSharedAgent(raw, asJSON)
	}
	if raw, _ := cmd.Flags().GetString("edit"); raw != "" {
		return editSharedAgent(cmd, raw, asJSON)
	}
	if raw, _ := cmd.Flags().GetString("delete"); raw != "" {
		return deleteSharedAgent(cmd, raw, asJSON)
	}
	if raw, _ := cmd.Flags().GetString("create"); raw != "" {
		// Same floor as --edit and --delete: an unattended run may not author
		// a persona that every project then lists.
		if agentDefSelfGateRefused("--shared --create") {
			return 1
		}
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

// findSharedAgent resolves a name (file stem or frontmatter name, case
// insensitive) to a file inside the shared library only. It never looks at a
// project's .claude/agents, and the match comes from the library listing, so a
// crafted name cannot escape the directory.
func findSharedAgent(rawName string) (agentFile, error) {
	files, err := loadAgentFilesDir(sharedAgentsDir())
	if err != nil {
		return agentFile{}, err
	}
	slug := normalizeAgentName(rawName)
	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f.Path), ".md")
		if strings.EqualFold(f.Name, rawName) || strings.EqualFold(f.Name, slug) || (slug != "" && strings.EqualFold(stem, slug)) {
			return f, nil
		}
	}
	return agentFile{}, fmt.Errorf("no shared agent %q found in %s", rawName, sharedAgentsDir())
}

type sharedAgentDetail struct {
	agentFile
	Instructions string `json:"instructions"`
}

func showSharedAgent(rawName string, asJSON bool) int {
	a, err := findSharedAgent(rawName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	raw, err := os.ReadFile(a.Path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", a.Path, err)
		return 1
	}
	body := bodyAfterFrontmatter(string(raw))
	if asJSON {
		return emitJSON(map[string]sharedAgentDetail{"shared_agent": {agentFile: a, Instructions: body}})
	}
	fmt.Print(body)
	return 0
}

func editSharedAgent(cmd *cobra.Command, rawName string, asJSON bool) int {
	if agentDefSelfGateRefused("--shared --edit") {
		return 1
	}
	a, err := findSharedAgent(rawName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	raw, err := os.ReadFile(a.Path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", a.Path, err)
		return 1
	}
	content := applyAgentEditFlags(cmd, string(raw))
	if err := store.WriteAtomic(a.Path, []byte(content), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", a.Path, err)
		return 1
	}
	if asJSON {
		updated := parseAgentFrontmatter(a.Path, []byte(content))
		return emitJSON(map[string]agentFile{"shared_agent": updated})
	}
	fmt.Printf("Updated shared agent %q.\n", a.Name)
	return 0
}

// deleteSharedAgent removes one library file. It prompts unless --yes; with
// --json there is no prompt channel, so --yes is required.
func deleteSharedAgent(cmd *cobra.Command, rawName string, asJSON bool) int {
	if agentDefSelfGateRefused("--shared --delete") {
		return 1
	}
	a, err := findSharedAgent(rawName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	yes, _ := cmd.Flags().GetBool("yes")
	if !yes {
		if asJSON {
			fmt.Fprintln(os.Stderr, "commandem: --shared --delete --json needs --yes (no prompt in machine mode).")
			return 2
		}
		fmt.Printf("Delete shared agent %q (%s)? Projects that use it lose it. [y/N] ", a.Name, a.Path)
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 1
		}
	}
	if err := os.Remove(a.Path); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: delete %s: %v\n", a.Path, err)
		return 1
	}
	if asJSON {
		return emitJSON(map[string]agentFile{"deleted_shared_agent": a})
	}
	fmt.Printf("Deleted shared agent %q.\n", a.Name)
	return 0
}
