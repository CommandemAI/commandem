package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// walkCommands visits every command in the tree rooted at c (c included),
// so the surface contracts below cover sub-commands (tag add/rm, group ls,
// ...) as well as the top-level verbs.
func walkCommands(c *cobra.Command, fn func(*cobra.Command)) {
	fn(c)
	for _, sub := range c.Commands() {
		walkCommands(sub, fn)
	}
}

// plumbingVerb is the small set of non-user-facing commands exempt from the
// human-facing contracts (a Short, help groups): cobra's built-ins and the
// internal hook/completion plumbing.
func plumbingVerb(name string) bool {
	switch name {
	case "help", "completion", "polaris":
		return true
	}
	return strings.HasPrefix(name, "__")
}

// TestEveryVerbHasShort: every user-facing verb (and sub-verb) carries a
// one-line Short, so `commandem -h` and `commandem <verb> -h` never render a
// blank description. The migration touched every registration; this keeps
// a future addition from shipping undescribed.
func TestEveryVerbHasShort(t *testing.T) {
	var bad []string
	walkCommands(newRootCmd(), func(c *cobra.Command) {
		if plumbingVerb(c.Name()) || c.Hidden {
			return
		}
		// A pure grouping parent (has sub-commands, no RunE) is allowed a
		// terse Short, but it must still have one.
		if strings.TrimSpace(c.Short) == "" {
			bad = append(bad, c.CommandPath())
		}
	})
	if len(bad) > 0 {
		t.Errorf("%d verb(s) missing a Short description: %s",
			len(bad), strings.Join(bad, ", "))
	}
}

// TestEveryFlagHasUsage: every flag on every verb has non-empty usage text,
// so `-h` is self-documenting. A registration that adds a flag without a
// description fails here.
func TestEveryFlagHasUsage(t *testing.T) {
	var bad []string
	walkCommands(newRootCmd(), func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if strings.TrimSpace(f.Usage) == "" {
				bad = append(bad, c.CommandPath()+" --"+f.Name)
			}
		})
	})
	if len(bad) > 0 {
		t.Errorf("%d flag(s) missing usage text: %s", len(bad), strings.Join(bad, ", "))
	}
}

// TestFlagNamingConventions enforces two CLAUDE.md CLI rules across the
// whole surface, so they can't silently erode:
//   - machine output is always --json, never --format.
//   - project scoping is a positional <pattern>, never a --project flag.
func TestFlagNamingConventions(t *testing.T) {
	var violations []string
	walkCommands(newRootCmd(), func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			switch f.Name {
			case "format":
				violations = append(violations, c.CommandPath()+" uses --format (must be --json)")
			case "project":
				// Sanctioned exception: `policy --project` does NOT scope the
				// verb's action -- it reads a specific repo's hand-authored
				// [policy] manifest table (documented in CLAUDE.md as
				// intentional). The positional-pattern rule is about the verb's
				// TARGET; policy's target is the global fleet policy, and
				// --project is a distinct "inspect this repo's manifest" input.
				if c.Name() == "policy" {
					break
				}
				// Second sanctioned exception: `chatsearch --project` (added
				// 2026-10-10 for the chat find bar's "This project" scope).
				// The rule assumes a free positional slot for the pattern
				// (resolveProject's exact/prefix/substring precedence), but
				// chatsearch's sole positional is already the free-text,
				// UNQUOTED, multi-word <query> (`strings.Join(args, " ")`) --
				// there is no slot left to disambiguate "project name" from
				// "first word of the query". It reuses the EXISTING
				// exec-family substring selector (selectExecProjects), the
				// same resolver --group/--tag already use on this verb, not
				// a new single-project dispatch path -- so it is not the
				// resolveProject reinvention this rule actually guards
				// against.
				if c.Name() == "chatsearch" {
					break
				}
				violations = append(violations, c.CommandPath()+" uses --project (scope by positional <pattern>)")
			}
		})
	})
	if len(violations) > 0 {
		t.Errorf("CLI-convention violations:\n  %s", strings.Join(violations, "\n  "))
	}
}

