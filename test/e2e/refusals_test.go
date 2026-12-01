package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

type refusalsOut struct {
	Refusals struct {
		Total    int            `json:"total"`
		BySource map[string]int `json:"by_source"`
		ByRule   map[string]int `json:"by_rule"`
	} `json:"refusals"`
}

func readRefusals(t *testing.T, c *cli) refusalsOut {
	t.Helper()
	out, stderr, code := c.run("refusals", "--json")
	if code != 0 {
		t.Fatalf("refusals --json: exit=%d stderr=%q", code, stderr)
	}
	var r refusalsOut
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("refusals json: %v: %s", err, out)
	}
	return r
}

func TestRefusalsEmptyThenCountsBuildSlotRefusal(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if r := readRefusals(t, c); r.Refusals.Total != 0 {
		t.Fatalf("fresh home must count nothing: %+v", r)
	}
	// A relative slot dir is a refusal the build-slot path issues.
	_, stderr, code := c.runEnv([]string{"COMMANDEM_SLOT_SUPPORT_DIR=relative-slots"}, "slot", "run", "--", "echo", "SECRETARG")
	if code != 1 || !strings.Contains(stderr, "relative") {
		t.Fatalf("slot refusal changed: exit=%d stderr=%q", code, stderr)
	}
	r := readRefusals(t, c)
	if r.Refusals.Total != 1 || r.Refusals.BySource["build_slot"] != 1 || r.Refusals.ByRule["build_slot/slot_dir"] != 1 {
		t.Fatalf("summary = %+v", r)
	}
	out, _, _ := c.run("refusals")
	if !strings.Contains(out, "build_slot") || strings.Contains(out, "SECRETARG") {
		t.Fatalf("text output = %q", out)
	}
	if _, _, code := c.run("refusals", "--since", "nonsense"); code != 2 {
		t.Fatalf("bad --since must be a usage error, got %d", code)
	}
}

func TestAnnounceBounceIsStructuralAndCounted(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if _, stderr, code := c.run("add", c.gitRepo("bounce-fixture")); code != 0 {
		t.Fatalf("add: %q", stderr)
	}
	// Refused without the structure: nothing is staged or counted.
	for _, args := range [][]string{
		{"announce", "--yes", "--json", "--kind", "bounce", "--", "bounce-fixture", "sent back"},
		{"announce", "--yes", "--json", "--kind", "bounce", "--branch", "agent/x", "--reason-class", "vibes", "--", "bounce-fixture", "sent back"},
		{"announce", "--yes", "--json", "--kind", "status", "--branch", "agent/x", "--", "bounce-fixture", "hello"},
	} {
		if out, _, code := c.run(args...); code != 2 || out != "" {
			t.Fatalf("%v: exit=%d stdout=%q, want exit 2 and clean stdout", args, code, out)
		}
	}
	if r := readRefusals(t, c); r.Refusals.Total != 0 {
		t.Fatalf("a refused bounce must not be counted: %+v", r)
	}
	out, stderr, code := c.run("announce", "--yes", "--json", "--kind", "bounce", "--branch", "agent/claude-5-x", "--reason-class", "tests_failed", "--to", "claude", "--", "bounce-fixture", "go test failed: see log")
	if code != 0 {
		t.Fatalf("bounce: exit=%d stderr=%q", code, stderr)
	}
	var res struct {
		Staged int `json:"staged"`
		Bounce struct {
			Branch      string `json:"branch"`
			ReasonClass string `json:"reason_class"`
			To          string `json:"to"`
		} `json:"bounce"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if res.Staged != 1 || res.Bounce.Branch != "agent/claude-5-x" || res.Bounce.ReasonClass != "tests_failed" || res.Bounce.To != "claude" {
		t.Fatalf("announce json = %s", out)
	}
	r := readRefusals(t, c)
	if r.Refusals.BySource["bounce"] != 1 || r.Refusals.ByRule["bounce/tests_failed"] != 1 {
		t.Fatalf("summary = %+v", r)
	}
	// An ordinary note stays byte-for-byte free of the bounce key.
	plain, _, code := c.run("announce", "--yes", "--json", "--", "bounce-fixture", "hello")
	if code != 0 || strings.Contains(plain, `"bounce":`) {
		t.Fatalf("plain note json = %q (exit %d)", plain, code)
	}
}
