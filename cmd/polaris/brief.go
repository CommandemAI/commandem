package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/example-org/private-repo/internal/brief"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/support"
)

// cmdBrief propagates polaris-awareness + the standing directives into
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
		return false, false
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

func cmdBrief(args []string) int {
	fs := flag.NewFlagSet("brief", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris brief [--apply]")
		fmt.Fprintln(fs.Output(),
			"  Sync polaris-awareness + standing directives into every")
		fmt.Fprintln(fs.Output(),
			"  registered project's CLAUDE.md (managed block; your prose")
		fmt.Fprintln(fs.Output(),
			"  is untouched). Default: dry run. Directives source:")
		fmt.Fprintln(fs.Output(), "  "+brief.DirectivesPath())
		fs.PrintDefaults()
	}
	apply := fs.Bool("apply", false, "Write the changes (default: dry run, writes nothing).")
	group := fs.String("group", "", "Scope to one group's projects, and append that group's directives.")
	mirrors := fs.Bool("mirrors", false, "Also write AGENTS.md + GEMINI.md mirrors so non-claude models load the same directives.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	directives, scaffolded, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if scaffolded {
		fmt.Printf("polaris: created %s (seeded with the iCloud directive).\n",
			brief.DirectivesPath())
		fmt.Println("polaris: edit it, then re-run `polaris brief` to preview.")
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Println("polaris: no registered projects (`polaris add <path>`).")
		return 0
	}

	// --group scopes the write set to that group's members and ensures
	// the group's directives file exists (scaffolded on first use) so
	// there's a place to put group-specific standing directives.
	if *group != "" {
		gname, ok, code := resolveGroupName(*group)
		if !ok {
			return code
		}
		*group = gname
		configs = filterConfigsByGroup(configs, gname)
		if len(configs) == 0 {
			fmt.Printf("polaris: group %q has no members.\n", gname)
			return 0
		}
		if _, created, gerr := loadOrScaffoldGroupDirectives(gname); gerr != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", gerr)
			return 1
		} else if created {
			fmt.Printf("polaris: created %s (empty group-directives template).\n",
				groupDirectivesPath(gname))
			fmt.Println("polaris: edit it to add directives just for this group's projects.")
		}
	}

	// Per-project group membership, so each member's block can append
	// its group's directives after the global ones.
	gmap, _ := registry.GroupMap()
	groupDirs := map[string]string{}

	var changed, errs int
	for _, c := range configs {
		if fi, e := os.Stat(c.WorkingDir); e != nil || !fi.IsDir() {
			fmt.Printf("  skip      %s  (working dir missing)\n", c.Name)
			continue
		}
		// Compose this project's directives: the global set, plus its
		// group's directives (if it's a member of a group that has any).
		// Done per project so a member's block differs from a
		// non-member's by exactly the group section.
		composed := directives
		if gname := gmap[c.Name]; gname != "" {
			gd, ok := groupDirs[gname]
			if !ok {
				gd = loadGroupDirectives(gname) // load-only; never scaffolds here
				groupDirs[gname] = gd
			}
			if gd != "" {
				composed = strings.TrimSpace(directives) +
					"\n\n## Group: " + gname + "\n\n" + gd
			}
		}
		// CLAUDE.md always; the AGENTS.md/GEMINI.md mirrors only with
		// --mirrors so non-claude models (codex/gemini) load the same
		// directives natively from their own context files.
		targets := []struct{ label, path string }{
			{c.Name, filepath.Join(c.WorkingDir, "CLAUDE.md")},
		}
		if *mirrors {
			targets = append(targets,
				struct{ label, path string }{c.Name + " (AGENTS.md)", filepath.Join(c.WorkingDir, "AGENTS.md")},
				struct{ label, path string }{c.Name + " (GEMINI.md)", filepath.Join(c.WorkingDir, "GEMINI.md")},
			)
		}
		for _, t := range targets {
			ch, er := briefSyncOne(t.label, t.path, composed, *apply)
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
		fmt.Fprintf(os.Stderr, "polaris: %d project(s) errored.\n", errs)
	}
	if !*apply {
		fmt.Printf("polaris: dry run - %d project(s) would change. "+
			"Re-run `polaris brief --apply` to write.\n", changed)
	} else {
		fmt.Printf("polaris: applied to %d project(s).\n", changed)
	}
	if errs > 0 {
		return 1
	}
	return 0
}

// groupDirectivesPath is a group's own standing-directives file, stored
// beside the global one under groups/<slug>.directives.md. Propagated
// (when non-empty) into the CLAUDE.md of every project in that group,
// appended after the global directives.
func groupDirectivesPath(groupName string) string {
	return support.Path("groups", registry.Slug(groupName)+".directives.md")
}

// stripLeadingComment drops a single leading HTML comment (the editing
// guidance the scaffold writes) so it is never propagated into project
// CLAUDE.md files. Mirrors brief.RenderBlock's handling for the global
// directives; needed here because group directives are appended
// mid-string, where RenderBlock's own strip won't reach them.
func stripLeadingComment(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "<!--") {
		if i := strings.Index(s, "-->"); i >= 0 {
			s = strings.TrimSpace(s[i+len("-->"):])
		}
	}
	return s
}

// loadGroupDirectives reads a group's directives content (leading
// guidance comment stripped), or "" if the file is missing/empty. Never
// creates anything - the per-project propagation loop must have no side
// effects on a plain `polaris brief`.
func loadGroupDirectives(groupName string) string {
	p := groupDirectivesPath(groupName)
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return stripLeadingComment(string(b))
}

// loadOrScaffoldGroupDirectives loads a group's directives, scaffolding
// an editable template on first use. Called only on the explicit
// `brief --group X` path, so a place to write group directives appears
// exactly when the user asks to use them. Returns (content, created, err).
func loadOrScaffoldGroupDirectives(groupName string) (string, bool, error) {
	p := groupDirectivesPath(groupName)
	if p == "" {
		return "", false, errors.New("could not resolve the polaris groups dir")
	}
	if b, err := os.ReadFile(p); err == nil {
		return stripLeadingComment(string(b)), false, nil
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf("read %s: %w", p, err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", false, fmt.Errorf("create groups dir: %w", err)
	}
	seed := "<!-- Standing directives for the \"" + groupName + "\" group. `polaris brief`\n" +
		"appends everything BELOW this comment into the CLAUDE.md of every\n" +
		"project in this group, after the global directives. This comment is\n" +
		"NOT propagated. Keep directives precise - agents in the group read them. -->\n"
	if err := os.WriteFile(p, []byte(seed), 0o644); err != nil {
		return "", false, fmt.Errorf("scaffold %s: %w", p, err)
	}
	return "", true, nil
}
