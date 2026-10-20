package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestAgentFormatPreferenceCLILifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if _, errout, code := c.run("prefs", "default_mode", "plan"); code != 0 {
		t.Fatalf("healthy seed: %d %s", code, errout)
	}
	read := func() (string, string, string) {
		t.Helper()
		out, errout, code := c.run("prefs", "--json")
		if code != 0 {
			t.Fatalf("prefs json: %d %s", code, errout)
		}
		var p struct {
			Path     string `json:"path"`
			Settings struct {
				AgentFormat string `json:"agent_format"`
				DefaultMode string `json:"default_mode"`
			} `json:"settings"`
		}
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			t.Fatal(err)
		}
		return p.Path, p.Settings.AgentFormat, p.Settings.DefaultMode
	}
	for _, f := range []string{"toml", "yaml", "json"} {
		if _, errout, code := c.run("prefs", "agent_format", f); code != 0 {
			t.Fatalf("set %s: %d %s", f, code, errout)
		}
		_, got, mode := read()
		if got != f || mode != "plan" {
			t.Fatalf("got format %q mode %q", got, mode)
		}
		out, errout, code := c.run("prefs", "agent_format")
		if code != 0 || !bytes.Contains([]byte(out), []byte(f)) {
			t.Fatalf("get %s: %d %s %s", f, code, out, errout)
		}
	}
	path, _, _ := read()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"xml", "yml", "YAML", ""} {
		if _, _, code := c.run("prefs", "agent_format", bad); code == 0 {
			t.Fatal("invalid format accepted")
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("invalid format rewrote settings")
		}
	}
	if _, errout, code := c.run("prefs", "agent_format", "--clear"); code != 0 {
		t.Fatalf("clear: %d %s", code, errout)
	}
	_, got, mode := read()
	if got != "" || mode != "plan" {
		t.Fatalf("clear got %q mode %q", got, mode)
	}
}
