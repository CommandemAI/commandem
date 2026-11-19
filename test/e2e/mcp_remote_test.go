package e2e

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestMCPRemoteVerb drives the real binary through mint, list, a live
// authenticated request, refusals, and revoke of the remote MCP endpoint.
func TestMCPRemoteVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// Refused without scope, with "*", and for a floor tool.
	for _, args := range [][]string{
		{"mcp", "remote", "add", "t1"},
		{"mcp", "remote", "add", "t1", "--projects", "*"},
		{"mcp", "remote", "add", "t1", "--projects", "alpha", "--tools", "open"},
		{"mcp", "remote", "add", "t1", "--projects", "nope"},
	} {
		if out, stderr, code := c.run(args...); code == 0 || !strings.HasPrefix(stderr, "commandem: ") || out != "" {
			t.Fatalf("%v: want refusal, code=%d out=%q stderr=%q", args, code, out, stderr)
		}
	}
	// Agent runs may not mint.
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "mcp", "remote", "add", "t1", "--projects", "alpha"); code == 0 || !strings.Contains(stderr, "refused") {
		t.Fatalf("agent-run mint: code=%d %q", code, stderr)
	}
	// Dry run writes nothing.
	if _, _, code := c.run("mcp", "remote", "add", "t1", "--projects", "alpha", "--dry-run"); code != 0 {
		t.Fatal("dry run failed")
	}
	if out, _, _ := c.run("mcp", "remote", "ls", "--json"); !strings.Contains(out, `"tokens": []`) {
		t.Fatalf("dry run persisted: %s", out)
	}

	out, stderr, code := c.run("mcp", "remote", "add", "t1", "--projects", "alpha", "--json")
	if code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	var added struct {
		RemoteToken struct {
			Token    string   `json:"token"`
			Projects []string `json:"projects"`
		} `json:"remote_token"`
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil || added.RemoteToken.Token == "" {
		t.Fatalf("add json: %v %s", err, out)
	}
	secret := added.RemoteToken.Token
	if !strings.Contains(stderr, "read only") {
		t.Errorf("add did not disclose exposure: %q", stderr)
	}
	// The secret is never shown again.
	if ls, _, _ := c.run("mcp", "remote", "ls", "--json"); strings.Contains(ls, secret) || !strings.Contains(ls, `"t1"`) {
		t.Fatalf("ls: %s", ls)
	}
	raw, err := os.ReadFile(supportPath(c.home, "mcp_remote_tokens.json"))
	if err != nil || strings.Contains(string(raw), secret) {
		t.Fatalf("store: %v", err)
	}

	// serve refuses without the explicit flags, and a dry run reports loopback.
	if _, stderr, code := c.run("mcp", "remote", "serve"); code == 0 || !strings.Contains(stderr, "--allow-dispatch") {
		t.Fatalf("serve without flag: %d %q", code, stderr)
	}
	if _, stderr, code := c.run("mcp", "remote", "serve", "--allow-dispatch", "--listen", "0.0.0.0:0"); code == 0 || !strings.Contains(stderr, "--allow-external") {
		t.Fatalf("serve non-loopback: %d %q", code, stderr)
	}
	if out, _, code := c.run("mcp", "remote", "serve", "--allow-dispatch", "--dry-run", "--json"); code != 0 || !strings.Contains(out, `"loopback": true`) || !strings.Contains(out, "127.0.0.1:7376") {
		t.Fatalf("serve dry run: %d %s", code, out)
	}

	// Live server on an ephemeral loopback port.
	cmd := exec.Command(binPath, "mcp", "remote", "serve", "--allow-dispatch", "--listen", "127.0.0.1:0")
	cmd.Env = baseEnv(c.home)
	pipe, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	re := regexp.MustCompile(`listening on (http://\S+)`)
	urlCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pipe)
		for sc.Scan() {
			if m := re.FindStringSubmatch(sc.Text()); m != nil {
				urlCh <- m[1]
			}
		}
		close(urlCh)
	}()
	var url string
	select {
	case url = <-urlCh:
	case <-time.After(20 * time.Second):
		t.Fatal("server did not start")
	}
	go io.Copy(io.Discard, pipe)

	post := func(tok string) int {
		req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if got := post(""); got != 401 {
		t.Fatalf("unauthenticated: %d", got)
	}
	if got := post(secret); got != 200 {
		t.Fatalf("authenticated: %d", got)
	}
	if _, stderr, code := c.run("mcp", "remote", "revoke", "t1", "--yes"); code != 0 {
		t.Fatalf("revoke: %d %s", code, stderr)
	}
	if got := post(secret); got != 401 {
		t.Fatalf("after revoke: %d", got)
	}
}

// TestInstallLinkVerbs drives the real binary: each kind prints its install
// link, --json names a top-level key, and bad input exits non-zero with a
// clean stdout.
func TestInstallLinkVerbs(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	for _, tc := range [][2]string{
		{"plugins", "plugin"}, {"recipe", "recipe"}, {"skills", "skill"}, {"mcp", "mcp"},
	} {
		slug := "demo-item"
		if tc[0] == "mcp" {
			slug = "playwright"
		}
		out, stderr, code := c.run(tc[0], "link", slug)
		want := "commandem://install?kind=" + tc[1] + "&slug=" + slug
		if code != 0 || strings.TrimSpace(out) != want {
			t.Fatalf("%s link: code=%d out=%q stderr=%q want %q", tc[0], code, out, stderr, want)
		}
	}
	out, _, code := c.run("plugins", "link", "demo", "Proj", "--json")
	if code != 0 || !strings.Contains(out, `"link"`) || !strings.Contains(out, "project=Proj") {
		t.Fatalf("json: code=%d %s", code, out)
	}
	for _, args := range [][]string{
		{"plugins", "link", "../x"}, {"recipe", "link", "A/B"}, {"skills", "link"}, {"mcp", "link", "nope"},
		{"plugins", "link", "ok", "a/b"},
	} {
		if out, stderr, code := c.run(args...); code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("%v: want clean refusal, code=%d out=%q stderr=%q", args, code, out, stderr)
		}
	}
}
