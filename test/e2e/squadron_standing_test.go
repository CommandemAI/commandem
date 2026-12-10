package e2e

// e2e for the Admiral's Guard duty states: `squadron new --standing` and
// `squadron duty`. Token-free: nothing here starts an agent.

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func squadronDutyJSON(t *testing.T, c *cli, args ...string) map[string]any {
	t.Helper()
	out, stderr, code := c.run(append([]string{"squadron", "duty"}, append(args, "--json")...)...)
	if code != 0 {
		t.Fatalf("duty %v: exit %d: %s", args, code, stderr)
	}
	var r struct {
		D map[string]any `json:"squadron_duty"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.D == nil {
		t.Fatalf("duty --json must carry squadron_duty: %v\n%s", err, out)
	}
	return r.D
}

func squadronMemberJSON(t *testing.T, c *cli, id, member string) map[string]any {
	t.Helper()
	for _, m := range squadronShowJSON(t, c, id)["members"].([]any) {
		if mm := m.(map[string]any); mm["id"] == member {
			return mm
		}
	}
	t.Fatalf("member %s missing from show --json", member)
	return nil
}

func TestSquadronStandingNewIsIdempotent(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	first, stderr, code := c.run("squadron", "new", "alpha", "--standing")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(first), "sq-") {
		t.Fatalf("new --standing: %d %q %s", code, first, stderr)
	}
	second, _, code := c.run("squadron", "new", "alpha", "--standing")
	if code != 0 || strings.TrimSpace(second) != strings.TrimSpace(first) {
		t.Fatalf("second new --standing must return the same board: %q vs %q", second, first)
	}
	if sq := squadronShowJSON(t, c, strings.TrimSpace(first)); sq["standing"] != true {
		t.Fatalf("board is not standing: %v", sq["standing"])
	}
}

func TestSquadronDutyStandbyParkedActive(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	out, _, _ := c.run("squadron", "new", "alpha", "--standing", "--as", "coordinator")
	id := strings.TrimSpace(out)
	if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", "builder"); code != 0 {
		t.Fatalf("join: %s", stderr)
	}
	d := squadronDutyJSON(t, c, "alpha", "--as", "builder", "--standby", "--reason", "idle")
	if d["duty"] != "standby" || d["changed"] != true || d["member"] != "builder" || d["squadron"] != id || d["duty_since"] == nil {
		t.Fatalf("standby: %v", d)
	}
	// show --json carries the stored duty.
	if m := squadronMemberJSON(t, c, id, "builder"); m["duty"] != "standby" || m["duty_reason"] != "idle" || m["duty_since"] == nil {
		t.Fatalf("show --json must carry duty, duty_since, duty_reason: %v", m)
	}
	if d := squadronDutyJSON(t, c, "alpha", "--as", "builder", "--standby", "--reason", "idle"); d["changed"] != false {
		t.Fatalf("repeat must not change: %v", d)
	}
	if d := squadronDutyJSON(t, c, "alpha", id, "--as", "builder", "--parked"); d["duty"] != "parked" || d["changed"] != true {
		t.Fatalf("parked: %v", d)
	}
	if d := squadronDutyJSON(t, c, "alpha", "--as", "builder", "--active"); d["duty"] != "active" {
		t.Fatalf("active: %v", d)
	}
	if _, stderr, code := c.run("squadron", "duty", "alpha", "--as", "builder"); code == 0 {
		t.Fatalf("duty without a state must be refused (%s)", stderr)
	}
}

func TestSquadronDutyRefusedOnNonStandingBoard(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", "builder"); code != 0 {
		t.Fatalf("join: %s", stderr)
	}
	out, stderr, code := c.run("squadron", "duty", "alpha", id, "--as", "builder", "--standby", "--json")
	if code == 0 || strings.TrimSpace(out) != "" || !strings.Contains(stderr, "commandem:") || !strings.Contains(stderr, "standing") {
		t.Fatalf("duty on a non-standing board: code %d stdout %q stderr %q", code, out, stderr)
	}
}

func TestSquadronDutyClaimWakesAndHoldsActive(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"alpha\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Synthetic work\"\nstatus = \"now\"\n[[mission.task]]\ntitle = \"First\"\n[[mission.task]]\ntitle = \"Second\"\n")
	out, stderr, code := c.run("squadron", "new", "alpha", "--standing", "--mission", "m-1234abcd", "--as", "coordinator")
	if code != 0 {
		t.Fatalf("new: %s", stderr)
	}
	id := strings.TrimSpace(out)
	if _, stderr, code := c.run("squadron", "queue", id, "--resume"); code != 0 {
		t.Fatalf("resume: %s", stderr)
	}
	if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", "builder"); code != 0 {
		t.Fatalf("join: %s", stderr)
	}
	squadronDutyJSON(t, c, "alpha", id, "--as", "builder", "--standby")
	if m := squadronMemberJSON(t, c, id, "builder"); m["duty"] != "standby" {
		t.Fatalf("precondition: standby, got %v", m["duty"])
	}
	if _, stderr, code := c.run("squadron", "claim", id, "--as", "builder"); code != 0 {
		t.Fatalf("claim: %s", stderr)
	}
	if d := squadronMemberJSON(t, c, id, "builder")["duty"]; d != "active" {
		t.Fatalf("a claim must wake the member to active, got %v", d)
	}
	if _, stderr, code := c.run("squadron", "duty", "alpha", id, "--as", "builder", "--standby"); code == 0 || !strings.Contains(stderr, "claim") {
		t.Fatalf("standby with a claim must be refused: %d %s", code, stderr)
	}
}
