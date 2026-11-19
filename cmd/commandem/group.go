package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdGroup is the first-class project-group surface. Groups live in
// their own registry (internal/registry groups.go); this verb manages
// them. Subcommands are dispatched manually (like the rest of the flat
// verb surface), each owning its own arg parsing.
func cmdGroup(args []string) int {
	if len(args) == 0 || args[0] == "ls" || args[0] == "list" {
		return groupList(args)
	}
	rest := args[1:]
	switch args[0] {
	case "create":
		return groupCreate(rest)
	case "add":
		return groupAddRemove(rest, true)
	case "rm", "remove":
		return groupAddRemove(rest, false)
	case "delete", "del":
		return groupDelete(rest)
	case "rename":
		return groupRename(rest)
	case "edit":
		return groupEdit(rest)
	case "show":
		return groupShow(rest)
	case "roadmap":
		return groupRoadmap(rest)
	case "-h", "--help", "help":
		groupUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown group subcommand %q\n", args[0])
		groupUsage(os.Stderr)
		return 2
	}
}

func groupUsage(w *os.File) {
	fmt.Fprint(w, `usage: commandem group <subcommand>

  commandem group [ls]                      list groups + member counts
  commandem group create <name> [--emoji X] [--desc "..."]
  commandem group add <group> <project...>  add projects (single-parent: moves them)
  commandem group rm  <group> <project...>  remove projects from a group
  commandem group delete <name>             delete a group (projects become ungrouped)
  commandem group rename <old> <new>        rename a group (members preserved)
  commandem group edit <name> [--emoji X] [--desc "..."]
  commandem group show <name>               show a group's members + metadata
  commandem group roadmap <group> [<source-project> | --clear]
                                          share ONE roadmap across the group
                                          (source must be a member); no arg
                                          shows the current source
`)
}

// groupRoadmap sets, clears, or shows a group's shared-roadmap source: the
// member project whose in-repo roadmap the whole group reads + edits. This
// is the group-shared-roadmap surface -- related repos (a fork and its
// origin) keep one roadmap instead of drifting copies.
func groupRoadmap(args []string) int {
	fs := flag.NewFlagSet("group roadmap", flag.ContinueOnError)
	clear := fs.Bool("clear", false, "clear the group's shared-roadmap source")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	rest := fs.Args()
	if len(rest) < 1 {
		fmt.Fprintln(os.Stderr, "usage: commandem group roadmap <group> [<source-project> | --clear]")
		return 2
	}
	g, ok, err := registry.FindGroup(rest[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: no group %q\n", rest[0])
		return 1
	}
	// No source and no --clear: report the current state.
	if len(rest) == 1 && !*clear {
		if g.RoadmapSource == "" {
			fmt.Printf("group %q has no shared roadmap (each member owns its own).\n", g.Name)
		} else {
			fmt.Printf("group %q shares %q's roadmap.\n", g.Name, g.RoadmapSource)
		}
		return 0
	}
	source := ""
	if !*clear {
		p, code := resolveProject(rest[1])
		if p == nil {
			return code
		}
		source = p.Name
	}
	if err := registry.SetGroupRoadmapSource(g.Name, source); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if source == "" {
		fmt.Printf("commandem: cleared group %q's shared roadmap; each member owns its own again.\n", g.Name)
	} else {
		fmt.Printf("commandem: group %q now shares %q's roadmap -- every member reads + edits that one.\n", g.Name, source)
	}
	return 0
}

// groupList prints every group with its member count. With --json it
// emits the full group records (name/emoji/description/members) so the
// menubar's Manage Groups view has metadata to display and edit.
func groupList(args []string) int {
	groups, err := registry.LoadGroups()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	for _, a := range args {
		if a == "--json" {
			type gj struct {
				Name        string   `json:"name"`
				Emoji       string   `json:"emoji,omitempty"`
				Description string   `json:"description,omitempty"`
				Members     []string `json:"members"`
			}
			out := make([]gj, 0, len(groups))
			for _, g := range groups {
				m := g.Members
				if m == nil {
					m = []string{}
				}
				out = append(out, gj{g.Name, g.Emoji, g.Description, m})
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(b))
			return 0
		}
	}
	if len(groups) == 0 {
		fmt.Println("No groups defined. Create one with `commandem group create <name>`.")
		return 0
	}
	fmt.Printf("Groups (%d):\n\n", len(groups))
	for _, g := range groups {
		prefix := ""
		if g.Emoji != "" {
			prefix = g.Emoji + " "
		}
		noun := "projects"
		if len(g.Members) == 1 {
			noun = "project"
		}
		fmt.Printf("  %s%-20s %d %s\n", prefix, g.Name, len(g.Members), noun)
		if g.Description != "" {
			fmt.Printf("  %-22s %s\n", "", g.Description)
		}
	}
	return 0
}

// groupCreate makes a new, empty group. The name is the first positional
// (so flags may follow it naturally); --emoji / --desc are optional.
func groupCreate(args []string) int {
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, `commandem: usage: commandem group create <name> [--emoji X] [--desc "..."]`)
		return 2
	}
	name := args[0]
	fs := flag.NewFlagSet("group create", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	emoji := fs.String("emoji", "", "group emoji")
	desc := fs.String("desc", "", "group description")
	filter := fs.String("filter", "", "SMART group: computed membership from a predicate conjunction (dirty stalled attention active idle running prs error tag:<t>, ! negates)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if _, exists, err := registry.FindGroup(name); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	} else if exists {
		fmt.Fprintf(os.Stderr, "commandem: group %q already exists.\n", name)
		return 1
	}
	path, err := registry.SaveGroup(registry.Group{Name: name, Emoji: *emoji, Description: *desc, Filter: *filter})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Created group %q (%s).\n", name, path)
	fmt.Printf("Add projects with: commandem group add %s <project...>\n", name)
	return 0
}

