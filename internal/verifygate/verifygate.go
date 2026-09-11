// Package verifygate suggests DELIVERABLE-ASSERTING --verify gates from a task
// description (phase 384). The fan-out lesson (2026-09-05,
// feedback-fanout-gate-and-budget): `go build ./... && go test ./...` PASSES ON
// THE UNCHANGED REPO, so a vacuous gate blesses a no-op -- two agents no-op-
// gamed it in prod, the the study verifier-design thesis in the wild. A gate the
// work is graded on must FAIL when the deliverable is absent.
//
// Suggest is deterministic (no model call): it mines the task for the concrete
// nouns a gate can key on -- a new verb, a symbol, a file -- and returns
// candidate gates that only pass once that noun exists, plus a generic
// new-named-test template. The UI renders these as pickable chips at dispatch;
// the CLI prints them as a stderr hint when a fan-out runs without --verify.
package verifygate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// "a `foo` verb/command/subcommand", "the foo command", "add a foo flag"
	reVerb = regexp.MustCompile("(?i)`?([a-z][a-z0-9-]{2,})`?\\s+(?:verb|command|subcommand)")
	reFlag = regexp.MustCompile("(?i)(?:a |the |add )`?(--[a-z][a-z0-9-]+)`?\\s*(?:flag|option)?")
	// "implement Foo", "a function Foo", "the Foo type/struct/func", "Foo()"
	reSymbol = regexp.MustCompile("`?\\b([A-Z][A-Za-z0-9_]{2,})\\b`?\\s*(?:\\(|function|func|type|struct|method)")
	// a source file mentioned by name
	reFile = regexp.MustCompile("`?\\b([a-zA-Z0-9_./-]+\\.(?:go|swift|py|ts|js|rs|md))`?")
	// "a test", "add tests", "a Test... "
	reTest = regexp.MustCompile("(?i)\\b(test|tests|Test[A-Za-z0-9_]+)\\b")
)

// Suggest returns candidate deliverable-asserting gates for one task, most-
// specific first, capped at a handful. Empty only for a task with no minable
// noun (then the caller shows the generic templates from Generic()).
func Suggest(task string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(g string) {
		if g != "" && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}

	if m := reVerb.FindStringSubmatch(task); m != nil {
		// A new verb must at least respond to --help with exit 0.
		add(fmt.Sprintf("commandem %s --help >/dev/null", m[1]))
	}
	if m := reFlag.FindStringSubmatch(task); m != nil {
		// A new flag must be registered (appears in the verb's help).
		add(fmt.Sprintf("commandem --help 2>&1 | grep -q -- '%s'", m[1]))
	}
	if m := reSymbol.FindStringSubmatch(task); m != nil {
		add(fmt.Sprintf("grep -rqE '(func|type|struct|class|def) %s' .", m[1]))
	}
	if m := reFile.FindStringSubmatch(task); m != nil {
		add(fmt.Sprintf("test -f %s", m[1]))
	}
	if reTest.MatchString(task) {
		add("go test ./... -run <YourNewTest>   # name the test the task must add")
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// Generic returns the archetype templates, always safe to show as a starting
// point when Suggest mines nothing task-specific.
func Generic() []string {
	return []string{
		"commandem <newverb> --help >/dev/null   # the verb exists and runs",
		"grep -rq '<NewSymbol>' <file>            # the code was written",
		"go test ./... -run <NewTest>             # a named test the task adds passes",
	}
}

// Hint is the one-block stderr nudge printed when a fan-out runs without a
// --verify gate: it states the trap and lists suggestions for the given tasks.
func Hint(tasks []string) string {
	var b strings.Builder
	b.WriteString("commandem: no --verify gate set. `go build && go test` PASSES ON THE\n")
	b.WriteString("  UNCHANGED REPO, so it accepts a no-op -- a gate must FAIL when the work\n")
	b.WriteString("  is absent. Suggested deliverable-asserting gates:\n")
	any := false
	for _, t := range tasks {
		for _, g := range Suggest(t) {
			fmt.Fprintf(&b, "    --verify %q\n", g)
			any = true
		}
	}
	if !any {
		for _, g := range Generic() {
			fmt.Fprintf(&b, "    --verify %q\n", g)
		}
	}
	return b.String()
}
