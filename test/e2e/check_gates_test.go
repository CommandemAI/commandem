package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// `check --last --json` keeps its frozen "report" shape and adds "gates":
// the newest real gate result per source. A 70-day-old stored report is
// stale (never passing) next to a fresh nightly pass.
func TestCheckLastJSONAddsGates(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "gates-e2e"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \""+name+"\"\ncheck_command = \"true\"\n")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	old := time.Now().UTC().Add(-70 * 24 * time.Hour).Format(time.RFC3339)
	if err := os.MkdirAll(filepath.Dir(supportPath(c.home, "check_state.json")), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, supportPath(c.home, "check_state.json"), `{"schema_version":1,"reports":{"`+name+`":{"project":"`+name+
		`","check_command":"true","working_dir":"`+dir+`","results":[{"name":"build","ok":true}],"exit_code":0,"duration_ms":1,"started_at":"`+old+`"}}}`)
	nightly := filepath.Join(c.home, "nightly")
	if err := os.MkdirAll(nightly, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(nightly, "sha.X"), "nightly-suite: result=pass project="+name+" at="+time.Now().UTC().Add(-3*time.Hour).Format(time.RFC3339)+"\n")

	out, errb, code := c.runEnv([]string{"COMMANDEM_NIGHTLY_LOG_DIR=" + nightly}, "check", name, "--last", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb)
	}
	var got struct {
		Report map[string]json.RawMessage `json:"report"`
		Gates  []struct {
			Source  string `json:"source"`
			State   string `json:"state"`
			Outcome string `json:"outcome"`
		} `json:"gates"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var keys []string
	for k := range got.Report {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"check_command", "duration_ms", "exit_code", "project", "results", "started_at", "working_dir"}
	if len(keys) != len(want) {
		t.Fatalf("frozen report keys changed: %v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("frozen report keys changed: %v", keys)
		}
	}
	if len(got.Gates) != 2 || got.Gates[0].Source != "nightly" || got.Gates[0].State != "passing" {
		t.Fatalf("want fresh nightly first: %+v", got.Gates)
	}
	if g := got.Gates[1]; g.Source != "check" || g.State != "stale" || g.Outcome != "passing" {
		t.Fatalf("70d check must be stale: %+v", g)
	}
}

// A project that never ran `check` still reports its other gates; with no
// gate at all the frozen "no stored check report" error stays.
func TestCheckLastJSONGatesWithoutStoredReport(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "gates-noreport"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \""+name+"\"\ncheck_command = \"true\"\n")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	empty := filepath.Join(c.home, "nightly-empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, errb, code := c.runEnv([]string{"COMMANDEM_NIGHTLY_LOG_DIR=" + empty}, "check", name, "--last", "--json"); code != 1 || !strings.Contains(errb, "no stored check report") {
		t.Fatalf("no gates: exit=%d stderr=%q, want the frozen error", code, errb)
	}
	nightly := filepath.Join(c.home, "nightly")
	if err := os.MkdirAll(nightly, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(nightly, "sha.X"), "nightly-suite: result=fail project="+name+" at="+time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)+"\n")
	out, errb, code := c.runEnv([]string{"COMMANDEM_NIGHTLY_LOG_DIR=" + nightly}, "check", name, "--last", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb)
	}
	var got struct {
		Report json.RawMessage                  `json:"report"`
		Gates  []struct{ Source, State string } `json:"gates"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if string(got.Report) != "null" || len(got.Gates) != 1 || got.Gates[0].Source != "nightly" || got.Gates[0].State != "failing" {
		t.Fatalf("got %s", out)
	}
}
