package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
)

func mcpText(r mcpToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		b.WriteString(c.Text)
	}
	return b.String()
}

func TestMCPTerminalReadHonorsAllowlist(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS screen holders")
	}
	mcpHermetic(t)
	home, _ := os.UserHomeDir()
	alpha := registerMCPProject(t, home, "alpha", "alpha-marker")
	registerMCPProject(t, home, "beta", "beta-marker")

	ctx, cancel := context.WithTimeout(context.Background(), 2*mcpTerminalReadBudget(llm.LoadAvg1(), runtime.NumCPU())+30*time.Second)
	defer cancel()
	m := terminals.Default()
	canon, _ := os.Readlink(alpha)
	_ = canon
	s, err := m.Create(ctx, "alpha", alpha, "/bin/sh", []string{"-c", "echo hello-from-alpha; sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(context.Background(), "alpha", alpha, s.ID)
	// The shell starts at the first attach (so it opens at the window's real
	// size); attach once through a pty, as the app's tab does.
	argv, aenv, err := m.Attach("alpha", alpha, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	attach := exec.Command("/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", "stty rows 30 cols 100; exec \"$@\"", "sh", argv[0])
	attach.Args = append(attach.Args, argv[1:]...)
	attach.Env = append(aenv, "TERM=xterm-256color")
	attachIn, err := attach.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = attachIn
	if err := attach.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = attach.Process.Signal(syscall.SIGTERM); _ = attach.Wait() }()
	// The shell prints only after the launcher releases it, asynchronously
	// after the attach. A fixed 2 s wait raced it under the pre-push suite and
	// the shared read got an empty window (push 26, text "" lines 0). Wait on
	// the content through the holder directly: reads through the tool are
	// logged, and the access rows below are counted.
	// The wait is load-scaled and a miss fails here by name, not later as an
	// empty shared read (flake under load, 2026-12-04, Mission m-8440db10).
	seen := false
	for deadline := time.Now().Add(mcpTerminalReadBudget(llm.LoadAvg1(), runtime.NumCPU())); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if text, err := m.Hardcopy(ctx, "alpha", alpha, s.ID); err == nil && strings.Contains(text, "hello-from-alpha") {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatalf("the shell never printed within the load-scaled budget (load %.0f, %d CPUs)", llm.LoadAvg1(), runtime.NumCPU())
	}

	// Scoped to alpha: the tools are listed, beta cannot be resolved at all.
	withMCPAllowlist(t, mcpAllowlistFromFlags("terminal_list,terminal_read", "alpha"))
	names := map[string]bool{}
	for _, d := range mcpToolDefinitions() {
		names[d.Name] = true
	}
	if !names["commandem_terminal_list"] || !names["commandem_terminal_read"] {
		t.Fatalf("terminal tools missing under a project-scoped allowlist: %v", names)
	}
	res := mcpToolTerminalList(json.RawMessage(`{"project":"beta"}`))
	if !res.IsError || strings.Contains(mcpText(res), s.ID) {
		t.Fatalf("project outside the allowlist was served: %+v", res)
	}
	res = mcpToolTerminalRead(ctx, json.RawMessage(`{"project":"beta","tab":"`+s.ID+`"}`))
	if !res.IsError {
		t.Fatalf("read outside the allowlist was served: %+v", res)
	}

	// Inside the allowlist: unshared is refused, shared reads redacted text.
	res = mcpToolTerminalRead(ctx, json.RawMessage(`{"project":"alpha","tab":"`+s.ID+`"}`))
	if !res.IsError || !strings.Contains(mcpText(res), "not shared") || strings.Contains(mcpText(res), "hello-from-alpha") {
		t.Fatalf("unshared read: %+v", res)
	}
	if err := termshare.SetShared(s.ID, true, "cli"); err != nil {
		t.Fatal(err)
	}
	res = mcpToolTerminalRead(ctx, json.RawMessage(`{"project":"alpha","tab":"`+s.ID+`","lines":5}`))
	if res.IsError || !strings.Contains(mcpText(res), "hello-from-alpha") {
		t.Fatalf("shared read: %+v", res)
	}
	res = mcpToolTerminalList(json.RawMessage(`{"project":"alpha"}`))
	if res.IsError || !strings.Contains(mcpText(res), `"shared": true`) {
		t.Fatalf("list: %+v", res)
	}
	rows, _ := termshare.ReadAccess("alpha", time.Time{})
	vias := ""
	for _, r := range rows {
		vias += r.Requester.Via + ":" + r.Kind + ":" + r.Result + " "
	}
	// Listings are not logged: they would evict read receipts from the capped log.
	if len(rows) != 2 || !strings.Contains(vias, "mcp:read:refused") || !strings.Contains(vias, "mcp:read:served") || strings.Contains(vias, ":list:") {
		t.Fatalf("access rows: %s", vias)
	}

	// A plugin-run server never reads; a --tools list without the tool never
	// reaches it at the wire.
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if res = mcpToolTerminalRead(ctx, json.RawMessage(`{"project":"alpha","tab":"`+s.ID+`"}`)); !res.IsError {
		t.Fatal("plugin read was served")
	}
	t.Setenv("COMMANDEM_PLUGIN", "")
	withMCPAllowlist(t, mcpAllowlistFromFlags("status", "alpha"))
	resp := mcpServeLines(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"commandem_terminal_read","arguments":{"project":"alpha","tab":"`+s.ID+`"}}}`)
	if len(resp) != 1 || resp[0].Error == nil || resp[0].Error.Code != -32601 {
		t.Fatalf("tool outside --tools reached its body: %+v", resp)
	}
}

// The terminal read budget grows with machine load: a fixed 15 s read timed
// out on a loaded machine while the same read took well under a second alone.
func TestMCPTerminalReadBudgetScalesWithLoad(t *testing.T) {
	cases := []struct {
		load float64
		cpus int
		want time.Duration
	}{
		{0, 12, 15 * time.Second},     // idle: the base budget
		{6, 12, 15 * time.Second},     // under one runnable per core
		{24, 12, 30 * time.Second},    // 2 per core doubles it
		{120, 12, 120 * time.Second},  // 10 per core clamps to 8x
		{400, 12, 120 * time.Second},  // capped at 8x the base
		{50, 0, 15 * time.Second * 8}, // unknown CPU count: treated as 1 CPU, capped
	}
	for _, c := range cases {
		if got := mcpTerminalReadBudget(c.load, c.cpus); got != c.want {
			t.Errorf("budget(load %.0f, %d cpus) = %s, want %s", c.load, c.cpus, got, c.want)
		}
	}
}
