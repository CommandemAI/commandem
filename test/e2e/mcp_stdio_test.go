package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mcpSession drives the REAL `commandem mcp` binary over stdio (newline
// delimited JSON-RPC) inside the isolated HOME. In-package tests cover the
// handlers; this proves the shipped binary's wire, flags and floor.
type mcpSession struct {
	t     *testing.T
	stdin interface{ Write([]byte) (int, error) }
	out   *bufio.Scanner
	cmd   *exec.Cmd
	next  int
}

func (c *cli) mcpStart(args ...string) *mcpSession {
	c.t.Helper()
	cmd := exec.Command(binPath, append([]string{"mcp"}, args...)...)
	cmd.Env = baseEnv(c.home)
	in, err := cmd.StdinPipe()
	if err != nil {
		c.t.Fatal(err)
	}
	outp, err := cmd.StdoutPipe()
	if err != nil {
		c.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	sc := bufio.NewScanner(outp)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	s := &mcpSession{t: c.t, stdin: in, out: sc, cmd: cmd}
	c.t.Cleanup(func() {
		_ = in.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	return s
}

// call sends one request and returns the decoded response envelope.
func (s *mcpSession) call(method string, params any) map[string]any {
	s.t.Helper()
	s.next++
	req := map[string]any{"jsonrpc": "2.0", "id": s.next, "method": method}
	if params != nil {
		req["params"] = params
	}
	b, _ := json.Marshal(req)
	if _, err := s.stdin.Write(append(b, '\n')); err != nil {
		s.t.Fatalf("write %s: %v", method, err)
	}
	line := make(chan string, 1)
	go func() {
		if s.out.Scan() {
			line <- s.out.Text()
		} else {
			line <- ""
		}
	}()
	select {
	case l := <-line:
		var resp map[string]any
		if err := json.Unmarshal([]byte(l), &resp); err != nil {
			s.t.Fatalf("%s: bad response %q: %v", method, l, err)
		}
		return resp
	case <-time.After(30 * time.Second):
		s.t.Fatalf("%s: no response in 30s", method)
	}
	return nil
}

func (s *mcpSession) notify(method string) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	_, _ = s.stdin.Write(append(b, '\n'))
}

func (s *mcpSession) init() {
	s.t.Helper()
	r := s.call("initialize", map[string]any{
		"protocolVersion": "2025-03-26", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "e2e", "version": "1"},
	})
	res, _ := r["result"].(map[string]any)
	info, _ := res["serverInfo"].(map[string]any)
	if info["name"] != "commandem" {
		s.t.Fatalf("initialize serverInfo = %v", res)
	}
	s.notify("notifications/initialized")
}

func (s *mcpSession) toolNames() map[string]bool {
	s.t.Helper()
	r := s.call("tools/list", nil)
	res, _ := r["result"].(map[string]any)
	tools, _ := res["tools"].([]any)
	names := map[string]bool{}
	for _, t := range tools {
		if m, ok := t.(map[string]any); ok {
			names[fmt.Sprint(m["name"])] = true
		}
	}
	return names
}

// tool calls a tool and returns (text, refused). refused is true for a
// JSON-RPC error or an isError result.
func (s *mcpSession) tool(name string, args map[string]any) (string, bool) {
	s.t.Helper()
	r := s.call("tools/call", map[string]any{"name": name, "arguments": args})
	if r["error"] != nil {
		return fmt.Sprint(r["error"]), true
	}
	res, _ := r["result"].(map[string]any)
	var sb strings.Builder
	if cs, ok := res["content"].([]any); ok {
		for _, c := range cs {
			if m, ok := c.(map[string]any); ok {
				sb.WriteString(fmt.Sprint(m["text"]))
			}
		}
	}
	isErr, _ := res["isError"].(bool)
	return sb.String(), isErr
}

func mcpFixture(t *testing.T) *cli {
	c := newCLI(t)
	for _, n := range []string{"alphaproj", "betaproj"} {
		dir := c.gitRepo(n)
		writeF(t, filepath.Join(dir, "marker.txt"), "uniquemarker_"+n+" lives here\nthe zebra quartz handshake protocol decides retries\n")
		for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "marker"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", a, err, out)
			}
		}
	}
	return c
}

