package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedDebriefFixture writes a run in agents.json and a receipt, hermetically.
func seedDebriefFixture(t *testing.T, c *cli, runs []map[string]any, receipts []map[string]any) {
	t.Helper()
	writeJSONFile(t, supportPath(c.home, "agents.json"), map[string]any{"schema_version": 2, "agents": map[string]any{}, "runs": runs})
	var lines []string
	for _, r := range receipts {
		b, _ := json.Marshal(r)
		lines = append(lines, string(b))
	}
	if err := os.MkdirAll(filepath.Dir(supportPath(c.home, "receipts.jsonl")), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, supportPath(c.home, "receipts.jsonl"), strings.Join(lines, "\n")+"\n")
}

func TestDebriefVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	end := time.Now().UTC().Add(-time.Minute)
	seedDebriefFixture(t, c,
		[]map[string]any{{"run_id": "r-ok", "project": "alpha", "task": "do it with key sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789",
			"phase": "done", "ended_at": end, "enqueued_at": end}, {"run_id": "r-bad", "project": "alpha", "task": "t", "verify_cmd": "make test", "phase": "failed", "ended_at": end, "enqueued_at": end}},
		[]map[string]any{{"run_id": "r-ok", "project": "alpha", "task": "t", "kind": "autopilot", "reason": "sentinel", "turns": 3, "finished_at": end},
			{"run_id": "r-bad", "project": "alpha", "task": "t", "kind": "autopilot", "reason": "max-turns", "verify_fails": 2, "finished_at": end}})

	out, stderr, code := c.run("debrief", "r-ok")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "Unverified") || strings.Contains(out, "abcdefghijklmnop") {
		t.Fatalf("no-gate run must read unverified and redact:\n%s", out)
	}

	out, _, code = c.run("debrief", "r-bad", "--json")
	if code != 0 {
		t.Fatal(code)
	}
	var v struct {
		Debrief struct {
			SchemaVersion int `json:"schema_version"`
			Gate          struct{ State, Source string }
			Evidence      struct{ State string }
			Next          []struct {
				ID        string
				Available bool
				Argv      []string
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	d := v.Debrief
	if d.SchemaVersion != 1 || d.Gate.State != "failed" || d.Gate.Source != "verify_command" {
		t.Fatalf("%+v", d)
	}
	for _, n := range d.Next {
		if n.ID == "retry" && (!n.Available || strings.Join(n.Argv, " ") != "commandem retry --run r-bad") {
			t.Fatalf("retry %+v", n)
		}
	}

	// Errors: unknown run, fleet-namespaced run. Clean stdout, non-zero exit.
	for _, id := range []string{"nope", "node:r1"} {
		out, stderr, code = c.run("debrief", id, "--json")
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem:") {
			t.Fatalf("%s: code=%d out=%q err=%q", id, code, out, stderr)
		}
	}
	// Also allowed as a read for a plugin / unattended run.
	if _, stderr, code = c.runEnv([]string{"COMMANDEM_PLUGIN=1", "COMMANDEM_AGENT_RUN=1"}, "debrief", "r-ok"); code != 0 {
		t.Fatalf("read refused under gates: %s", stderr)
	}
}

func TestRoadmapExpectIDGuardsPositionalSet(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("roadmap", "alpha", "--add", "First", "--status", "now"); code != 0 {
		t.Fatalf("add: %s", stderr)
	}
	out, _, _ := c.run("roadmap", "alpha", "--json")
	var v struct {
		Missions []struct{ Id string } `json:"missions"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.Missions) != 1 || v.Missions[0].Id == "" {
		t.Fatalf("roadmap json: %v\n%s", err, out)
	}
	id := v.Missions[0].Id
	if _, stderr, code := c.run("roadmap", "alpha", "--expect-id", id, "--status", "done"); code == 0 || !strings.Contains(stderr, "--expect-id only guards --set") {
		t.Fatalf("--expect-id without --set must refuse: code=%d %s", code, stderr)
	}
	if _, stderr, code := c.run("roadmap", "alpha", "--set", "1", "--expect-id", "m-00000000", "--status", "done"); code == 0 || !strings.Contains(stderr, "Nothing was edited") {
		t.Fatalf("wrong id must refuse: code=%d %s", code, stderr)
	}
	if out, _, _ := c.run("roadmap", "alpha", "--json"); strings.Contains(out, `"status": "done"`) {
		t.Fatal("refused edit still changed the Mission")
	}
	if _, stderr, code := c.run("roadmap", "alpha", "--set", "1", "--expect-id", id, "--status", "done"); code != 0 {
		t.Fatalf("matching id must edit: %s", stderr)
	}
}
