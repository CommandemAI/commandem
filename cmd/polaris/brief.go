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

// directivesPath is the single user-owned source of standing
// directives propagated into every registered project's CLAUDE.md.
// Lives beside polaris's other state (internal/support).
func directivesPath() string { return support.Path("directives.md") }

// scaffoldDirectives seeds directivesPath() on first use with the
// iCloud-hygiene directive (the original motivating ask) so `brief`
// is immediately useful and the format is self-evident. Returns the
// directives text to propagate.
const directivesSeed = `<!-- This leading comment is guidance for editing THIS file and is
NOT propagated: ` + "`polaris brief`" + ` strips a single leading HTML
comment. Everything BELOW it is rendered VERBATIM into the "Standing
directives" block of every registered project's CLAUDE.md. Edit, then
re-run ` + "`polaris brief`" + ` (dry-run) / ` + "`polaris brief --apply`" + `. Keep
directives precise and safe - agents in every project read them. -->

## iCloud hygiene

Applies only to projects under ` + "`~/Library/Mobile Documents/.../CloudDocs/`" + `.
Source dual-backs-up to iCloud + GitHub - keep it. Keep regenerable /
churny build dirs OUT of iCloud so it doesn't thrash: move each such
dir to a sibling ` + "`<dir>.nosync`" + ` and symlink the original name to it
(iCloud ignores ` + "`.nosync`" + `). ONLY regenerable dirs, never source.
Candidates: ` + "`node_modules .venv venv __pycache__ .next dist build target .gradle .pytest_cache .mypy_cache .turbo coverage .ruff_cache DerivedData`" + `.
Idempotent: skip if already a ` + "`.nosync`" + ` symlink. Verify the dir is
git-ignored / a known build dir before moving; never move a dir
containing tracked source. Outside iCloud: do nothing.
`

func loadOrScaffoldDirectives() (string, bool, error) {
	p := directivesPath()
	if p == "" {
		if _, herr := os.UserHomeDir(); herr != nil {
			return "", false, fmt.Errorf("could not resolve the polaris support dir: %w", herr)
		}
		return "", false, errors.New("could not resolve the polaris support dir")
	}
	if b, err := os.ReadFile(p); err == nil {
		return string(b), false, nil
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf("read %s: %w", p, err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", false, fmt.Errorf("create state dir: %w", err)
	}
	if err := os.WriteFile(p, []byte(directivesSeed), 0o644); err != nil {
		return "", false, fmt.Errorf("scaffold %s: %w", p, err)
	}
	return directivesSeed, true, nil
}

// cmdBrief propagates polaris-awareness + the standing directives into
// each registered project's CLAUDE.md, inside a delimited managed
// block (everything the user wrote is preserved). Dry-run by default
// (it writes into N committed repos - the blast radius must be
// visible first); `--apply` performs the writes. Mirrors the
// ask/approve dry-run-first safety posture.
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
		fmt.Fprintln(fs.Output(), "  "+directivesPath())
		fs.PrintDefaults()
	}
	apply := fs.Bool("apply", false, "Write the changes (default: dry run, writes nothing).")
	group := fs.String("group", "", "Scope to one group's projects, and append that group's directives.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	directives, scaffolded, err := loadOrScaffoldDirectives()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if scaffolded {
		fmt.Printf("polaris: created %s (seeded with the iCloud directive).\n",
			directivesPath())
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
		claudemd := filepath.Join(c.WorkingDir, "CLAUDE.md")
		if fi, e := os.Stat(c.WorkingDir); e != nil || !fi.IsDir() {
			fmt.Printf("  skip      %s  (working dir missing)\n", c.Name)
			continue
		}
		existing := ""
		if b, e := os.ReadFile(claudemd); e == nil {
			existing = string(b)
		} else if !os.IsNotExist(e) {
			fmt.Printf("  error     %s  (%v)\n", c.Name, e)
			errs++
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
		next, action := brief.Merge(existing, brief.RenderBlock(composed))
		switch action {
		case brief.ActionInSync:
			fmt.Printf("  in-sync   %s\n", c.Name)
			continue
		case brief.ActionSkip:
			fmt.Printf("  skip      %s  (hand-edited markers - fix manually)\n", c.Name)
			continue
		}
		changed++
		if !*apply {
			fmt.Printf("  %-9s %s  (would write %s)\n", action, c.Name, claudemd)
			continue
		}
		if e := atomicWrite(claudemd, []byte(next)); e != nil {
			fmt.Printf("  error     %s  (%v)\n", c.Name, e)
			errs++
			continue
		}
		fmt.Printf("  %-9s %s\n", action, c.Name)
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

// atomicWrite writes via a sibling temp file + rename so a crash mid-
// write never leaves a half-written CLAUDE.md.
func atomicWrite(path string, data []byte) error {
	tmp := path + ".polaris-tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // cleanup; rename failed so tmp is orphaned
		return err
	}
	return nil
}
