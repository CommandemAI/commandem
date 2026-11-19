package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// `commandem acp serve` (Mission 1138): Commandem as an ACP agent. Blackbox on
// the real binary: --dry-run resolves a cwd to a registered project, a bare
// handshake works over stdio, an unregistered cwd is refused, and an
// unattended run refuses to serve.
func TestAcpServe(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("editorproj")

	out, stderr, code := c.run("acp", "serve", "--dry-run", "--cwd", repo, "--json")
	if code != 0 {
		t.Fatalf("serve --dry-run exit %d: %s", code, stderr)
	}
	var plan struct {
		Plan struct {
			Project    string   `json:"project"`
			WorkingDir string   `json:"working_dir"`
			Argv       []string `json:"argv"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	if plan.Plan.Project != "editorproj" || len(plan.Plan.Argv) < 3 || plan.Plan.Argv[0] != "chat" {
		t.Fatalf("unexpected plan: %+v", plan.Plan)
	}

	// An unregistered folder is refused with a clean stdout.
	out, stderr, code = c.run("acp", "serve", "--dry-run", "--cwd", t.TempDir())
	if code == 0 || out != "" || !strings.Contains(stderr, "commandem add") {
		t.Fatalf("unregistered cwd: code=%d out=%q stderr=%q", code, out, stderr)
	}

	// Handshake over stdio: stdout holds only protocol frames.
	out, stderr, code = c.runStdin(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}`+"\n", "acp", "serve")
	if code != 0 {
		t.Fatalf("serve handshake exit %d: %s", code, stderr)
	}
	var frame struct {
		Result struct {
			ProtocolVersion int `json:"protocolVersion"`
			AgentInfo       struct {
				Name string `json:"name"`
			} `json:"agentInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &frame); err != nil || frame.Result.ProtocolVersion != 1 || frame.Result.AgentInfo.Name != "commandem" {
		t.Fatalf("bad initialize frame (%v): %q", err, out)
	}

	// Unattended runs must not serve.
	_, stderr, code = c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "acp", "serve", "--dry-run", "--cwd", repo)
	if code == 0 || !strings.Contains(stderr, "refused") {
		t.Fatalf("unattended serve: code=%d stderr=%q", code, stderr)
	}
}
