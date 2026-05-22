package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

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

	block := brief.RenderBlock(directives)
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
		next, action := brief.Merge(existing, block)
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
