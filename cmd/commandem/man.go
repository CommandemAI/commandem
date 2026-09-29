package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// cmdMan writes a groff man page (COMMANDEM(1)) for the whole command surface,
// generated from the live cobra tree so it never drifts from the verbs. One
// comprehensive page rather than 80 sub-pages: `man commandem` shows the full
// reference, which is what a user actually reaches for. Deliberately dep-free
// (roff is just formatted text) rather than pulling cobra/doc + go-md2man, per
// the stdlib-first doctrine. Default output ./commandem.1; `man ./commandem.1` to
// preview, or install into a $MANPATH/man1 directory.
func cmdMan(cmd *cobra.Command, args []string) int {
	// --json is the MACHINE-READABLE form of the same surface. It exists so a
	// GUI can render the verb tree without hardcoding it: the desktop app's
	// command menu used to carry nine hand-picked dispatch actions, which meant
	// the other ~120 verbs were unreachable there and the list silently drifted
	// from the CLI. The cobra tree + verbGroupID are already the single source
	// of truth for `commandem -h`; this just emits them.
	if b, _ := cmd.Flags().GetBool("json"); b {
		return emitVerbTreeJSON(cmd.Root())
	}
	// --markdown generates the COMPLETE CLI reference. It exists because the
	// hand-maintained one in README.md had drifted to covering 45 of ~132
	// verbs -- about a third -- with nothing to catch it (CLAUDE.md's verb
	// index is guarded by TestEveryVerbDocumented; the README's was not).
	// Generated from the live tree, so it cannot drift again.
	if b, _ := cmd.Flags().GetBool("markdown"); b {
		md := buildMarkdownRef(cmd.Root())
		if len(args) > 0 && args[0] != "" {
			if err := os.WriteFile(args[0], []byte(md), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: write reference: %v\n", err)
				return 1
			}
			fmt.Printf("commandem: wrote %s (%d verbs).\n", args[0], countVisible(cmd.Root()))
			return 0
		}
		fmt.Print(md)
		return 0
	}
	out := "commandem.1"
	if len(args) > 0 && args[0] != "" {
		out = args[0]
	}
	if err := os.WriteFile(out, []byte(buildManPage(cmd.Root())), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write man page: %v\n", err)
		return 1
	}
	preview := out
	if !strings.Contains(out, "/") {
		preview = "./" + out // man needs a path, not a name, for a local file
	}
	fmt.Printf("commandem: wrote %s -- preview with `man %s`, or install into a man1 dir.\n", out, preview)
	return 0
}

// roffEsc escapes the characters groff treats specially in body text: backslash
// (the escape lead-in) and hyphen (renders as a Unicode minus unless escaped, so
// command names and --flags would look wrong). Content never starts a line with
// a control char here (every body line follows a .TP/.SH), so no leading-dot
// handling is needed.
func roffEsc(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "-", `\-`)
	return s
}

func buildManPage(root *cobra.Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, ".TH COMMANDEM 1 \"\" \"commandem %s\" \"Commandem Manual\"\n", roffEsc(resolveVersion()))

	b.WriteString(".SH NAME\n")
	b.WriteString("commandem \\- personal command center for coordinating coding work across projects\n")

	b.WriteString(".SH SYNOPSIS\n")
	b.WriteString(".B commandem\n[\\fICOMMAND\\fR] [\\fIFLAGS\\fR]\n")

	b.WriteString(".SH DESCRIPTION\n")
	desc := "Commandem receives status from sources (its registry, git, gh, claude sessions, VS Code) and dispatches work back to them. It presents an attention-grouped view across every registered project and a broad verb surface for observation, dispatch, agent runtime, and coordination."
	b.WriteString(roffEsc(desc) + "\n")

	b.WriteString(".SH COMMANDS\n")
	for _, c := range root.Commands() {
		if c.Hidden || !c.IsAvailableCommand() || c.Name() == "help" {
			continue
		}
		fmt.Fprintf(&b, ".TP\n.B %s\n%s\n", roffEsc(c.Name()), roffEsc(strings.TrimSuffix(c.Short, ".")))
	}

	b.WriteString(".SH GLOBAL OPTIONS\n")
	hasGlobal := false
	root.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		hasGlobal = true
		fmt.Fprintf(&b, ".TP\n.B \\-\\-%s\n%s\n", roffEsc(f.Name), roffEsc(f.Usage))
	})
	if !hasGlobal {
		b.WriteString("Each command has its own flags; see below.\n")
	}

	b.WriteString(".SH SEE ALSO\n")
	b.WriteString("Run \\fBcommandem \\fICOMMAND\\fB \\-\\-help\\fR for the flags and detailed help of any command. The project README documents the architecture and safety model.\n")
	return b.String()
}

// verbTreeEntry is one verb in the machine-readable surface dump.
type verbTreeEntry struct {
	Name  string `json:"name"`
	Short string `json:"short"`
	Group string `json:"group"`       // verbGroups ID, "" when ungrouped
	Title string `json:"group_title"` // human label for that group
	// TakesProject reports whether the verb accepts a project pattern as its
	// first positional. The app uses it to decide whether to pre-fill the
	// current project, so a drafted command is runnable rather than a stub.
	TakesProject bool `json:"takes_project"`
}

