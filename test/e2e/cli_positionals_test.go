package e2e

import (
	"strings"
	"testing"
)

// Stray positionals and "no project matches" wording (Fable surfaces audit
// 2026-12-04, item g). Trigger: `commandem queue zzznope` printed the whole
// queue and ignored the argument, so a typo that LOOKS like a scoping pattern
// silently did something else; and the same unknown project was reported three
// different ways ("no project matches X", "no project matched X", "no project
// matching X") depending on the verb.

// Verbs whose handlers discard their positional arguments entirely. A stray
// positional on any of them is refused with a clear message and exit 2.
var noPositionalVerbs = []string{"version", "projects", "usage", "history", "claude-check", "screenshots", "queue"}

func TestStrayPositionalsAreRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	for _, verb := range noPositionalVerbs {
		out, errb, code := c.run(verb, "zzznope")
		if code == 0 {
			t.Errorf("%s zzznope was accepted (exit 0); a stray positional must be refused", verb)
			continue
		}
		if code != 2 || !strings.HasPrefix(errb, "commandem: ") || !strings.Contains(errb, "takes no arguments") || !strings.Contains(errb, "zzznope") {
			t.Errorf("%s zzznope: want exit 2 and `commandem: %s takes no arguments (got \"zzznope\")`, got exit %d: %q", verb, verb, code, errb)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%s zzznope: stdout must stay clean on a refusal, got %q", verb, out)
		}
	}
}

// Controls: the same verbs still run without the stray argument, and queue keeps
// its one real positional (the run id after --timeline).
func TestNoPositionalVerbsStillRunWithoutOne(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if _, errb, code := c.run("queue"); code != 0 {
		t.Fatalf("queue must still run (exit %d): %s", code, errb)
	}
	if _, errb, code := c.run("version"); code != 0 {
		t.Fatalf("version must still run (exit %d): %s", code, errb)
	}
	_, errb, _ := c.run("queue", "--timeline", "no-such-run")
	if strings.Contains(errb, "takes no arguments") {
		t.Fatalf("queue --timeline <run-id> takes a positional and must not be refused as stray: %q", errb)
	}
}

// One helper, one wording: every project-scoped verb reports an unknown project
// as `commandem: no project matches '<p>'.`
func TestNoProjectMatchWordingIsTheSameEverywhere(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("wording-fixture") // a non-empty registry, so the verbs reach the no-match path
	for _, verb := range []string{"health", "monitor", "vulns", "codescan", "deps", "agents", "skills", "status"} {
		_, errb, code := c.run(verb, "zzznope")
		if code == 0 {
			t.Errorf("%s zzznope: an unknown project must be a non-zero exit", verb)
		}
		if !strings.Contains(errb, "commandem: no project matches 'zzznope'.") {
			t.Errorf("%s zzznope: want the shared wording `commandem: no project matches 'zzznope'.`, got %q", verb, errb)
		}
	}
}
