package main

import (
	"fmt"
	"os"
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
