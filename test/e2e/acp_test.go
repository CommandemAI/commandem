package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAcpVerb drives the real binary through acp add/ls/rm (Mission 806's
// deferred CLI verb, shipped here) -- the test/e2e counterpart to
// cmd/commandem/acp_test.go, proving the shipped binary (not just the
// handler) parses the flags, validates, persists, and lists correctly.
func TestAcpVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	bin := filepath.Join(t.TempDir(), "mycli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := c.run("acp", "add", "mycli", "--command", bin,
		"--arg", "--acp", "--sandbox", "confined", "--egress-host", ".example.com", "--json")
	if code != 0 {
		t.Fatalf("acp add exit %d: %s", code, stderr)
	}
	var addResp struct {
		Agent struct {
			Name    string `json:"name"`
			Command string `json:"command"`
			Sandbox string `json:"sandbox"`
		} `json:"agent"`
	}
	if err := json.Unmarshal([]byte(out), &addResp); err != nil {
		t.Fatalf("decode add response: %v\n%s", err, out)
	}
	if addResp.Agent.Name != "mycli" || addResp.Agent.Command != bin || addResp.Agent.Sandbox != "confined" {
		t.Fatalf("unexpected saved agent: %+v", addResp.Agent)
	}

	out, stderr, code = c.run("acp", "ls", "--json")
	if code != 0 {
		t.Fatalf("acp ls exit %d: %s", code, stderr)
	}
	var lsResp struct {
		Agents []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &lsResp); err != nil {
		t.Fatalf("decode ls response: %v\n%s", err, out)
	}
	if len(lsResp.Agents) != 1 || lsResp.Agents[0].Name != "mycli" || !lsResp.Agents[0].Available {
		t.Fatalf("unexpected ls: %+v", lsResp.Agents)
	}

	// A malformed add (shell metacharacter in --command) is refused and
	// leaves the registry untouched.
	if _, stderr, code := c.run("acp", "add", "evil", "--command", "mycli; rm -rf /", "--sandbox", "none"); code == 0 || stderr == "" {
		t.Fatalf("expected a refused add with a stderr diagnostic, got code=%d stderr=%q", code, stderr)
	}

	out, stderr, code = c.run("acp", "rm", "mycli", "--json")
	if code != 0 {
		t.Fatalf("acp rm exit %d: %s", code, stderr)
	}
	out, stderr, code = c.run("acp", "ls", "--json")
	if code != 0 || !strings.Contains(out, `"agents":[]`) {
		t.Fatalf("acp ls after rm = %d %q %s", code, out, stderr)
	}
}

// TestAcpOpenPrintRoutesDeclaredAgent is the `open --agent acp:<name>`
// routing fix: a declared acp profile must launch through `open` exactly
// like a built-in agent, verified via --print (which emits the launch line
// and spawns nothing, so the test never actually opens a Terminal).
func TestAcpOpenPrintRoutesDeclaredAgent(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	bin := filepath.Join(t.TempDir(), "mycli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := c.run("acp", "add", "mycli", "--command", bin, "--arg", "--acp", "--sandbox", "none"); code != 0 {
		t.Fatalf("acp add exit %d: %s", code, stderr)
	}

	dir := c.gitRepo("acpproject")
	_ = dir
	out, stderr, code := c.run("open", "acpproject", "--agent", "acp:mycli", "--print")
	if code != 0 {
		t.Fatalf("open --print exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, bin) || !strings.Contains(out, "--acp") {
		t.Fatalf("open --print did not route to the declared acp agent: %q", out)
	}

	// An undeclared acp: name is refused loudly (the "typo you just typed
	// must fail" contract ResolveWithDefault already holds for every agent).
	if _, stderr, code := c.run("open", "acpproject", "--agent", "acp:ghost", "--print"); code == 0 || stderr == "" {
		t.Fatalf("expected a refused open for an undeclared acp agent, got code=%d stderr=%q", code, stderr)
	}
}
