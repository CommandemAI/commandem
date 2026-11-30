package e2e

import (
	"bytes"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/screenlock"
	"github.com/CommandemAI/commandem/internal/testleak"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Slice A: a new zsh tab writes marks once attached, and `terminal blocks`
// reports each command with its exit code and duration.
func TestTerminalBlocksReportsExitCodesAndDurations(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS screen holders")
	}
	screenlock.Hold(t)
	c := newCLI(t)
	testleak.Guard(t, c.home)
	t.Cleanup(func() { testleak.Reap(c.home) })
	repo := c.gitRepo("alpha")
	// screen resets HOME to the passwd home for its windows, so point zsh at a
	// private ZDOTDIR: the test must never read or append to the real dotfiles
	// or history.
	zdot := filepath.Join(c.home, "zdot")
	if err := os.MkdirAll(zdot, 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"SHELL=/bin/zsh", "TERM=xterm-256color", "ZDOTDIR=" + zdot}
	var tabID string
	defer func() {
		_, _, _ = c.runEnv(env, "open", "--shell-session", "close-all")
		// Observed 2026-11-25: close-all reports the tab closed, yet its SCREEN
		// server (and a login child) outlives the test, ~25 leaked per suite
		// history. Re-run 2026-11-25 with this reap removed: close-all printed
		// closed:1 retained:0 and the record was gone, yet the SCREEN server and
		// its login/zsh child stayed up. The never-attached half of the leak is
		// fixed (launch.sh exits when its server is gone, see
		// TestCloseBeforeAttachLeavesNoLauncher); this attached-zsh survivor is
		// still not convicted, so reap by name.
		if tabID != "" {
			_ = exec.Command("/usr/bin/pkill", "-f", "cmterm-"+tabID).Run()
		}
	}()
	out, stderr, code := c.runEnv(env, "open", "--shell-session", "create", "alpha", "--label", "build", "--json")
	if code != 0 {
		t.Fatalf("create: %d %s", code, stderr)
	}
	var s struct {
		ID          string `json:"id"`
		Integration string `json:"integration"`
		Label       string `json:"label"`
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil || s.ID == "" || s.Integration != "zsh" || s.Label != "build" {
		t.Fatalf("create output: %v %s", err, out)
	}
	_ = repo
	tabID = s.ID

	attach := exec.Command("/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c",
		"stty rows 30 cols 100; exec "+binPath+" open --shell-session attach alpha --session-id "+s.ID)
	attach.Env = append(baseEnv(c.home), env...)
	in, _ := attach.StdinPipe()
	var attached bytes.Buffer
	attach.Stdout = &attached
	if err := attach.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = attach.Process.Signal(syscall.SIGTERM); _ = attach.Wait() }()
	// The CLI probes the terminal (OSC 11, cursor position) before it execs
	// screen; the app answers, this harness answers with fixed replies.
	marksFile := filepath.Join(supportPath(c.home, "terminal-sessions"), s.ID+".marks")
	io.WriteString(in, "\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
	for i := 0; i < 80; i++ {
		if b, _ := os.ReadFile(marksFile); strings.Contains(string(b), "\nA\t") {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	io.WriteString(in, "sleep 0.5\n")
	time.Sleep(1500 * time.Millisecond)
	io.WriteString(in, "(exit 3)\n")
	time.Sleep(1500 * time.Millisecond)

	// An owner tab is private until the owner shares it.
	writeF(t, supportPath(c.home, "terminal-share.json"),
		`{"schema_version":1,"tabs":{"`+s.ID+`":{"shared":true,"changed_at":"2026-11-25T00:00:00Z","changed_by":"macos_app"}}}`)
	out, stderr, code = c.run("terminal", "blocks", "alpha", "--tab", s.ID, "--json")
	if code != 0 {
		t.Fatalf("blocks: %d %s", code, stderr)
	}
	var got struct {
		Blocks []struct {
			Command    string `json:"command"`
			Exit       *int   `json:"exit"`
			DurationMs int64  `json:"duration_ms"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var sawSleep, sawExit3 bool
	for _, b := range got.Blocks {
		if b.Command == "sleep 0.5" && b.Exit != nil && *b.Exit == 0 && b.DurationMs >= 450 {
			sawSleep = true
		}
		if b.Command == "(exit 3)" && b.Exit != nil && *b.Exit == 3 {
			sawExit3 = true
		}
	}
	if !sawSleep || !sawExit3 {
		mk, _ := os.ReadFile(filepath.Join(supportPath(c.home, "terminal-sessions"), s.ID+".marks"))
		t.Logf("marks file:\n%s\nattach output: %q", mk, attached.String())
		t.Fatalf("blocks lack the expected commands:\n%s", out)
	}
	if _, e, code := c.run("terminal", "blocks", "alpha", "--json"); code != 2 || !strings.Contains(e, "--tab") {
		t.Fatalf("missing --tab: %d %q", code, e)
	}
}

const blocksFakeToken = "ghp" + "_1234567890abcdefghijklmnopqrstuvwxyz"

func blocksCreateTab(t *testing.T, c *cli, project string, extra ...string) string {
	t.Helper()
	env := []string{"SHELL=/bin/zsh", "TERM=xterm-256color", "ZDOTDIR=" + filepath.Join(c.home, "zdot")}
	args := append([]string{"open", "--shell-session", "create", project, "--json"}, extra...)
	out, stderr, code := c.runEnv(env, args...)
	if code != 0 {
		t.Fatalf("create: %d %s", code, stderr)
	}
	var s struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil || s.ID == "" {
		t.Fatalf("create output: %v %s", err, out)
	}
	t.Cleanup(func() { c.runEnv(env, "open", "--shell-session", "close", project, "--session-id", s.ID) })
	// The shell has not started (it waits for an attach); write the rows a
	// shell would append: a secret in the command, an ESC in another, an exit.
	f, err := os.OpenFile(filepath.Join(supportPath(c.home, "terminal-sessions"), s.ID+".marks"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	io.WriteString(f, "C\t1000\t/work\texport TOKEN="+blocksFakeToken+"\nD\t1500\t2\n"+
		"C\t2000\t/work\techo %1B]52;c;Zm9v%07 done\nD\t2100\t0\n")
	return s.ID
}

type blocksJSON struct {
	Blocks []struct {
		Command string `json:"command"`
		Exit    *int   `json:"exit"`
	} `json:"blocks"`
	Redactions int `json:"redactions"`
}

func blocksAccessRows(t *testing.T, c *cli) []map[string]any {
	t.Helper()
	b, _ := os.ReadFile(supportPath(c.home, "terminal-access.jsonl"))
	var rows []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l == "" {
			continue
		}
		var r map[string]any
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	return rows
}

// M3: terminal blocks is gated exactly like terminal read.
func TestTerminalBlocksGate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS screen holders")
	}
	screenlock.Hold(t)
	c := newCLI(t)
	testleak.Guard(t, c.home)
	t.Cleanup(func() { testleak.Reap(c.home) })
	repo := c.gitRepo("alpha")
	if err := os.MkdirAll(filepath.Join(c.home, "zdot"), 0700); err != nil {
		t.Fatal(err)
	}
	defer c.runEnv([]string{"SHELL=/bin/zsh"}, "open", "--shell-session", "close-all")
	owner := blocksCreateTab(t, c, "alpha")

	// 1. An owner tab is private: refused, nothing on stdout, a refusal row.
	out, errOut, code := c.run("terminal", "blocks", "alpha", "--tab", owner, "--json")
	if code != 1 || out != "" || !strings.Contains(errOut, "not shared") {
		t.Fatalf("unshared: code=%d out=%q err=%q", code, out, errOut)
	}
	rows := blocksAccessRows(t, c)
	if len(rows) != 1 || rows[0]["kind"] != "blocks" || rows[0]["result"] != "refused" || rows[0]["reason"] != "not_shared" {
		t.Fatalf("refusal row: %v", rows)
	}

	// 2. Shared: masked, no raw ESC, even with the display switch off.
	writeF(t, supportPath(c.home, "terminal-share.json"),
		`{"schema_version":1,"tabs":{"`+owner+`":{"shared":true,"changed_at":"2026-11-25T00:00:00Z","changed_by":"macos_app"}}}`)
	for _, env := range [][]string{nil, {"COMMANDEM_NO_REDACT=1"}} {
		out, errOut, code = c.runEnv(env, "terminal", "blocks", "alpha", "--tab", owner, "--json")
		var got blocksJSON
		if code != 0 || json.Unmarshal([]byte(out), &got) != nil || len(got.Blocks) != 2 {
			t.Fatalf("shared %v: code=%d out=%q err=%q", env, code, out, errOut)
		}
		if strings.Contains(out, blocksFakeToken) || got.Redactions < 1 || strings.Contains(got.Blocks[1].Command, "\x1b") {
			t.Fatalf("shared %v leaked or kept a raw escape: %s", env, out)
		}
	}
	txt, _, code := c.run("terminal", "blocks", "alpha", "--tab", owner)
	if code != 0 || strings.ContainsAny(txt, "\x1b\x07") || strings.Contains(txt, blocksFakeToken) {
		t.Fatalf("text output: %q", txt)
	}

	// 3. Unattended runs may read a shared tab and the row says so.
	if _, e, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "terminal", "blocks", "alpha", "--tab", owner, "--json"); code != 0 {
		t.Fatalf("unattended read refused: %s", e)
	}
	// 4. Plugins are refused.
	if o, _, code := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "terminal", "blocks", "alpha", "--tab", owner, "--json"); code != 1 || o != "" {
		t.Fatalf("plugin: %d %q", code, o)
	}
	// 5. An agent-origin tab is shared by default.
	agentTab := blocksCreateTab(t, c, "alpha", "--origin", "agent", "--agent", "claude")
	if _, e, code := c.run("terminal", "blocks", "alpha", "--tab", agentTab, "--json"); code != 0 {
		t.Fatalf("agent-origin tab: %s", e)
	}
	// 6. Taking an agent tab over makes it the owner's and private.
	writeF(t, supportPath(c.home, "terminal-share.json"),
		`{"schema_version":1,"tabs":{"`+agentTab+`":{"shared":false,"changed_at":"2026-11-25T00:00:00Z","changed_by":"macos_app","taken_over_at":"2026-11-25T00:00:00Z"}}}`)
	if o, _, code := c.run("terminal", "blocks", "alpha", "--tab", agentTab, "--json"); code != 1 || o != "" {
		t.Fatalf("taken-over tab served: %d %q", code, o)
	}
	// 7. A restricted project is never readable, shared or not.
	f, _ := os.OpenFile(filepath.Join(repo, "commandem.toml"), os.O_APPEND|os.O_WRONLY, 0600)
	io.WriteString(f, "\n[privacy]\nclassification = \"restricted\"\n")
	f.Close()
	if _, e, code := c.run("add", repo); code != 0 {
		t.Fatalf("re-add: %s", e)
	}
	writeF(t, supportPath(c.home, "terminal-share.json"),
		`{"schema_version":1,"tabs":{"`+owner+`":{"shared":true,"changed_at":"2026-11-25T00:00:00Z","changed_by":"macos_app"}}}`)
	if o, e, code := c.run("terminal", "blocks", "alpha", "--tab", owner, "--json"); code != 1 || o != "" || !strings.Contains(e, "restricted") {
		t.Fatalf("restricted: %d %q %q", code, o, e)
	}

	// The log has the refusals and the unattended serve, and no terminal text.
	var unattended, plugin, restricted int
	for _, r := range blocksAccessRows(t, c) {
		if r["unattended"] == true && r["result"] == "served" {
			unattended++
		}
		if r["reason"] == "plugin" {
			plugin++
		}
		if r["reason"] == "restricted_project" {
			restricted++
		}
	}
	if unattended != 1 || plugin != 1 || restricted != 1 {
		t.Fatalf("log rows: unattended=%d plugin=%d restricted=%d", unattended, plugin, restricted)
	}
	raw, _ := os.ReadFile(supportPath(c.home, "terminal-access.jsonl"))
	if strings.Contains(string(raw), "ghp_") || strings.Contains(string(raw), "TOKEN") || strings.Contains(string(raw), "echo") {
		t.Fatal("access log contains terminal text")
	}
}
