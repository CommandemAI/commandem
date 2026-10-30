package actions

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestShellQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/simple/path", "'/simple/path'"},
		{"/has space/dir", "'/has space/dir'"},
		{"/it's/here", `'/it'\''s/here'`},
	}
	for _, tc := range tests {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// cloudLaunchCommand stages a long/quote-heavy task through a temp file
// rather than embedding it in the AppleScript literal that dispatches it --
// verified 2026-09-23 that a real ~1.4KB task, and separately a quote-free
// 1289-char filler string, both hung with no `claude` process ever spawned
// when embedded directly (an undocumented `do script` length limit, not a
// quoting bug). This proves the round trip end to end via a fake `claude`
// that echoes its argument, without any AppleScript/Terminal.app or real
// claude CLI involved.
func TestCloudLaunchCommand(t *testing.T) {
	longTask := `line with "quotes" and 'apostrophes' and ` + strings.Repeat("word ", 400) + "end"
	cmdStr, err := cloudLaunchCommand(longTask)
	if err != nil {
		t.Fatalf("cloudLaunchCommand: %v", err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nshift\nprintf '%s' \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", cmdStr)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running generated command: %v\n%s", err, out)
	}
	if string(out) != longTask {
		t.Errorf("round-tripped task = %q, want %q", out, longTask)
	}
	if leftover, _ := filepath.Glob(filepath.Join(os.TempDir(), "commandem-cloud-task-*.txt")); len(leftover) != 0 {
		t.Errorf("temp task file(s) left behind: %v", leftover)
	}
}

// codePath must not depend on the inherited PATH. The menubar is a GUI
// process with launchd's PATH (/usr/bin:/bin:/usr/sbin:/sbin), so `code` --
// which installs to /usr/local/bin or /opt/homebrew/bin -- is invisible to a
// bare exec.LookPath. That is the field report "open project in VS Code from
// the tray did nothing", and the same class as the claudebin resolver.
func TestCodePathFoundWithoutPATH(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin") // launchd's PATH
	if _, err := exec.LookPath("code"); err == nil {
		t.Skip("code is on the launchd PATH here; nothing to prove")
	}
	real := "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"
	if _, err := os.Stat(real); err != nil {
		t.Skip("VS Code not installed on this machine")
	}
	if got := codePath(); got == "" {
		t.Error("codePath() empty with VS Code installed but not on PATH -- the tray menu would silently do nothing")
	}
}

// inTmux is a one-line env check; both states are deterministic and need no
// subprocess.
func TestInTmux(t *testing.T) {
	t.Setenv("TMUX", "")
	if inTmux() {
		t.Error("inTmux() = true with TMUX unset")
	}
	t.Setenv("TMUX", "/tmp/tmux-501/default,1234,0")
	if !inTmux() {
		t.Error("inTmux() = false with TMUX set")
	}
}

func TestLaunchLine(t *testing.T) {
	tests := []struct{ dir, cmd, want string }{
		{"/my/dir", "claude", "cd '/my/dir' && exec claude"},
		// shellQuote's escaping must round-trip through LaunchLine too.
		{"/it's/here", "codex", `cd '/it'\''s/here' && exec codex`},
	}
	for _, tc := range tests {
		if got := LaunchLine(tc.dir, tc.cmd); got != tc.want {
			t.Errorf("LaunchLine(%q, %q) = %q, want %q", tc.dir, tc.cmd, got, tc.want)
		}
	}
}

// openInTmux itself is OS-agnostic (it always shells `tmux` via the
// runCombined seam, regardless of darwin/linux), so it's tested here rather
// than in a build-tagged file.
func TestOpenInTmux(t *testing.T) {
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := openInTmux("/my/dir", "proj", "claude"); code != 0 {
		t.Errorf("openInTmux (ok) = %d, want 0", code)
	}
	want := []string{"tmux", "new-window", "-c", "/my/dir", "-n", "proj", "claude"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	// A window name over 24 chars is truncated (Terminal/tmux tab width).
	long := strings.Repeat("x", 40)
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	openInTmux("/my/dir", long, "claude")
	if gotArgv[5] != long[:24] {
		t.Errorf("window name = %q, want truncated to %q", gotArgv[5], long[:24])
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := openInTmux("/my/dir", "proj", "claude"); code != 1 {
		t.Errorf("openInTmux (err) = %d, want 1", code)
	}
}

// OpenCode's resolver tries exec.LookPath("code") before any hardcoded
// candidate, so prepending a fake, harmless `code` script to PATH makes it
// win the lookup -- without that, codePath() would resolve to this
// machine's REAL VS Code install (if any) and OpenCode would actually
// launch it, which a test must never do.
func TestOpenCodeFoundOnPATH(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "code")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if code := OpenCode("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenCode (fake `code` on PATH) = %d, want 0", code)
	}
}

// OpenCode's cmd.Start() error path is forced by giving the resolved `code`
// an unresolvable shebang interpreter: LookPath only checks the file's own
// executable bit (so it still resolves), but the kernel fails the actual
// fork/exec at Start() time, deterministically and without any file-removal
// race.
func TestOpenCodeStartFailure(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "code")
	if err := os.WriteFile(fake, []byte("#!/nonexistent/interpreter-xyz\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if code := OpenCode("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenCode (bad interpreter) = %d, want 1", code)
	}
}

// RunProviderSignInAt's error path (an unrecognized provider) never reaches
// syscall.Exec, so it's safe to call in-process and assert directly.
func TestRunProviderSignInAtUnknownProvider(t *testing.T) {
	if code := RunProviderSignInAt("not-a-real-provider", ""); code != 1 {
		t.Errorf("RunProviderSignInAt(unknown) = %d, want 1", code)
	}
}

func TestRunProviderSignInUnknownProvider(t *testing.T) {
	if code := RunProviderSignIn("not-a-real-provider"); code != 1 {
		t.Errorf("RunProviderSignIn(unknown) = %d, want 1", code)
	}
}

// RunProviderSignInAt's success path calls syscall.Exec, which REPLACES the
// calling process's image -- calling it directly from this test process
// would terminate the `go test` run itself. So this re-execs the compiled
// test binary as a CHILD process (the standard Go subprocess-helper
// pattern): the child, flagged via an env sentinel, calls
// RunProviderSignInAt for real, which execs into a fake `claude` pinned via
// COMMANDEM_CLAUDE_BIN. The parent only ever observes the child's
// stdout/exit code, so the replacement is safely contained to that
// disposable subprocess.
// RunProviderSignInAt's per-provider env switch and its syscall.Exec call
// only run once providerSignInExecutable resolves a real bin -- but calling
// syscall.Exec with a genuinely runnable target would replace THIS test
// process (the hazard the subprocess helper below exists to contain). A
// broken shebang interpreter resolves as an ordinary executable file (it
// passes isExecutable()'s permission-bit check, so providerSignInExecutable
// succeeds) yet fails at the kernel's execve(2) without ever replacing the
// calling process -- safe to run in-process, and it's what actually earns
// coverage credit for the switch + the syscall.Exec call itself: a
// subprocess's coverage counters are a separate process execution and are
// never merged into this package's -coverprofile.
func TestRunProviderSignInAtSyscallExecFailure(t *testing.T) {
	tests := []struct{ provider, envVar string }{
		{"claude", "COMMANDEM_CLAUDE_BIN"},
		{"codex", "COMMANDEM_CODEX_BIN"},
		{"gemini", "COMMANDEM_GEMINI_BIN"},
		{"antigravity", "COMMANDEM_ANTIGRAVITY_BIN"},
		{"grok", "COMMANDEM_GROK_BIN"}, // EXPERIMENTAL
	}
	for _, tc := range tests {
		t.Run(tc.provider, func(t *testing.T) {
			fake := filepath.Join(t.TempDir(), "bad-shebang-bin")
			if err := os.WriteFile(fake, []byte("#!/nonexistent/interpreter-xyz\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv(tc.envVar, fake)
			if code := RunProviderSignInAt(tc.provider, ""); code != 1 {
				t.Errorf("RunProviderSignInAt(%s) = %d, want 1 (syscall.Exec fails on the broken interpreter)", tc.provider, code)
			}
		})
	}
}

// TestRunProviderSignInAtExecsResolvedBinary proves the OTHER half: that a
// GENUINELY successful syscall.Exec really does hand off to the resolved
// binary (argv + exit code), which the failure-only test above cannot show.
func TestRunProviderSignInAtExecsResolvedBinary(t *testing.T) {
	if provider := os.Getenv("COMMANDEM_TEST_REEXEC_SIGNIN"); provider != "" {
		code := RunProviderSignInAt(provider, "")
		os.Exit(code) // only reached if syscall.Exec itself failed
	}

	// One case per provider so RunProviderSignInAt's per-provider CleanEnvAt/
	// EnvAt switch (not just the shared syscall.Exec call) gets exercised.
	tests := []struct {
		provider, envVar, wantArgs string
	}{
		{"claude", "COMMANDEM_CLAUDE_BIN", "auth:login"},
		{"codex", "COMMANDEM_CODEX_BIN", "login:"},
		{"gemini", "COMMANDEM_GEMINI_BIN", ":"},
		{"antigravity", "COMMANDEM_ANTIGRAVITY_BIN", ":"},
		{"grok", "COMMANDEM_GROK_BIN", "login:"}, // EXPERIMENTAL
	}
	for _, tc := range tests {
		t.Run(tc.provider, func(t *testing.T) {
			fake := filepath.Join(t.TempDir(), "fake-bin")
			script := "#!/bin/sh\necho \"SIGNED_IN:$1:$2\"\nexit 7\n"
			if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestRunProviderSignInAtExecsResolvedBinary$")
			cmd.Env = append(os.Environ(),
				"COMMANDEM_TEST_REEXEC_SIGNIN="+tc.provider,
				tc.envVar+"="+fake,
			)
			out, err := cmd.CombinedOutput()
			if !strings.Contains(string(out), "SIGNED_IN:"+tc.wantArgs) {
				t.Fatalf("syscall.Exec did not hand off to the resolved binary: out=%q err=%v", out, err)
			}
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 7 {
				t.Fatalf("expected the exec'd binary's own exit code (7) to propagate, got err=%v", err)
			}
		})
	}
}
