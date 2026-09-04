package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// cmdWorkspace manages purpose-scoped workspaces: a named project set that, while
// ACTIVE, scopes every view (status, sidebar, stream, menubar, web) to its
// members -- "a new instance for a specific purpose, only its projects visible"
// without a separate registry. The scoping is enforced centrally in
// snapshot.Fetch; --all-workspaces (a root flag) bypasses it.
//
//	commandem workspace                 list workspaces (* = active)
//	commandem workspace use <name>      activate (no name / --clear = deactivate)
//	commandem workspace new <name> [project...]   create (--smartgroup, --scope-memory)
//	commandem workspace add <name> <project...>   add projects
//	commandem workspace drop <name> <project...>  remove projects
//	commandem workspace rm <name>       delete the workspace
func cmdWorkspace(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	clear, _ := cmd.Flags().GetBool("clear")
	smart, _ := cmd.Flags().GetString("smartgroup")
	scopeMem, _ := cmd.Flags().GetBool("scope-memory")

	action := ""
	if len(args) > 0 {
		action = strings.ToLower(args[0])
	}

	switch action {
	case "", "ls", "list":
		return workspaceList(jsonOut)

	case "use", "switch":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		if clear {
			name = ""
		}
		if err := workspace.SetActive(name); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if name == "" {
			fmt.Println("Workspace cleared -- all projects visible.")
		} else {
			fmt.Printf("Active workspace: %s\n", name)
		}
		return 0

	case "new", "create":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: workspace new <name> [project...]")
			return 2
		}
		w := workspace.Workspace{Name: args[1], Projects: dedupeArgs(args[2:]), Smartgroup: strings.TrimSpace(smart), ScopeMemory: scopeMem}
		if len(w.Projects) == 0 && w.Smartgroup == "" {
			fmt.Fprintln(os.Stderr, "commandem: a workspace needs at least one project or a --smartgroup expression.")
			return 2
		}
		if err := workspace.Create(w); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("Created workspace %q (%d project(s)%s). `commandem workspace use %s` to activate.\n",
			w.Name, len(w.Projects), smartNote(w.Smartgroup), w.Name)
		return 0

	case "rm", "delete":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: workspace rm <name>")
			return 2
		}
		if err := workspace.Delete(args[1]); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("Deleted workspace %q.\n", args[1])
		return 0

	case "add":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "commandem: workspace add <name> <project...>")
			return 2
		}
		for _, p := range args[2:] {
			if err := workspace.AddProject(args[1], p); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		}
		fmt.Printf("Added %d project(s) to %q.\n", len(args)-2, args[1])
		return 0

	case "drop", "remove":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "commandem: workspace drop <name> <project...>")
			return 2
		}
		for _, p := range args[2:] {
			if err := workspace.RemoveProject(args[1], p); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		}
		fmt.Printf("Removed %d project(s) from %q.\n", len(args)-2, args[1])
		return 0

	case "export":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: workspace export <name> [--output file] [--no-memory]")
			return 2
		}
		output, _ := cmd.Flags().GetString("output")
		noMem, _ := cmd.Flags().GetBool("no-memory")
		return workspaceExport(args[1], output, !noMem, jsonOut)

	case "import":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: workspace import <bundle.json>")
			return 2
		}
		return workspaceImport(args[1], jsonOut)

	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown workspace action %q (use ls|use|new|add|drop|rm|export|import).\n", action)
		return 2
	}
}

func workspaceList(jsonOut bool) int {
	ws, active, err := workspace.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"workspaces": ws, "active": active})
	}
	if len(ws) == 0 {
		fmt.Println("No workspaces yet. `commandem workspace new <name> <project...>` to create one.")
		return 0
	}
	for _, w := range ws {
		mark := "  "
		if strings.EqualFold(w.Name, active) {
			mark = "* "
		}
		detail := fmt.Sprintf("%d project(s)", len(w.Projects))
		if w.Smartgroup != "" {
			detail += ", smartgroup: " + w.Smartgroup
		}
		if w.ScopeMemory {
			detail += ", scoped-memory"
		}
		fmt.Printf("%s%-20s %s\n", mark, w.Name, detail)
	}
	if active != "" {
		fmt.Printf("\nActive: %s (only its projects are visible; --all-workspaces to bypass).\n", active)
	}
	return 0
}

func smartNote(expr string) string {
	if expr == "" {
		return ""
	}
	return ", smartgroup " + expr
}

// workspaceScopeConfigs narrows a fleet-BROADCAST target set to the ACTIVE
// workspace's explicit members (respecting --all-workspaces / COMMANDEM_WORKSPACE
// via workspace.MemberNames). Returns configs unchanged when no workspace is
// active. So `search`, `exec --all`, `orchestrate --all`, and `repos` default to
// the active workspace instead of the whole registry -- the "only related
// projects, everywhere" guarantee for the broadcast verbs too, with
// --all-workspaces to break out. HONEST SCOPE: explicit members only -- a
// smartgroup-DEFINED workspace can't be resolved here (the config layer has no
// attention facts); such a workspace scopes the VIEW surfaces but not these
// broadcast verbs. Deliberate selectors (an explicit --projects list, a single
// <pattern>) are never scoped -- naming a project IS the intent.
func workspaceScopeConfigs(configs []registry.ProjectConfig) []registry.ProjectConfig {
	members := workspace.MemberNames()
	if members == nil {
		return configs
	}
	out := make([]registry.ProjectConfig, 0, len(configs))
	for _, c := range configs {
		if members[c.Name] {
			out = append(out, c)
		}
	}
	return out
}

func dedupeArgs(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}