// Flow F6 (your-day): the stdio server end to end on fixture projects.
func TestMCPStdioReadOnlyTools(t *testing.T) {
	t.Parallel()
	c := mcpFixture(t)
	s := c.mcpStart()
	s.init()

	names := s.toolNames()
	for _, want := range []string{"commandem_status", "commandem_roadmap", "commandem_search", "commandem_context"} {
		if !names[want] {
			t.Errorf("tools/list missing %s (got %d tools)", want, len(names))
		}
	}
	if len(names) < 15 {
		t.Errorf("tools/list returned only %d tools", len(names))
	}

	st, bad := s.tool("commandem_status", nil)
	if bad || !strings.Contains(st, "alphaproj") || !strings.Contains(st, "betaproj") {
		t.Errorf("status wrong (refused=%v): %s", bad, st)
	}
	rm, bad := s.tool("commandem_roadmap", nil)
	if bad || rm == "" {
		t.Errorf("roadmap wrong (refused=%v): %s", bad, rm)
	}
	se, bad := s.tool("commandem_search", map[string]any{"query": "uniquemarker_betaproj"})
	if bad || !strings.Contains(se, "betaproj") || strings.Contains(se, "uniquemarker_alphaproj") {
		t.Errorf("search wrong (refused=%v): %s", bad, se)
	}
	cx, bad := s.tool("commandem_context", map[string]any{"project": "alphaproj", "query": "zebra quartz handshake protocol"})
	if bad || !strings.Contains(cx, "marker.txt") {
		t.Errorf("context wrong (refused=%v): %s", bad, cx)
	}

	// The real support dir was never touched: everything lives under c.home.
	if real := os.Getenv("COMMANDEM_SUPPORT_DIR"); real != "" {
		t.Logf("note: COMMANDEM_SUPPORT_DIR set in the test env: %s", real)
	}
}

// The hard floor holds even when the operator names a floor tool in --tools.
func TestMCPStdioHardFloorRefused(t *testing.T) {
	t.Parallel()
	c := mcpFixture(t)
	s := c.mcpStart("--tools", "status,open,board_post,monitor,approvals,plugin_x")
	s.init()

	names := s.toolNames()
	if !names["commandem_status"] {
		t.Errorf("allowlisted status not listed: %v", names)
	}
	for _, floor := range []string{"commandem_open", "commandem_board_post", "commandem_monitor", "commandem_approvals"} {
		if names[floor] {
			t.Errorf("floor tool %s listed despite the hard floor", floor)
		}
		txt, refused := s.tool(floor, map[string]any{"project": "alphaproj", "message": "x", "url": "http://127.0.0.1:1"})
		if !refused {
			t.Errorf("floor tool %s was callable: %s", floor, txt)
		}
	}
	// Nothing was dispatched or posted by the attempts.
	if _, err := os.Stat(supportPath(c.home, "board")); err == nil {
		if ents, _ := os.ReadDir(supportPath(c.home, "board")); len(ents) > 0 {
			t.Errorf("a refused board_post still wrote %d board entries", len(ents))
		}
	}
	// A tool outside --tools is also refused.
	if txt, refused := s.tool("commandem_search", map[string]any{"query": "x"}); !refused {
		t.Errorf("search callable outside --tools: %s", txt)
	}
}

// --projects limits scope to the named project.
func TestMCPStdioProjectsClamp(t *testing.T) {
	t.Parallel()
	c := mcpFixture(t)
	s := c.mcpStart("--projects", "alphaproj")
	s.init()

	st, bad := s.tool("commandem_status", nil)
	if bad || !strings.Contains(st, "alphaproj") || strings.Contains(st, "betaproj") {
		t.Errorf("status not clamped (refused=%v): %s", bad, st)
	}
	se, _ := s.tool("commandem_search", map[string]any{"query": "uniquemarker_"})
	if strings.Contains(se, "betaproj") {
		t.Errorf("search leaked betaproj under --projects alphaproj: %s", se)
	}
	cx, refused := s.tool("commandem_context", map[string]any{"project": "betaproj", "query": "zebra quartz handshake protocol"})
	if !refused && strings.Contains(cx, "marker.txt") {
		t.Errorf("context read out-of-scope project: %s", cx)
	}
}
