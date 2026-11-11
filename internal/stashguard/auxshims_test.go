package stashguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// setupAux isolates COMMANDEM_HOME + real-git resolution (same as setup())
// and sets the TEST PROCESS's own PATH to exactly pathDirs -- the signal
// ensureAuxShims/realBinaryOnPath read to decide whether timeout/tac are
// "already on PATH". Returns the shim dir.
func setupAux(t *testing.T, pathDirs ...string) (shimDir string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "")
	t.Setenv(OverrideEnv, "")
	outFile := filepath.Join(t.TempDir(), "argv.out")
	// realGitEnvOverride is checked BEFORE exec.LookPath, so narrowing PATH
	// below never breaks git resolution.
	t.Setenv(realGitEnvOverride, fakeGit(t, outFile))
	t.Setenv("PATH", strings.Join(pathDirs, string(os.PathListSeparator)))
	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir() error: %v", err)
	}
	if dir == "" {
		t.Fatal("Dir() returned empty; expected an active shim")
	}
	return dir
}

// fakeBinary writes a tiny executable named `name` into a fresh temp dir
// and returns that dir, so a test can simulate "the real command already
// exists on PATH" deterministically regardless of what the host machine
// actually has installed.
func fakeBinary(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// runAux runs the named shim (timeout/tac) from shimDir with a REALISTIC
// PATH for its own internals (sleep/kill/awk/tail/date all need to
// resolve), mirroring what PrependPATH actually hands a spawned agent:
// the shim dir FIRST, then the standard system dirs.
func runAux(t *testing.T, shimDir, name string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(shimDir, name), args...)
	cmd.Env = []string{"PATH=" + shimDir + string(os.PathListSeparator) + "/bin:/usr/bin"}
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("running %s shim: %v", name, err)
		}
	}
	return outBuf.String(), errBuf.String(), code
}

func TestAuxShimsWrittenWhenRealCommandsAbsent(t *testing.T) {
	dir := setupAux(t, t.TempDir()) // an empty dir: neither timeout nor tac resolve
	for _, name := range []string{"timeout", "tac"} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("%s shim not written: %v", name, err)
		}
		if info.Mode()&0o111 == 0 {
			t.Fatalf("%s shim is not executable: %v", name, info.Mode())
		}
	}
}

func TestAuxShimsNeverShadowARealTimeout(t *testing.T) {
	realDir := fakeBinary(t, "timeout")
	dir := setupAux(t, realDir) // only "timeout" is real; "tac" is still absent
	if _, err := os.Stat(filepath.Join(dir, "timeout")); err == nil {
		t.Fatal("a real timeout is on PATH; commandem must not shadow it with its own shim")
	}
	if _, err := os.Stat(filepath.Join(dir, "tac")); err != nil {
		t.Fatalf("tac shim should still be written (it has no real binary on PATH): %v", err)
	}
}

func TestAuxShimsNeverShadowARealTac(t *testing.T) {
	realDir := fakeBinary(t, "tac")
	dir := setupAux(t, realDir)
	if _, err := os.Stat(filepath.Join(dir, "tac")); err == nil {
		t.Fatal("a real tac is on PATH; commandem must not shadow it with its own shim")
	}
	if _, err := os.Stat(filepath.Join(dir, "timeout")); err != nil {
		t.Fatalf("timeout shim should still be written (it has no real binary on PATH): %v", err)
	}
}

// A real binary appearing on PATH AFTER a prior run already wrote the shim
// (e.g. the owner installs coreutils) must remove the now-stale shim on
// the next run, not leave it shadowing the real thing forever.
func TestAuxShimRemovedOnceTheRealBinaryAppears(t *testing.T) {
	empty := t.TempDir()
	dir := setupAux(t, empty)
	if _, err := os.Stat(filepath.Join(dir, "timeout")); err != nil {
		t.Fatalf("expected the shim to exist first: %v", err)
	}
	realDir := fakeBinary(t, "timeout")
	t.Setenv("PATH", realDir)
	ensureAuxShims(dir)
	if _, err := os.Stat(filepath.Join(dir, "timeout")); err == nil {
		t.Fatal("stale timeout shim should be removed once a real timeout is on PATH")
	}
}

func TestTimeoutShimPassesThroughAFastCommand(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	out, _, code := runAux(t, dir, "timeout", "5", "echo", "hi")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if strings.TrimSpace(out) != "hi" {
		t.Fatalf("stdout = %q, want %q", out, "hi")
	}
}

func TestTimeoutShimPreservesANonZeroExit(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	_, _, code := runAux(t, dir, "timeout", "5", "sh", "-c", "exit 3")
	if code != 3 {
		t.Fatalf("exit code = %d, want 3 (the command's own, untouched by timeout)", code)
	}
}

func TestTimeoutShimExits124OnAnActualTimeout(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	_, _, code := runAux(t, dir, "timeout", "1", "sleep", "5")
	if code != 124 {
		t.Fatalf("exit code = %d, want 124 (GNU timeout's own convention)", code)
	}
}

