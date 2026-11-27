package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type driftHealthOut struct {
	Projects []struct {
		Name   string `json:"name"`
		Checks []struct {
			Name    string `json:"name"`
			Status  string `json:"status"`
			State   string `json:"state"`
			Message string `json:"message"`
		} `json:"checks"`
	} `json:"projects"`
	DirectiveDrift struct {
		Counts   map[string]int `json:"counts"`
		Projects []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"projects"`
	} `json:"directive_drift"`
}

func driftHealth(t *testing.T, c *cli, project string) driftHealthOut {
	t.Helper()
	out, _, _ := c.run("health", project, "--check", "directive_drift", "--json")
	var v driftHealthOut
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("health --json not valid JSON: %v\n%s", err, out)
	}
	return v
}

// The directive_drift check walks missing -> current -> deferred through the
// real binary, and the additive top-level object carries the counts.
func TestHealthDirectiveDrift(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")

	v := driftHealth(t, c, "alpha")
	if len(v.Projects) != 1 || len(v.Projects[0].Checks) != 1 || v.Projects[0].Checks[0].State != "missing" {
		t.Fatalf("no guidance file must read missing: %+v", v.Projects)
	}
	if v.DirectiveDrift.Counts["missing"] != 1 || len(v.DirectiveDrift.Projects) != 1 {
		t.Fatalf("additive directive_drift object: %+v", v.DirectiveDrift)
	}

	if out, errOut, code := c.run("brief", "alpha", "--apply"); code != 0 {
		t.Fatalf("brief --apply exit %d: %s%s", code, out, errOut)
	}
	if st := driftHealth(t, c, "alpha").Projects[0].Checks[0]; st.State != "current" || st.Status != "pass" {
		t.Fatalf("after brief --apply the block is current: %+v", st)
	}

	// Commit the block, then edit it locally: stale AND dirty tracked guidance.
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "guidance"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	path := filepath.Join(dir, "CLAUDE.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "\n", "\nlocal tamper inside the block\n", 3)), 0o644); err != nil {
		t.Fatal(err)
	}
	// brief --apply refuses, and the refusal is a health finding at once
	// (health.json), before any health audit has run since the edit.
	if _, _, code := c.run("brief", "alpha", "--apply"); code == 0 {
		t.Fatal("brief --apply must exit non-zero for a deferred project")
	}
	state, err := os.ReadFile(filepath.Join(supportPath(c.home), "health.json"))
	if err != nil || !strings.Contains(string(state), "dirty_tracked_guidance") {
		t.Fatalf("the brief deferral must be recorded as a health finding: err=%v\n%s", err, state)
	}
	st := driftHealth(t, c, "alpha").Projects[0].Checks[0]
	if st.State != "deferred" || !strings.Contains(st.Message, "dirty_tracked_guidance") {
		t.Fatalf("dirty tracked stale guidance must read deferred with its cause: %+v", st)
	}
}
