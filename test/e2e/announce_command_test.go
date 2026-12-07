package e2e

import (
	"strings"
	"testing"
)

// `announce --command` is for the owner at a terminal or the current Admiral
// only. A script (no terminal) and an unattended agent run are refused, an
// unknown command is refused, and nothing is staged in any of those cases.
func TestAnnounceCommandRefusals(t *testing.T) {
	const lane = "claude@11111111-1111-4111-8111-111111111111"
	c := newCLI(t)
	if _, stderr, code := c.run("add", c.gitRepo("cmd-proj")); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	cases := []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"unknown command", nil, []string{"announce", "--command", "clear", "--to", lane, "cmd-proj"}, "not a command"},
		{"agent run", []string{"COMMANDEM_AGENT_RUN=1"}, []string{"announce", "--command", "compact", "--to", lane, "cmd-proj"}, "agent run"},
		{"plugin", []string{"COMMANDEM_PLUGIN=1"}, []string{"announce", "--command", "compact", "--to", lane, "cmd-proj"}, "plugin"},
		{"needs an exact lane", nil, []string{"announce", "--command", "compact", "--to", "claude", "cmd-proj"}, "exact live"},
		{"no message allowed with a draft flag", nil, []string{"announce", "--command", "compact", "--draft", "--to", lane, "cmd-proj"}, "does not apply"},
		{"script without a terminal", nil, []string{"announce", "--command", "compact", "--to", lane, "cmd-proj"}, "lane control"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, code := c.runEnv(tc.env, tc.args...)
			if code == 0 || !strings.Contains(stderr, tc.want) || strings.Contains(out, "Staged") {
				t.Fatalf("exit=%d stdout=%q stderr=%q (want refusal containing %q)", code, out, stderr, tc.want)
			}
		})
	}
	if out, _, code := c.run("announce", "--history", "--json"); code != 0 || strings.Contains(out, "compact") {
		t.Fatalf("nothing should be staged: %q (exit %d)", out, code)
	}
}

// `announce --command reload` restarts one lane's chat process and resumes its
// session. It needs the same lane-control authority and a reason, and it is
// refused for every other caller. Nothing is staged in any refused case.
func TestAnnounceReloadRefusals(t *testing.T) {
	const lane = "claude@11111111-1111-4111-8111-111111111111"
	c := newCLI(t)
	if _, stderr, code := c.run("add", c.gitRepo("reload-proj")); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	base := []string{"announce", "--command", "reload", "--to", lane, "reload-proj"}
	cases := []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"needs a reason", nil, base, "--reason"},
		{"reason must be one line", nil, []string{"announce", "--command", "reload", "--reason", "a\nb", "--to", lane, "reload-proj"}, "one line"},
		{"agent run", []string{"COMMANDEM_AGENT_RUN=1"}, []string{"announce", "--command", "reload", "--reason", "x", "--to", lane, "reload-proj"}, "agent run"},
		{"plugin", []string{"COMMANDEM_PLUGIN=1"}, []string{"announce", "--command", "reload", "--reason", "x", "--to", lane, "reload-proj"}, "plugin"},
		{"exact lane only", nil, []string{"announce", "--command", "reload", "--reason", "x", "--to", "claude", "reload-proj"}, "exact live"},
		{"script without a terminal", nil, []string{"announce", "--command", "reload", "--reason", "x", "--to", lane, "reload-proj"}, "lane control"},
		{"named lane is judged on authority first", nil, []string{"announce", "--command", "reload", "--reason", "x", "--to", "@some-lane", "reload-proj"}, "lane control"},
		{"force and reason do not apply to compact", nil, []string{"announce", "--command", "compact", "--reason", "x", "--to", lane, "reload-proj"}, "not apply"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, code := c.runEnv(tc.env, tc.args...)
			if code == 0 || !strings.Contains(stderr, tc.want) || strings.Contains(out, "Staged") {
				t.Fatalf("exit=%d stdout=%q stderr=%q (want refusal containing %q)", code, out, stderr, tc.want)
			}
		})
	}
	if out, _, code := c.run("announce", "--history", "--json"); code != 0 || strings.Contains(out, "reload") {
		t.Fatalf("nothing should be staged: %q (exit %d)", out, code)
	}
}
