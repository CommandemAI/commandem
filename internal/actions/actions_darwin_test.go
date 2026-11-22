//go:build darwin

package actions

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/claudebin"
)

func TestEscapeForAppleScript(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{`a "quoted" b`, `a \"quoted\" b`},
		{`back\slash`, `back\\slash`},
		{`both \ and "`, `both \\ and \"`},
	}
	for _, tc := range tests {
		if got := escapeForAppleScript(tc.in); got != tc.want {
			t.Errorf("escapeForAppleScript(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTerminalScript(t *testing.T) {
	s := terminalScript("commandem: app", "cd '/x' && exec claude")
	for _, want := range []string{
		`tell application "Terminal"`,
		`custom title of t is "commandem: app"`, // tag placed (match)
		`do script "cd '/x' && exec claude"`,    // doCmd placed
		`set custom title of selected tab of front window to "commandem: app"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("terminalScript missing %q in:\n%s", want, s)
		}
	}

	// Injection surface: a tag / cmd containing a double-quote MUST be
	// escaped so it can't terminate the AppleScript string literal early.
	evil := terminalScript(`a"b`, `c"d`)
	if strings.Contains(evil, `is "a"b"`) {
		t.Error("unescaped double-quote in tag breaks out of the literal")
	}
	if !strings.Contains(evil, `a\"b`) || !strings.Contains(evil, `c\"d`) {
		t.Errorf("quotes not escaped:\n%s", evil)
	}
}

func TestOpenTerminal(t *testing.T) {
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenTerminal("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenTerminal (ok) = %d, want 0", code)
	}
	want := []string{"open", "-a", "Terminal", "/my/dir"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenTerminal("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenTerminal (err) = %d, want 1", code)
	}
}

func TestOpenPathem(t *testing.T) {
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenPathem("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenPathem (ok) = %d, want 0", code)
	}
	// Launch by bundle id so Pathem resolves wherever it's installed.
	want := []string{"open", "-b", "com.scarcrux.pathem", "/my/dir"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenPathem("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenPathem (err) = %d, want 1", code)
	}
}

func TestClaudeAuthLogin(t *testing.T) {
	if claudebin.Path() == "" {
		t.Skip("claude not on PATH (the verb early-returns 1; nothing to assert)")
	}
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotScript string
	runCombined = func(name string, args ...string) ([]byte, error) {
		if name == "osascript" && len(args) == 2 {
			gotScript = args[1] // the -e <script> arg
		}
		return nil, nil
	}
	if code := ClaudeAuthLogin(); code != 0 {
		t.Errorf("ClaudeAuthLogin (ok) = %d, want 0", code)
	}
	if !strings.Contains(gotScript, "exec claude auth login") {
		t.Errorf("script did not run `claude auth login`:\n%s", gotScript)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("nope"), errors.New("fail")
	}
	if code := ClaudeAuthLogin(); code != 1 {
		t.Errorf("ClaudeAuthLogin (err) = %d, want 1", code)
	}
}

// OpenAppURL shells the real macOS `open` (it isn't behind the runCombined
// seam), so this picks a scheme nothing on the machine claims -- verified
// separately that `open <unregistered-scheme>://...` fails fast with no GUI
// side effect, never a fallback browser launch. This exercises both the
// exported OpenAppURL wrapper and the darwin openAppURL implementation.
func TestOpenAppURLUnregisteredScheme(t *testing.T) {
	err := OpenAppURL("commandem-test-unregistered-scheme-9f8e7d://ping")
	if err == nil {
		t.Error("OpenAppURL(unregistered scheme) = nil error, want a failure (nothing claims it)")
	}
}