// groupAddRemove adds or removes projects. The group resolves in the
// group namespace; each project resolves via the shared resolveProject
// (exact/prefix/substring), so members are stored as canonical names.
func groupAddRemove(args []string, add bool) int {
	verb := "rm"
	if add {
		verb = "add"
	}
	if len(args) < 2 {
		fmt.Fprintf(os.Stderr, "commandem: usage: commandem group %s <group> <project...>\n", verb)
		return 2
	}
	groupName, ok, code := resolveGroupName(args[0])
	if !ok {
		return code
	}
	rc := 0
	for _, pat := range args[1:] {
		proj, pcode := resolveProject(pat)
		if proj == nil {
			rc = pcode
			continue
		}
		if add {
			moved, err := registry.AddMember(groupName, proj.Name)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				rc = 1
				continue
			}
			if moved != "" {
				fmt.Printf("Moved %s from %q to %q.\n", proj.Name, moved, groupName)
			} else {
				fmt.Printf("Added %s to %q.\n", proj.Name, groupName)
			}
		} else {
			if err := registry.RemoveMember(groupName, proj.Name); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				rc = 1
				continue
			}
			fmt.Printf("Removed %s from %q.\n", proj.Name, groupName)
		}
	}
	return rc
}

func groupRename(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem group rename <old> <new>")
		return 2
	}
	old, ok, code := resolveGroupName(args[0])
	if !ok {
		return code
	}
	newName := args[1]
	if err := registry.RenameGroup(old, newName); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Renamed group %q to %q.\n", old, newName)
	return 0
}

func groupEdit(args []string) int {
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, `commandem: usage: commandem group edit <name> [--emoji X] [--desc "..."]`)
		return 2
	}
	name, ok, code := resolveGroupName(args[0])
	if !ok {
		return code
	}
	g, found, err := registry.FindGroup(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !found {
		fmt.Fprintf(os.Stderr, "commandem: no group %q\n", name)
		return 1
	}
	fs := flag.NewFlagSet("group edit", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	// Defaults are the current values, so an omitted flag leaves it as-is.
	emoji := fs.String("emoji", g.Emoji, "group emoji")
	desc := fs.String("desc", g.Description, "group description")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if err := registry.UpdateGroupMeta(name, *emoji, *desc); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Updated group %q.\n", name)
	return 0
}

func groupDelete(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem group delete <name>")
		return 2
	}
	name, ok, code := resolveGroupName(args[0])
	if !ok {
		return code
	}
	path, err := registry.DeleteGroup(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Deleted group %q (%s). Its projects are now ungrouped.\n", name, path)
	return 0
}

func groupShow(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem group show <name>")
		return 2
	}
	name, ok, code := resolveGroupName(args[0])
	if !ok {
		return code
	}
	g, found, err := registry.FindGroup(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !found {
		fmt.Fprintf(os.Stderr, "commandem: no group %q\n", name)
		return 1
	}
	title := g.Name
	if g.Emoji != "" {
		title = g.Emoji + " " + g.Name
	}
	fmt.Println(title)
	if g.Description != "" {
		fmt.Printf("  %s\n", g.Description)
	}
	if len(g.Members) == 0 {
		fmt.Println("  (no members yet)")
		return 0
	}
	fmt.Printf("  %d members:\n", len(g.Members))
	for _, m := range g.Members {
		fmt.Printf("    - %s\n", m)
	}
	return 0
}

// resolveGroupName matches a pattern against existing group names in the
// GROUP namespace only (exact, case-insensitive; else a unique prefix),
// kept separate from project resolution so a group name can never be
// confused with a project. Prints its own diagnostic and returns an exit
// code on miss/ambiguity.
func resolveGroupName(pattern string) (string, bool, int) {
	groups, err := registry.LoadGroups()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return "", false, 1
	}
	lp := strings.ToLower(pattern)
	var exact, prefix []string
	for _, g := range groups {
		ln := strings.ToLower(g.Name)
		if ln == lp {
			exact = append(exact, g.Name)
		}
		if strings.HasPrefix(ln, lp) {
			prefix = append(prefix, g.Name)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], true, 0
	case len(exact) == 0 && len(prefix) == 1:
		return prefix[0], true, 0
	case len(prefix) == 0:
		fmt.Fprintf(os.Stderr, "commandem: no group matching %q\n", pattern)
		return "", false, 1
	default:
		fmt.Fprintf(os.Stderr, "commandem: ambiguous group %q (matches: %s)\n", pattern, strings.Join(prefix, ", "))
		return "", false, 1
	}
}
