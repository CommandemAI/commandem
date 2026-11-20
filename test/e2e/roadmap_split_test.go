package e2e

import "testing"

func TestRoadmapSplitRoundTrip(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.run(append([]string{"roadmap"}, args...)...)
		if code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		return out
	}
	run("alpha", "--add", "Split fixture", "--status", "now")
	run("alpha", "--set", "1", "--add-comment", "The comment survives.")
	run("alpha", "--set", "1", "--add-task", "The task survives.")
	before := run("alpha", "--json")
	run("migrate", "alpha")
	if got := run("alpha", "--json"); got != before {
		t.Fatal("dry run changed the roadmap")
	}
	run("migrate", "alpha", "--apply")
	run("migrate", "alpha", "--apply")
	if got := run("alpha", "--json"); got != before {
		t.Fatalf("split roadmap JSON changed: %s", got)
	}
	run("unsplit", "alpha", "--apply")
	if got := run("alpha", "--json"); got != before {
		t.Fatalf("restored roadmap JSON changed: %s", got)
	}
}