// appRunning shells the real `pgrep`, so forcing a deterministic result
// means spawning OUR OWN process whose command line contains the exact
// substring it greps for -- proving the match works regardless of whether
// the real Commandem.app also happens to be running on this machine (it
// often is, on a dev box). Overriding cmd.Args after exec.Command resolves
// the real `sleep` binary's path lets the spawned process's OS-visible
// argv (what pgrep -f sees) differ from what actually gets executed.
func TestAppRunningDetectsMatchingProcess(t *testing.T) {
	if _, err := exec.LookPath("pgrep"); err != nil {
		t.Skip("pgrep not on PATH")
	}
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep not on PATH")
	}
	cmd := exec.Command(sleepBin, "5")
	cmd.Args = []string{"Commandem.app/Contents/MacOS/Commandem", "5"}
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start fake process: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for !appRunning() {
		if time.Now().After(deadline) {
			t.Fatal("appRunning() never saw the fake matching process")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// fakeClaudeBin pins claudebin.Path() to a harmless script so OpenClaude /
// OpenAgent / OpenCloud / OpenTeleport resolve deterministically, without
// depending on (or spawning) this machine's real `claude` install.
func fakeClaudeBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// TestOpenClaudeTerminalDispatch covers the non-tmux path. The real
// Commandem.app is frequently running on a dev machine, and OpenClaude's
// in-app route would send it a live `commandem://open/...` URL via the
// REAL `open` command if appRunning() were true -- a test must never poke
// the user's live app. Pointing PATH at an empty dir makes the `pgrep`
// exec.Command inside appRunning() fail to resolve, so it deterministically
// returns false and only the mocked osascript/Terminal path below runs.
func TestOpenClaudeTerminalDispatch(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeClaudeBin(t))
	t.Setenv("TMUX", "")
	t.Setenv("PATH", t.TempDir())

	orig := runCombined
	defer func() { runCombined = orig }()

	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenClaude("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenClaude (ok) = %d, want 0", code)
	}
	if len(gotArgv) != 3 || gotArgv[0] != "osascript" || gotArgv[1] != "-e" {
		t.Fatalf("argv = %v, want [osascript -e <script>]", gotArgv)
	}
	if !strings.Contains(gotArgv[2], "exec claude") {
		t.Errorf("script did not launch claude:\n%s", gotArgv[2])
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenClaude("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenClaude (err) = %d, want 1", code)
	}

	// claudebin.Path() == "" is NOT independently exercised here: its
	// static candidate list (e.g. /opt/homebrew/bin/claude) checks real,
	// OS-absolute paths outside test control, and on a dev machine with
	// claude actually installed that branch cannot be forced hermetically
	// (same reasoning as ClaudeAuthLogin's skip above).
}

func TestOpenClaudeTmuxDispatch(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeClaudeBin(t))
	t.Setenv("TMUX", "/tmp/tmux-501/default,1234,0")

	orig := runCombined
	defer func() { runCombined = orig }()
	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenClaude("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenClaude (tmux) = %d, want 0", code)
	}
	want := []string{"tmux", "new-window", "-c", "/my/dir", "-n", "proj", "claude"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}
}

// OpenAgent(claude) delegates to OpenClaude -- same appRunning() hazard, same
// PATH-emptying mitigation.
func TestOpenAgentDelegatesToClaudeDefault(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeClaudeBin(t))
	t.Setenv("TMUX", "")
	t.Setenv("PATH", t.TempDir())

	orig := runCombined
	defer func() { runCombined = orig }()
	called := false
	runCombined = func(name string, args ...string) ([]byte, error) {
		called = true
		return nil, nil
	}
	agent, ok := agentcli.Lookup("claude")
	if !ok {
		t.Fatal("claude not registered in agentcli")
	}
	if code := OpenAgent("/my/dir", "proj", agent); code != 0 || !called {
		t.Errorf("OpenAgent(claude) = %d, called=%v, want 0/true", code, called)
	}
}

// A fabricated agent whose Bin names no real binary anywhere makes
// agent.Path() == "" deterministic, unlike claude/VS Code which are
// genuinely installed on this machine.
func TestOpenAgentBinaryNotFound(t *testing.T) {
	agent := agentcli.Agent{
		Name:    "nope",
		Bin:     "commandem-test-definitely-not-a-real-binary-xyz",
		Label:   "Nope",
		Install: "brew install nope",
	}
	if code := OpenAgent("/my/dir", "proj", agent); code != 1 {
		t.Errorf("OpenAgent(missing bin) = %d, want 1", code)
	}
}

