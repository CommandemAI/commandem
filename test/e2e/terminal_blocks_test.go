package e2e

import (
	"bytes"
	"encoding/json"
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
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	// screen resets HOME to the passwd home for its windows, so point zsh at a
	// private ZDOTDIR: the test must never read or append to the real dotfiles
	// or history.
	zdot := filepath.Join(c.home, "zdot")
	if err := os.MkdirAll(zdot, 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"SHELL=/bin/zsh", "TERM=xterm-256color", "ZDOTDIR=" + zdot}
	defer c.runEnv(env, "open", "--shell-session", "close-all")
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
	for _, env := range [][]string{{"COMMANDEM_AGENT_RUN=1"}, {"COMMANDEM_PLUGIN=1"}} {
		if o, e, code := c.runEnv(env, "terminal", "blocks", "alpha", "--tab", s.ID, "--json"); code != 1 || o != "" || !strings.HasPrefix(e, "commandem: ") {
			t.Fatalf("%v: code=%d out=%q err=%q", env, code, o, e)
		}
	}
	if _, e, code := c.run("terminal", "blocks", "alpha", "--json"); code != 2 || !strings.Contains(e, "--tab") {
		t.Fatalf("missing --tab: %d %q", code, e)
	}
}
