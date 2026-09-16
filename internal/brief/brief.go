// Package brief renders and merges commandem's managed instruction
// block into a project's CLAUDE.md.
//
// Problem it solves: registered projects have no awareness of commandem
// / commandem.toml, and there's no way to propagate a standing
// directive (e.g. an iCloud-hygiene rule) to every project. commandem
// already owns a committed per-project contract (commandem.toml /
// SPEC); this extends that to the project's *agent instructions*:
// a single delimited block in CLAUDE.md that commandem owns and
// regenerates, leaving everything the user wrote untouched.
//
// All logic here is pure (content in -> content + action out) so the
// marker surgery is unit-tested without touching the filesystem; the
// command layer owns IO and the dry-run/--apply gate.
package brief

import "strings"

// Markers are HTML comments: invisible in rendered Markdown,
// unambiguous to find, and stable across regenerations. Everything
// BETWEEN them is commandem-owned; everything outside is the user's and
// is never modified.
const (
	StartMarker = "<!-- commandem:managed:start -->"
	EndMarker   = "<!-- commandem:managed:end -->"
	// Legacy markers written before the Polaris->Commandem rename. Merge still
	// FINDS them so an existing CLAUDE.md block is located and UPGRADED to the
	// new markers on the next `brief` (the block always writes the new pair);
	// it never leaves a repo with an orphaned legacy block.
	legacyStartMarker = "<!-- polaris:managed:start -->"
	legacyEndMarker   = "<!-- polaris:managed:end -->"
)

// Action is the classification of what a Merge would do (the dry-run
// vocabulary).
type Action string

const (
	ActionCreate Action = "create"  // no CLAUDE.md -> write one with just the block
	ActionAppend Action = "append"  // CLAUDE.md exists, no block -> append (prose preserved)
	ActionUpdate Action = "update"  // block exists, content changed -> replace in place
	ActionInSync Action = "in-sync" // block exists and is byte-identical -> no write
	ActionSkip   Action = "skip"    // malformed markers -> refuse surgery, user must fix
)

// RenderBlock builds the full managed block (markers included) from
// the user's directives text. The commandem-awareness preamble is
// fixed; `directives` is spliced in verbatim (trimmed). It is
// deliberately project-agnostic - identical across every project so a
// rename never churns the block.
//
// A SINGLE leading HTML comment in the directives source is treated
// as guidance for editing the directives file itself (the scaffold
// writes one) and is stripped, NOT propagated - otherwise that
// file-meta note leaks into every project's CLAUDE.md. Only the
// first, only if the (trimmed) content starts with it, and only when
// it is properly closed (an unterminated `<!--` is left as-is rather
// than silently swallowing the whole file).
func RenderBlock(directives string) string {
	d := StripLeadingComment(directives)
	if d == "" {
		d = "_(none yet - edit the directives file and re-run `commandem brief`.)_"
	}
	var b strings.Builder
	b.WriteString(StartMarker)
	b.WriteString("\n<!-- Managed by `commandem brief`. Do not edit between these markers;\n")
	b.WriteString("     edit the commandem directives file and re-run `commandem brief`. -->\n\n")
	b.WriteString("## Polaris\n\n")
	b.WriteString("This project is tracked by **polaris**, a cross-project command\n")
	b.WriteString("center. Its machine contract is `commandem.toml` at the repo root\n")
	b.WriteString("(mode, commands, conventions - see it / SPEC.md). Polaris\n")
	b.WriteString("coordinates status and dispatch across projects and propagates\n")
	b.WriteString("the standing directives below to every tracked project.\n\n")
	b.WriteString("### Standing directives\n\n")
	// A BLANK line must separate the directives prose from the end marker.
	// Without it Prettier (which several repos gate pushes on) reports the
	// file unformatted -- it wants a blank line before an HTML comment -- so
	// a brief sync broke `prettier --check` in every such repo. TrimRight
	// first so a directives file that already ends in newlines cannot stack
	// them into a multi-blank gap.
	b.WriteString(strings.TrimRight(d, "\n"))
	b.WriteString("\n\n")
	b.WriteString(EndMarker)
	return b.String()
}

// Merge splices `block` into `existing` CLAUDE.md content and reports
// what it did. Pure: no IO. Guarantees:
//   - content OUTSIDE the markers is preserved byte-for-byte;
//   - if the block is already byte-identical -> ActionInSync, no change;
//   - ambiguous markers (not exactly one start AND one end, or end
//     before start) -> ActionSkip, existing returned unchanged: never
//     corrupt a hand-edited OR self-referential file (prose quoting
//     the literal marker, e.g. docs about `brief`).
func Merge(existing, block string) (result string, action Action) {
	// Prefer the current markers; fall back to the legacy pair so a pre-rename
	// block is found and replaced with a new-marker block (block always carries
	// the current markers, so this upgrades in place).
	startM, endM := StartMarker, EndMarker
	if !strings.Contains(existing, StartMarker) && strings.Contains(existing, legacyStartMarker) {
		startM, endM = legacyStartMarker, legacyEndMarker
	}
	si := strings.Index(existing, startM)
	ei := strings.Index(existing, endM)
	sc := strings.Count(existing, startM)
	ec := strings.Count(existing, endM)

	switch {
	case strings.TrimSpace(existing) == "":
		return block + "\n", ActionCreate

	case sc == 0 && ec == 0:
		// No managed block yet: append, preserving every existing byte.
		sep := "\n\n"
		if strings.HasSuffix(existing, "\n\n") {
			sep = ""
		} else if strings.HasSuffix(existing, "\n") {
			sep = "\n"
		}
		return existing + sep + block + "\n", ActionAppend

	case sc != 1 || ec != 1 || ei < si:
		// Ambiguous: not exactly one marker pair, or end-before-start.
		// Covers a hand-edited boundary AND the self-referential case -
		// prose that QUOTES the literal marker (e.g. docs explaining
		// `brief`) yields >1 start, and blind first-occurrence surgery
		// would silently delete every line between the prose mention
		// and the real block. Refuse and report; the user resolves.
		return existing, ActionSkip

	default:
		endAfter := ei + len(endM)
		newContent := existing[:si] + block + existing[endAfter:]
		if newContent == existing {
			return existing, ActionInSync
		}
		return newContent, ActionUpdate
	}
}
