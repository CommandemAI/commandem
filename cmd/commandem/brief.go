package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/lowpri"
	"github.com/CommandemAI/commandem/internal/registry"
)

// briefEdit opens the directives SOURCE (directives.md) in $VISUAL/$EDITOR
// (falling back to vi), scaffolding it first so a first-time editor sees the
// seeded format. This is the "where are directives even edited?" answer, the
// same one-command affordance `prefs --edit` gives settings.toml. It touches
// only the single user-owned source file, never a project's CLAUDE.md.
func briefEdit() int {
	if _, _, err := brief.LoadOrScaffoldDirectives(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	path := brief.DirectivesPath()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not determine the directives path.")
		return 1
	}
	editor := firstNonEmpty(os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi")
	// Route through the shell so an editor with args ("code -w") works; quote
	// the path because the macOS support dir contains a space.
	c := exec.Command("/bin/sh", "-c", fmt.Sprintf(`%s "%s"`, editor, path))
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: editor exited: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: saved %s\n", path)
	fmt.Println("commandem: run `commandem brief` to preview, then `commandem brief --apply` to write it into your projects.")
	return 0
}

// cmdBrief propagates commandem-awareness + the standing directives into
// each registered project's CLAUDE.md, inside a delimited managed
// block (everything the user wrote is preserved). Dry-run by default
// (it writes into N committed repos - the blast radius must be
// visible first); `--apply` performs the writes. Mirrors the
// ask/approve dry-run-first safety posture.
// briefSyncOne merges the managed directives block into one agent-context
// file (CLAUDE.md / AGENTS.md / GEMINI.md), preserving any user prose, and
// prints the per-file status line. It honors dry-run (apply=false writes
// nothing). Returns whether the file changed and whether it errored. label
// is the display name (the project, plus the filename for mirrors).
func briefSyncOne(label, path, composed string, apply bool) (changed, errored bool) {
	existing := ""
	if b, e := os.ReadFile(path); e == nil {
		existing = string(b)
	} else if !os.IsNotExist(e) {
		fmt.Printf("  error     %s  (%v)\n", label, e)
		return false, true
	}
	next, action := brief.Merge(existing, brief.RenderBlock(composed))
	switch action {
	case brief.ActionInSync:
		fmt.Printf("  in-sync   %s\n", label)
		return false, false
	case brief.ActionSkip:
		fmt.Printf("  skip      %s  (hand-edited markers - fix manually)\n", label)
		return false, true
	}
	if !apply {
		fmt.Printf("  %-9s %s  (would write %s)\n", action, label, path)
		return true, false
	}
	if e := brief.AtomicWrite(path, []byte(next)); e != nil {
		fmt.Printf("  error     %s  (%v)\n", label, e)
		return true, true
	}
	fmt.Printf("  %-9s %s\n", action, label)
	return true, false
}

// isAgentWorkbenchConfig identifies the synthetic registry entries created by
// `commandem workbench new`. Their instruction files are versioned content
// inherited from trunk: rewriting them during a fleet brief sweep dirties an
// otherwise isolated workbench and makes `workbench land` refuse it. An exact
// `commandem brief <workbench-name>` remains available for diagnosis; only the
// implicit fleet sweep skips these derived entries.
//
// Delegates to brief.IsAgentWorkbenchConfig so this verb and the directive-
// sync out-of-date check (internal/brief.OutOfDateProjects, driving the
// `directive_sync` preference) can never disagree about which projects are
// workbenches.
func isAgentWorkbenchConfig(c registry.ProjectConfig) bool {
	return brief.IsAgentWorkbenchConfig(c)
}

func cmdBrief(cmd *cobra.Command, args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: brief accepts at most one exact project name")
		return 1
	}
	apply, _ := cmd.Flags().GetBool("apply")
	group, _ := cmd.Flags().GetString("group")
	mirrors, _ := cmd.Flags().GetBool("mirrors")

	// --edit opens the directives SOURCE in $EDITOR (the "where do I even edit
	// these?" answer), the same affordance `prefs --edit` gives settings.toml.
	// It only touches the single user-owned source file; it never writes a
	// project's CLAUDE.md (that stays the explicit `--apply`).
	if edit, _ := cmd.Flags().GetBool("edit"); edit {
		return briefEdit()
	}

	directives, scaffolded, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if scaffolded {
		fmt.Printf("commandem: created %s (seeded with the iCloud directive).\n",
			brief.DirectivesPath())
		fmt.Println("commandem: edit it, then re-run `commandem brief` to preview.")
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Println("commandem: no registered projects (`commandem add <path>`).")
		return 0
	}

	if len(args) == 1 {
		project := args[0]
		found := false
		for _, c := range configs {
			if c.Name == project {
				configs = configs[:0]
				configs = append(configs, c)
				found = true
				break
			}
		}
		if !found {
			fmt.Fprintf(os.Stderr, "commandem: unknown project %q\n", project)
			return 1
		}
	}

	// Workbenches inherit CLAUDE.md / AGENTS.md / GEMINI.md from trunk when
	// created and whenever they catch up or land. Treating their synthetic
	// registry entries as independent projects makes their memory section vary
	// with branch-local history, dirties the worktree after every sweep, and
	// defeats the isolation contract. Keep exact-name sync available above,
	// while fleet propagation targets only canonical project checkouts.
	if len(args) == 0 {
		kept := configs[:0]
		for _, c := range configs {
			if isAgentWorkbenchConfig(c) {
				fmt.Printf("  skip      %s  (agent workbench inherits directives from trunk)\n", c.Name)
				continue
			}
			kept = append(kept, c)
		}
		configs = kept
	}

	// A multi-project brief sweep is BATCH work: self-demote so composing +
	// writing 40+ CLAUDE.mds cannot starve the GUI (the 2026-08-14
	// saturation wedge class). Dry-run composes too, so both modes demote.
	if len(configs) > 1 {
		lowpri.Demote("multi-project brief sweep")
	}

	// --group scopes the write set to that group's members and ensures
	// the group's directives file exists (scaffolded on first use) so
	// there's a place to put group-specific standing directives.
	if group != "" {
		gname, ok, code := resolveGroupName(group)
		if !ok {
			return code
		}
		group = gname
		configs = filterConfigsByGroup(configs, gname)
		if len(configs) == 0 {
			fmt.Printf("commandem: group %q has no members.\n", gname)
			return 0
		}
		if _, created, gerr := loadOrScaffoldGroupDirectives(gname); gerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", gerr)
			return 1
		} else if created {
			fmt.Printf("commandem: created %s (empty group-directives template).\n",
				brief.GroupDirectivesPath(gname))
			fmt.Println("commandem: edit it to add directives just for this group's projects.")
		}
	}

	// Per-project group membership, so each member's block can append
	// its group's directives after the global ones.
	gmap, _ := registry.GroupMap()

	var changed, errs int
	for _, c := range configs {
		if fi, e := os.Stat(c.WorkingDir); e != nil || !fi.IsDir() {
			fmt.Printf("  skip      %s  (working dir missing)\n", c.Name)
			continue
		}
		// Compose this project's block content through the SHARED path
		// (internal/brief.ComposeForProject): enabled modules + the
		// conditionally filtered global prose (C5: iCloud/container
		// sections render only where the repo's Facts say they apply) +
		// the group section + the project's own memory lessons (C1).
		// health's claudemd_brief check composes through the same
		// function, so the two can never drift.
		composed := brief.ComposeForProject(c.Name, c.WorkingDir, gmap[c.Name], directives)
		for _, name := range brief.Targets(c.WorkingDir, mirrors) {
			ch, er := briefSyncOne(c.Name+" ("+name+")", filepath.Join(c.WorkingDir, name), composed, apply)
			if ch {
				changed++
			}
			if er {
				errs++
			}
		}
	}

	fmt.Println()
	if errs > 0 {
		fmt.Fprintf(os.Stderr, "commandem: %d file(s) errored.\n", errs)
	}
	if !apply {
		fmt.Printf("commandem: dry run - %d file(s) would change. "+
			"Re-run `commandem brief --apply` to write.\n", changed)
	} else {
		fmt.Printf("commandem: applied to %d file(s).\n", changed)
	}
	if errs > 0 {
		return 1
	}
	return 0
}

