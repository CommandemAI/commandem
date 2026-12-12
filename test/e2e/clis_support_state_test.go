//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real binary, a fake manifest and fake CLIs: the three support states
// (Mission m-da697044). Unsetting the manifest or breaking Classify turns it red.
func TestClisShowsSupportStates(t *testing.T) {
	c := newCLI(t)
	dir := filepath.Join(c.home, "fakebin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	fake := func(name, version string) string {
		p := filepath.Join(dir, name)
		body := "#!/bin/sh\necho '" + version + "'\n"
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	claude, codex, gemini := fake("claude", "1.2.3"), fake("codex", "codex-cli 5.0.0"), fake("gemini", "0.1.0")
	manifest := filepath.Join(c.home, "cli-compat.json")
	doc := `{"schema_version":1,"clis":{
	 "claude":{"verified":[{"version":"1.2.3","date":"2026-12-12","evidence":"fixture"}],"known_broken":[]},
	 "codex":{"verified":[{"version":"1.0.0","date":"2026-12-12","evidence":"fixture"}],"known_broken":[]},
	 "gemini":{"verified":[{"version":"2.0.0","date":"2026-12-12","evidence":"fixture"}],"known_broken":[]}}}`
	if err := os.WriteFile(manifest, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errb, code := c.runEnv([]string{
		"COMMANDEM_CLI_COMPAT_FILE=" + manifest,
		"COMMANDEM_CLAUDE_BIN=" + claude, "COMMANDEM_CODEX_BIN=" + codex, "COMMANDEM_GEMINI_BIN=" + gemini,
	}, "clis", "--json", "claude", "codex", "gemini")
	var resp struct {
		CLIs []struct {
			Name         string `json:"name"`
			Installed    string `json:"installed"`
			SupportState string `json:"support_state"`
		} `json:"clis"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("not JSON (exit %d): %v\n%s\n%s", code, err, out, errb)
	}
	want := map[string]string{"claude": "supported", "codex": "newer", "gemini": "unverified"}
	if len(resp.CLIs) != 3 {
		t.Fatalf("clis: %s", out)
	}
	for _, r := range resp.CLIs {
		if r.SupportState != want[r.Name] {
			t.Errorf("%s %s: support_state %q, want %q", r.Name, r.Installed, r.SupportState, want[r.Name])
		}
	}
	human, _, _ := c.runEnv([]string{"COMMANDEM_CLI_COMPAT_FILE=" + manifest,
		"COMMANDEM_CLAUDE_BIN=" + claude, "COMMANDEM_CODEX_BIN=" + codex, "COMMANDEM_GEMINI_BIN=" + gemini}, "clis", "codex")
	if !strings.Contains(human, "newer") || !strings.Contains(human, "waiting for a Commandem update") {
		t.Errorf("human output lacks the newer-than-supported wording:\n%s", human)
	}
}
