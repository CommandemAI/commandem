package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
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

// Owner decision 2026-11-18: answers saved as preferences, never re-asked.
func TestAcpServePrefsAndDecline(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("acp", "prefs", "--auto-register=false", "--editor-buffers=false")
	if code != 0 || !strings.Contains(out, `"editor_buffers":false`) || !strings.Contains(out, `"auto_register_folders":false`) {
		t.Fatalf("prefs set: code=%d out=%q stderr=%q", code, out, stderr)
	}
	out, _, _ = c.run("acp", "prefs")
	if !strings.Contains(out, `"editor_buffers":false`) {
		t.Fatalf("pref did not persist: %q", out)
	}

	// An unregistered folder: the editor is offered registration and declining
	// is remembered, so a second session asks nothing. The editor keeps stdin
	// open, so drive the server over live pipes.
	dir := t.TempDir()
	asked := c.acpSessionAsks(dir, "decline")
	if !asked {
		t.Fatal("an unregistered folder should offer registration")
	}
	if prefs, _, _ := c.run("acp", "prefs"); !strings.Contains(prefs, dir) {
		t.Fatalf("decline not saved: %q", prefs)
	}
	if c.acpSessionAsks(dir, "decline") {
		t.Fatal("declined folder asked again")
	}
}

// acpSessionAsks opens a session on dir and reports whether the server asked
// to register it (answering with option). It then closes the server.
func (c *cli) acpSessionAsks(dir, option string) bool {
	c.t.Helper()
	cmd := exec.Command(binPath, "acp", "serve")
	cmd.Env = baseEnv(c.home)
	in, _ := cmd.StdinPipe()
	outPipe, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	defer func() { in.Close(); _ = cmd.Wait() }()
	fmt.Fprintln(in, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}`)
	fmt.Fprintln(in, `{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"`+dir+`"}}`)
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(outPipe)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return false
			}
			if strings.Contains(l, "session/request_permission") {
				fmt.Fprintln(in, `{"jsonrpc":"2.0","id":1,"result":{"outcome":{"outcome":"selected","optionId":"`+option+`"}}}`)
				time.Sleep(300 * time.Millisecond) // let the answer be saved
				return true
			}
		case <-timeout:
			return false
		}
	}
}
