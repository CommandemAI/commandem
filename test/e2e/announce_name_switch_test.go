package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// `announce name switch` renames a provider-named tab after its agent changes
// and posts notices, so it is refused inside an unattended run or a plugin.
func TestAnnounceNameSwitch(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if out, errOut, code := c.run("announce", "name", "ensure", "alpha", "codex", "alpha", "--json"); code != 0 {
		t.Fatalf("ensure: exit %d %s %s", code, out, errOut)
	}
	type result struct {
		Switch struct {
			Renamed bool   `json:"renamed"`
			DryRun  bool   `json:"dry_run"`
			Old     string `json:"old"`
			New     string `json:"new"`
		} `json:"switch"`
	}
	decode := func(out string) result {
		t.Helper()
		var r result
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		return r
	}

	// Dry run shows the plan and writes nothing.
	out, _, code := c.run("announce", "name", "switch", "alpha", "alpha", "claude", "--dry-run", "--json")
	if r := decode(out); code != 0 || !r.Switch.Renamed || !r.Switch.DryRun || r.Switch.New != "alpha-claude" {
		t.Fatalf("dry run: exit %d %+v", code, r)
	}
	if ls, _, _ := c.run("announce", "name", "ls", "--json"); strings.Contains(ls, "alpha-claude") {
		t.Fatalf("a dry run must not rename:\n%s", ls)
	}

	// Refused inside an unattended agent run or a plugin, with clean stdout.
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		out, errOut, code := c.runEnv([]string{marker}, "announce", "name", "switch", "alpha", "alpha", "claude", "--json")
		if code == 0 || out != "" || !strings.Contains(errOut, "refused") {
			t.Fatalf("%s must be refused with clean stdout: exit %d out=%q err=%q", marker, code, out, errOut)
		}
	}

	// A real switch renames, and the old name stays reachable as an alias.
	out, _, code = c.run("announce", "name", "switch", "alpha", "alpha", "claude", "--json")
	if r := decode(out); code != 0 || !r.Switch.Renamed || r.Switch.Old != "alpha-codex" || r.Switch.New != "alpha-claude" {
		t.Fatalf("switch: exit %d %+v", code, r)
	}
	ls, _, _ := c.run("announce", "name", "ls", "--json")
	if !strings.Contains(ls, "alpha-claude") || !strings.Contains(ls, `"alias_for": "alpha-claude"`) {
		t.Fatalf("old name must remain as an alias:\n%s", ls)
	}

	// Switching to the same provider again changes nothing.
	out, _, code = c.run("announce", "name", "switch", "alpha", "alpha", "claude", "--json")
	if r := decode(out); code != 0 || r.Switch.Renamed {
		t.Fatalf("repeat switch must be a no-op: exit %d %+v", code, r)
	}
}