func TestTimeoutShimAcceptsSecondsSuffix(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	_, _, code := runAux(t, dir, "timeout", "1s", "sleep", "5")
	if code != 124 {
		t.Fatalf("exit code = %d, want 124 for a 1s-suffixed duration", code)
	}
}

// No recursion: the shim dir goes FIRST on PATH (mirroring exactly what
// PrependPATH hands a spawned agent), and the shim must still complete --
// it never tries to resolve "timeout" by name against that PATH, so a
// shim-shadowed-by-itself scenario cannot loop.
func TestTimeoutShimDoesNotRecurseWhenItsOwnDirIsFirstOnPATH(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	for _, name := range []string{"timeout", "tac"} {
		path := filepath.Join(dir, name)
		script, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s shim: %v", name, err)
		}
		if strings.Contains(string(script), "exec "+name) || strings.Contains(string(script), name+" \"$@\"") {
			t.Fatalf("%s shim appears to invoke itself by name; recursion risk:\n%s", name, script)
		}
	}
	out, _, code := runAux(t, dir, "timeout", "5", "echo", "no-recursion")
	if code != 0 || strings.TrimSpace(out) != "no-recursion" {
		t.Fatalf("timeout shim with its own dir first on PATH: out=%q code=%d", out, code)
	}
}

func TestTacShimReversesLines(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("forced tac compatibility shim executes macOS BSD tail -r; Linux uses native tac")
	}
	dir := setupAux(t, t.TempDir())
	f := filepath.Join(t.TempDir(), "lines.txt")
	if err := os.WriteFile(f, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, code := runAux(t, dir, "tac", f)
	if code != 0 {
		t.Fatalf("tac exit code = %d, want 0", code)
	}
	if out != "three\ntwo\none\n" {
		t.Fatalf("tac output = %q, want reversed lines", out)
	}
}

func TestTacShimReadsStdin(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("forced tac compatibility shim executes macOS BSD tail -r; Linux uses native tac")
	}
	dir := setupAux(t, t.TempDir())
	cmd := exec.Command(filepath.Join(dir, "tac"))
	cmd.Env = []string{"PATH=" + dir + string(os.PathListSeparator) + "/bin:/usr/bin"}
	cmd.Stdin = strings.NewReader("a\nb\nc\n")
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("tac via stdin: %v", err)
	}
	if out.String() != "c\nb\na\n" {
		t.Fatalf("tac stdin output = %q, want reversed lines", out.String())
	}
}

func TestPrependPATHIncludesWorkingTimeoutAndTac(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	env := PrependPATH([]string{"PATH=/bin:/usr/bin"})
	var gotPATH string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			gotPATH = strings.TrimPrefix(kv, "PATH=")
		}
	}
	if !strings.HasPrefix(gotPATH, dir) {
		t.Fatalf("PrependPATH did not put the shim dir first: %q", gotPATH)
	}
	// exec.Command resolves a bare name via the CALLING process's own PATH
	// (not cmd.Env) -- a Go stdlib nuance, not a production concern (a
	// spawned agent's own shell resolves names against ITS inherited env,
	// which IS cmd.Env). Match the calling process's PATH to gotPATH so
	// this test exercises the same plain-name resolution a real agent
	// child gets.
	t.Setenv("PATH", gotPATH)
	cmd := exec.Command("timeout", "5", "echo", "via-prepend-path")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("timeout resolved via PrependPATH's PATH failed: %v", err)
	}
	if strings.TrimSpace(string(out)) != "via-prepend-path" {
		t.Fatalf("output = %q", out)
	}
}

// A pipeline such as `printf msg | timeout 60 cmd` must hand its stdin to cmd,
// exactly like GNU timeout. A POSIX shell redirects the stdin of a background
// job to /dev/null, so the shim must rebind it explicitly.
func TestTimeoutShimForwardsStdin(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	cmd := exec.Command(filepath.Join(dir, "timeout"), "5", "cat")
	cmd.Env = []string{"PATH=" + dir + string(os.PathListSeparator) + "/bin:/usr/bin"}
	cmd.Stdin = strings.NewReader("piped message\n")
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("timeout cat: %v", err)
	}
	if out.String() != "piped message\n" {
		t.Fatalf("stdin was not forwarded through the timeout shim: got %q", out.String())
	}
}

// The watcher's `sleep` must not outlive a command that finished early while
// still holding the shim's stdout: a consumer reading the pipe (a pipeline,
// cmd.Run with a Buffer) would otherwise wait out the whole timeout.
func TestTimeoutShimDoesNotHoldStdoutAfterFastCommand(t *testing.T) {
	dir := setupAux(t, t.TempDir())
	cmd := exec.Command(filepath.Join(dir, "timeout"), "60", "sleep", "1")
	cmd.Env = []string{"PATH=" + dir + string(os.PathListSeparator) + "/bin:/usr/bin"}
	var out strings.Builder
	cmd.Stdout = &out
	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shim kept stdout open after the command finished (orphaned sleep)")
	}
}
