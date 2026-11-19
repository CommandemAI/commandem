package main

import (
	"encoding/json"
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
//	commandem workspace new <name> [project...]   create (--smartgroup, --theater, --scope-memory)
//	commandem workspace add <name> <project...>   add projects
//	commandem workspace drop <name> <project...>  remove projects
//	commandem workspace rm <name>       delete the workspace
//
// `--theater <name>` (synergy #1 of the 2026-10-29 theater-synergies survey)
// defines a workspace by a registry THEATER (registry.Campaign.Theater)
// instead of (or alongside) an explicit project list: membership is derived
// LIVE from registry.ProjectsInTheater on every read, so a project joining or
// leaving a Campaign in that theater is reflected immediately, with no
// workspace re-save. Mutually exclusive with --smartgroup; an unknown theater
// is refused up front, naming the theaters that actually exist.
func cmdWorkspace(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	clear, _ := cmd.Flags().GetBool("clear")
	smart, _ := cmd.Flags().GetString("smartgroup")
	theater, _ := cmd.Flags().GetString("theater")
	theater = strings.TrimSpace(theater)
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
			return 0
		}
		fmt.Printf("Active workspace: %s\n", name)
		if w, ok := workspace.Get(name); ok && w.Theater != "" {
			printTheaterDisclosure(w.Theater)
		}
		return 0

	case "new", "create":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: workspace new <name> [project...]")
			return 2
		}
		w := workspace.Workspace{Name: args[1], Projects: dedupeArgs(args[2:]), Smartgroup: strings.TrimSpace(smart), Theater: theater, ScopeMemory: scopeMem}
		if len(w.Projects) == 0 && w.Smartgroup == "" && w.Theater == "" {
			fmt.Fprintln(os.Stderr, "commandem: a workspace needs at least one project, a --smartgroup expression, or a --theater.")
			return 2
		}
		if err := workspace.Create(w); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("Created workspace %q (%d project(s)%s%s). `commandem workspace use %s` to activate.\n",
			w.Name, len(w.Projects), smartNote(w.Smartgroup), theaterNote(w.Theater), w.Name)
		if w.Theater != "" {
			printTheaterDisclosure(w.Theater)
		}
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

	case "rename", "mv":
		if len(args) != 3 {
			fmt.Fprintln(os.Stderr, "commandem: workspace rename <old> <new>")
			return 2
		}
		wasActive, err := workspace.Rename(args[1], args[2])
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		newName := strings.TrimSpace(args[2])
		if jsonOut {
			b, _ := json.Marshal(map[string]any{"renamed": map[string]any{"from": args[1], "to": newName, "active": wasActive}})
			fmt.Println(string(b))
			return 0
		}
		fmt.Printf("Renamed workspace %q to %q.\n", args[1], newName)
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
		fmt.Fprintf(os.Stderr, "commandem: unknown workspace action %q (use ls|use|new|rename|add|drop|rm|export|import).\n", action)
		return 2
	}
}

// workspaceListEntry is the JSON shape for `workspace ls --json`: the
// persisted Workspace plus, for a Theater-sourced one, its CURRENT live
// resolved members (never persisted, never stale) -- so an empty theater is
// disclosed in the listing itself rather than looking identical to "nothing
// happened" (DESIGN.md synergy #1: "an empty theater is disclosed, not
// silently empty"). Omitted (nil) for a non-theater workspace.
type workspaceListEntry struct {
	workspace.Workspace
	TheaterProjects []string `json:"theater_projects,omitempty"`
}

func workspaceList(jsonOut bool) int {
	ws, active, err := workspace.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		entries := make([]workspaceListEntry, len(ws))
		for i, w := range ws {
			entries[i] = workspaceListEntry{Workspace: w}
			if w.Theater != "" {
				// Best-effort disclosure: a registry read error leaves
				// TheaterProjects nil (omitted), never fabricated.
				if members, err := workspace.TheaterMembers(w.Theater); err == nil {
					entries[i].TheaterProjects = members
					if entries[i].TheaterProjects == nil {
						entries[i].TheaterProjects = []string{}
					}
				}
			}
		}
		return emitJSON(map[string]any{"workspaces": entries, "active": active})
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
		if w.Theater != "" {
			detail += ", theater: " + w.Theater + theaterLiveCountSuffix(w.Theater)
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

func theaterNote(theater string) string {
	if theater == "" {
		return ""
	}
	return ", theater " + theater
}

// theaterLiveCountSuffix renders a theater's current live member count for
// `workspace ls`'s plain-text detail line, e.g. " (2 live)" or
// " (0 live -- empty)". A registry read error omits the suffix rather than
// guessing.
func theaterLiveCountSuffix(theater string) string {
	members, err := workspace.TheaterMembers(theater)
	if err != nil {
		return ""
	}
	if len(members) == 0 {
		return " (0 live -- empty)"
	}
	return fmt.Sprintf(" (%d live)", len(members))
}

// printTheaterDisclosure prints theater's current live member projects (or
// an explicit "no projects currently" note for an empty theater) to stdout --
// the disclosure half of "an empty theater is disclosed, not silently
// empty": a theater-scoped workspace that resolves to zero projects right
// now must say so, not render as a mysteriously empty view with no
// explanation. A registry read error is surfaced too, never swallowed.
func printTheaterDisclosure(theater string) {
	members, err := workspace.TheaterMembers(theater)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not resolve theater %q: %v\n", theater, err)
		return
	}
	if len(members) == 0 {
		fmt.Printf("Theater %q currently has no projects -- this workspace will show nothing until a project's campaign joins it (membership is live, not an error).\n", theater)
		return
	}
	fmt.Printf("Theater %q currently resolves to %d project(s): %s\n", theater, len(members), strings.Join(members, ", "))
}

// workspaceScopeConfigs narrows a fleet-BROADCAST target set to the ACTIVE
// workspace's members (respecting --all-workspaces / COMMANDEM_WORKSPACE via
// workspace.MemberNames). Returns configs unchanged when no workspace is
// active. So `search`, `exec --all`, `orchestrate --all`, and `repos` default to
// the active workspace instead of the whole registry -- the "only related
// projects, everywhere" guarantee for the broadcast verbs too, with
// --all-workspaces to break out. HONEST SCOPE: explicit names + a Theater's
// live resolved members ONLY -- both are facts-free (a workspace field / a
// registry read), unlike a smartgroup-DEFINED workspace, which can't be
// resolved here (the config layer has no attention facts); such a workspace
// scopes the VIEW surfaces but not these broadcast verbs. Deliberate
// selectors (an explicit --projects list, a single <pattern>) are never
// scoped -- naming a project IS the intent.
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
