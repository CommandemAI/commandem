//go:build darwin

package termreq

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// TestSeatbeltHelperStage is the child of TestSeatbeltRunCannotStageRequest.
// It does nothing unless launched by that test.
func TestSeatbeltHelperStage(t *testing.T) {
	if os.Getenv("TERMREQ_SEATBELT_HELPER") != "1" {
		t.Skip("child process of TestSeatbeltRunCannotStageRequest")
	}
	// Prove the child really ran inside the profile's allowed area.
	if err := os.WriteFile(filepath.Join(os.Getenv("TERMREQ_RUNDIR"), "alive"), []byte("1"), 0o600); err != nil {
		os.Exit(4)
	}
	d := testDeps(tableOf("/bin/zsh"))
	req, r := Prepare(runInput("npm run dev"), d)
	if r != nil {
		os.Exit(5)
	}
	if r := Stage(req, time.Now(), false); r != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

// A request is an inert file, and under a kernel sandbox the agent cannot even
// stage one: writes outside the run dir are denied. The same child, unconfined,
// stages successfully, so the refusal is the sandbox and not a broken helper.
func TestSeatbeltRunCannotStageRequest(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec is not available")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launch := func(sandboxed bool) (int, string, string) {
		root, _ := filepath.EvalSymlinks(t.TempDir())
		support := filepath.Join(root, "support")
		rundir := filepath.Join(root, "run")
		if err := os.MkdirAll(rundir, 0o700); err != nil {
			t.Fatal(err)
		}
		name, args := exe, []string{"-test.run=^TestSeatbeltHelperStage$"}
		if sandboxed {
			var ok bool
			name, args, ok = sandbox.WrapWriteConfined(exe, args, []string{rundir})
			if !ok {
				t.Skip("sandbox unavailable")
			}
		}
		cmd := exec.Command(name, args...)
		cmd.Env = append(os.Environ(),
			"TERMREQ_SEATBELT_HELPER=1", "TERMREQ_RUNDIR="+rundir,
			"HOME="+root, "COMMANDEM_HOME="+support, "COMMANDEM_SUPPORT_DIR="+support,
			"COMMANDEM_TEST_ALLOW_STARTUP_SUPPORT_DIR=1", "TMPDIR="+rundir, "GOTMPDIR="+rundir)
		code := 0
		if out, err := cmd.CombinedOutput(); err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("launch: %v", err)
			}
			code = ee.ExitCode()
			t.Logf("child output: %s", out)
		}
		return code, rundir, filepath.Join(support, "terminal-requests")
	}
	code, rundir, reqDir := launch(false)
	if code != 0 {
		t.Fatalf("control: unconfined child exited %d, want 0 (it must stage)", code)
	}
	if ents, _ := os.ReadDir(reqDir); len(ents) == 0 {
		t.Fatal("control: unconfined child left no request file")
	}
	_ = rundir
	code, rundir, reqDir = launch(true)
	if _, err := os.Stat(filepath.Join(rundir, "alive")); err != nil {
		t.Fatalf("sandboxed child never ran inside the allowed dir (code %d): %v", code, err)
	}
	if code != 3 {
		t.Fatalf("sandboxed child exited %d, want 3 (stage refused)", code)
	}
	if ents, _ := os.ReadDir(reqDir); len(ents) != 0 {
		t.Fatalf("sandboxed child staged %d file(s)", len(ents))
	}
}