// loadOrScaffoldGroupDirectives loads a group's directives, scaffolding
// an editable template on first use. Called only on the explicit
// `brief --group X` path, so a place to write group directives appears
// exactly when the user asks to use them. Returns (content, created, err).
// The load-only path (brief.LoadGroupDirectives / GroupDirectivesPath)
// lives in internal/brief so health's currency check shares it.
func loadOrScaffoldGroupDirectives(groupName string) (string, bool, error) {
	p := brief.GroupDirectivesPath(groupName)
	if p == "" {
		return "", false, errors.New("could not resolve the commandem groups dir")
	}
	if b, err := os.ReadFile(p); err == nil {
		return brief.StripLeadingComment(string(b)), false, nil
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf("read %s: %w", p, err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", false, fmt.Errorf("create groups dir: %w", err)
	}
	seed := "<!-- Standing directives for the \"" + groupName + "\" group. `commandem brief`\n" +
		"appends everything BELOW this comment into the CLAUDE.md of every\n" +
		"project in this group, after the global directives. This comment is\n" +
		"NOT propagated. Keep directives precise - agents in the group read them. -->\n"
	if err := os.WriteFile(p, []byte(seed), 0o644); err != nil {
		return "", false, fmt.Errorf("scaffold %s: %w", p, err)
	}
	return "", true, nil
}