// TestJSONFlagIsBool: where a verb exposes --json it must be a boolean
// (the convention is a bare --json toggle, not --json=<value>).
func TestJSONFlagIsBool(t *testing.T) {
	var bad []string
	walkCommands(newRootCmd(), func(c *cobra.Command) {
		if f := c.Flags().Lookup("json"); f != nil && f.Value.Type() != "bool" {
			bad = append(bad, c.CommandPath()+" --json is "+f.Value.Type())
		}
	})
	if len(bad) > 0 {
		t.Errorf("--json must be a bool flag: %s", strings.Join(bad, ", "))
	}
}

// TestEveryVerbHelpRenders: `<verb> -h` produces non-empty output and no
// error for every command -- a blunt smoke test that the whole tree is
// wired up (no nil RunE on a leaf, no panic building usage).
func TestEveryVerbHelpRenders(t *testing.T) {
	walkCommands(newRootCmd(), func(c *cobra.Command) {
		if plumbingVerb(c.Name()) {
			return
		}
		var buf bytes.Buffer
		c.SetOut(&buf)
		c.SetErr(&buf)
		if err := c.Usage(); err != nil {
			t.Errorf("%s: usage render error: %v", c.CommandPath(), err)
		}
		if strings.TrimSpace(buf.String()) == "" {
			t.Errorf("%s: empty help output", c.CommandPath())
		}
	})
}

// TestTopLevelVerbsAreGrouped: every flag-carrying / user-facing top-level
// verb belongs to a `commandem -h` group (verbGroupID), so the grouped help
// never leaves a verb stranded under "Additional Commands". Aliases and
// plumbing are exempt.
func TestTopLevelVerbsAreGrouped(t *testing.T) {
	var ungrouped []string
	for _, c := range newRootCmd().Commands() {
		name := c.Name()
		if plumbingVerb(name) || c.Hidden || c.GroupID != "" {
			continue
		}
		ungrouped = append(ungrouped, name)
	}
	if len(ungrouped) > 0 {
		t.Errorf("%d top-level verb(s) not in a help group (add to verbGroupID): %s",
			len(ungrouped), strings.Join(ungrouped, ", "))
	}
}

// TestFlagPlaceholderIsSane guards against a pflag.UnquoteUsage footgun: it
// treats the FIRST backtick-quoted span anywhere in a flag's usage text as
// an intentional value placeholder (the convention `op --theater <name>`
// relies on), and otherwise falls back to the flag's type name. A usage
// string that happens to backtick-quote an EXAMPLE INVOCATION before any
// deliberate placeholder (e.g. "...the mode: `tell --theater <name>
// \"<message>\"`...") gets that whole example rendered as the placeholder
// instead -- `-h` then shows `--theater tell --theater <name> "<message>"`,
// a garbled, self-referential mess rather than a type or a short name.
//
// Found 2026-10-29 (pre-demo audit): `tell --theater` and `op --node` both
// had this shape. The fix is either removing the backticks (falls back to
// the type name) or moving a deliberate short placeholder like `<name>` to
// the FRONT of the usage text, as `op --theater` already does. This test
// pins the fix and catches any future usage string with the same mistake,
// walking the real cobra tree so it covers every flag-registration site.
func TestFlagPlaceholderIsSane(t *testing.T) {
	var bad []string
	walkCommands(newRootCmd(), func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			name, _ := pflag.UnquoteUsage(f)
			if strings.ContainsAny(name, " \t\n") {
				bad = append(bad, fmt.Sprintf("%s --%s renders placeholder %q", c.CommandPath(), f.Name, name))
			}
		})
	})
	if len(bad) > 0 {
		t.Errorf("%d flag(s) render a garbled (space-containing) usage placeholder -- move a deliberate `<name>`-style backtick span to the front of the usage text, or remove the backticks entirely:\n  %s",
			len(bad), strings.Join(bad, "\n  "))
	}
}