// projectScopedVerbs are the verbs whose first positional is a project pattern
// (the "Project scoping is always a positional <pattern>" convention). Derived
// from Use strings rather than a second hand-maintained list, so a verb that
// changes its signature changes this with it.
func verbTakesProject(c *cobra.Command) bool {
	u := c.Use
	return strings.Contains(u, "<pattern>") || strings.Contains(u, "<project>") ||
		strings.Contains(u, "[pattern]") || strings.Contains(u, "[project]") ||
		strings.Contains(u, "<pat>") || strings.Contains(u, "[<pattern>]")
}

// emitVerbTreeJSON prints the verb surface as a top-level OBJECT under a named
// key, per the CLI conventions (never a bare array, so metadata stays additive).
func emitVerbTreeJSON(root *cobra.Command) int {
	titles := map[string]string{}
	for _, g := range verbGroups() {
		titles[g.ID] = strings.TrimSuffix(g.Title, ":")
	}
	var out []verbTreeEntry
	for _, c := range root.Commands() {
		name := c.Name()
		// Plumbing, not user-facing surface -- the same exclusions the
		// documentation-coverage test applies.
		if c.Hidden || name == "help" || name == "completion" || strings.HasPrefix(name, "__") {
			continue
		}
		g := verbGroupID[name]
		out = append(out, verbTreeEntry{
			Name: name, Short: c.Short, Group: g, Title: titles[g],
			TakesProject: verbTakesProject(c),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"schema_version": 1, "verbs": out}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

// buildMarkdownRef renders the whole verb surface as markdown, grouped exactly
// as `commandem -h` groups it, with each verb's flags. Generated, never
// hand-edited -- the header says so, because a generated file that looks
// editable gets edited and then silently overwritten.
func buildMarkdownRef(root *cobra.Command) string {
	var b strings.Builder
	b.WriteString("# Commandem CLI reference\n\n")
	b.WriteString("GENERATED by `commandem man --markdown docs/cli-reference.md` from the live\n")
	b.WriteString("command tree. Do not hand-edit: regenerate instead (`make cli-docs`).\n\n")
	// Deliberately NO version line: resolveVersion() yields a pseudo-version
	// with a +dirty suffix on a working tree, so stamping it would rewrite this
	// file on every regeneration and bury real surface changes in diff noise.
	// The command COUNT is the useful, stable signal.
	fmt.Fprintf(&b, "%d commands.\n\n", countVisible(root))
	b.WriteString("Project scoping is always a positional `<pattern>` (exact, then unique\n")
	b.WriteString("prefix, then unique substring, case-insensitive). `--json` is always\n")
	b.WriteString("`--json`. Audit-shaped verbs are dry-run first: `--apply` writes files,\n")
	b.WriteString("`--execute` spends LLM tokens.\n\n")

	byGroup := map[string][]*cobra.Command{}
	for _, c := range root.Commands() {
		if !visibleVerb(c) {
			continue
		}
		byGroup[verbGroupID[c.Name()]] = append(byGroup[verbGroupID[c.Name()]], c)
	}
	order := append([]*cobra.Group{}, verbGroups()...)
	for _, g := range order {
		cmds := byGroup[g.ID]
		if len(cmds) == 0 {
			continue
		}
		sort.Slice(cmds, func(i, j int) bool { return cmds[i].Name() < cmds[j].Name() })
		fmt.Fprintf(&b, "## %s\n\n", strings.TrimSuffix(g.Title, ":"))
		for _, c := range cmds {
			writeVerbMarkdown(&b, c)
		}
	}
	if rest := byGroup[""]; len(rest) > 0 {
		sort.Slice(rest, func(i, j int) bool { return rest[i].Name() < rest[j].Name() })
		b.WriteString("## Other\n\n")
		for _, c := range rest {
			writeVerbMarkdown(&b, c)
		}
	}
	// Generated references should end with one newline, not an extra blank
	// line. Besides keeping diffs quiet, this makes `git diff --check` a valid
	// gate immediately after `make cli-docs`.
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func visibleVerb(c *cobra.Command) bool {
	n := c.Name()
	return !c.Hidden && c.IsAvailableCommand() && n != "help" && n != "completion" &&
		!strings.HasPrefix(n, "__")
}

func countVisible(root *cobra.Command) int {
	n := 0
	for _, c := range root.Commands() {
		if visibleVerb(c) {
			n++
		}
	}
	return n
}

func writeVerbMarkdown(b *strings.Builder, c *cobra.Command) {
	fmt.Fprintf(b, "### `commandem %s`\n\n", c.Use)
	if s := strings.TrimSpace(c.Short); s != "" {
		fmt.Fprintf(b, "%s\n\n", s)
	}
	var flags []string
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		name := "--" + f.Name
		if f.Shorthand != "" {
			name = "-" + f.Shorthand + ", " + name
		}
		flags = append(flags, fmt.Sprintf("| `%s` | %s |", name, strings.TrimSpace(f.Usage)))
	})
	if len(flags) > 0 {
		b.WriteString("| flag | meaning |\n|---|---|\n")
		b.WriteString(strings.Join(flags, "\n"))
		b.WriteString("\n\n")
	}
}