func TestOpenAgentDispatch(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-codex")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	agent := agentcli.Agent{Name: "fake-codex-test", Bin: "fake-codex", Label: "Fake Codex", Install: "n/a"}

	orig := runCombined
	defer func() { runCombined = orig }()

	t.Setenv("TMUX", "/tmp/tmux-501/default,1234,0")
	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenAgent("/my/dir", "proj", agent); code != 0 {
		t.Errorf("OpenAgent (tmux) = %d, want 0", code)
	}
	want := []string{"tmux", "new-window", "-c", "/my/dir", "-n", "proj", "fake-codex"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	t.Setenv("TMUX", "")
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenAgent("/my/dir", "proj", agent); code != 0 {
		t.Errorf("OpenAgent (terminal) = %d, want 0", code)
	}
	if gotArgv[0] != "osascript" {
		t.Errorf("argv = %v, want osascript ...", gotArgv)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenAgent("/my/dir", "proj", agent); code != 1 {
		t.Errorf("OpenAgent (err) = %d, want 1", code)
	}
}

func TestOpenCloudDispatch(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeClaudeBin(t))

	orig := runCombined
	defer func() { runCombined = orig }()
	// runCombined is mocked below, so the generated inner shell command
	// (which deletes its own staged task file on real execution, see
	// cloudLaunchCommand) never actually runs here -- clean up the staged
	// files ourselves so TestCloudLaunchCommand's leftover-file check
	// elsewhere in this package doesn't trip over them.
	defer func() {
		leftover, _ := filepath.Glob(filepath.Join(os.TempDir(), "commandem-cloud-task-*.txt"))
		for _, f := range leftover {
			_ = os.Remove(f)
		}
	}()

	t.Setenv("TMUX", "/tmp/tmux-501/default,1234,0")
	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenCloud("/my/dir", "proj", "do the thing"); code != 0 {
		t.Errorf("OpenCloud (tmux) = %d, want 0", code)
	}
	if gotArgv[0] != "tmux" {
		t.Errorf("argv = %v, want tmux ...", gotArgv)
	}

	t.Setenv("TMUX", "")
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenCloud("/my/dir", "proj", "do the thing"); code != 0 {
		t.Errorf("OpenCloud (terminal) = %d, want 0", code)
	}
	if gotArgv[0] != "osascript" {
		t.Errorf("argv = %v, want osascript ...", gotArgv)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenCloud("/my/dir", "proj", "do the thing"); code != 1 {
		t.Errorf("OpenCloud (err) = %d, want 1", code)
	}
}

func TestOpenTeleportDispatch(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeClaudeBin(t))

	orig := runCombined
	defer func() { runCombined = orig }()

	t.Setenv("TMUX", "/tmp/tmux-501/default,1234,0")
	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenTeleport("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenTeleport (tmux) = %d, want 0", code)
	}
	want := []string{"tmux", "new-window", "-c", "/my/dir", "-n", "proj (teleport)", "claude --teleport"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	t.Setenv("TMUX", "")
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenTeleport("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenTeleport (terminal) = %d, want 0", code)
	}
	if gotArgv[0] != "osascript" || !strings.Contains(gotArgv[2], "claude --teleport") {
		t.Errorf("argv = %v, want osascript running claude --teleport", gotArgv)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenTeleport("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenTeleport (err) = %d, want 1", code)
	}
}

// TestTerminalScriptSkipsTablessWindows pins the fix for the sign-in failure
// "Terminal got an error: Can't get every tab of item 3 of every window
// (-1728)": a window with no tabs (Settings, Inspector) must not abort the
// scan, so `tabs of w` has to sit inside a per-window try. The script is also
// compiled (never run) with osacompile so the guard can't leave it invalid.
func TestTerminalScriptSkipsTablessWindows(t *testing.T) {
	s := terminalScript("commandem: auth", "exec claude auth login")
	tryAt := strings.Index(s, "try")
	scanAt := strings.Index(s, "repeat with t in tabs of w")
	endAt := strings.Index(s, "end try")
	if tryAt < 0 || scanAt < 0 || endAt < 0 || !(tryAt < scanAt && scanAt < endAt) {
		t.Fatalf("tab scan is not guarded by a per-window try:\n%s", s)
	}
	if strings.Index(s, "repeat with w in windows") > tryAt {
		t.Fatalf("try must be inside the window loop so one bad window is skipped:\n%s", s)
	}
	if strings.Index(s, "do script") < endAt {
		t.Fatalf("opening the new tab must not be inside the guard:\n%s", s)
	}

	osacompile, err := exec.LookPath("osacompile")
	if err != nil {
		t.Skip("osacompile not available")
	}
	out := filepath.Join(t.TempDir(), "s.scpt")
	cmd := exec.Command(osacompile, "-o", out)
	cmd.Stdin = strings.NewReader(s)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script does not compile: %v: %s\n%s", err, b, s)
	}
}
