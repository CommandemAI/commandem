package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
	"time"
)

// Keep the wrapper's privacy, cap and failure controls in ordinary full Go.
// The Python receiver runs only owned fake Go commands and decoy state.
func TestHookGoTestPrivateHomeControls(t *testing.T) {
	// Platform exception: this tracked hook requires Bash and POSIX process
	// groups; its controls remain mandatory on macOS and Linux.
	if runtime.GOOS == "windows" {
		t.Skip("tracked Bash/POSIX Go-test hook is not applicable on Windows")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("Go-test wrapper controls require Python 3:", err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// Go tracks files opened by this process, not files read by the Python
	// receiver or its shell children. Declare the wrapper controls' inputs.
	for _, input := range []string{
		"test_go_test_private_home.py",
		"git-hooks/go-test-capped.sh",
		"go_package_jobs.py",
		"native-qualification/snapshot-child.py",
	} {
		f, err := os.Open(filepath.Join(root, "scripts", input))
		if err != nil {
			t.Fatalf("Go-test wrapper control input %s: %v", input, err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	tmp := filepath.Join(home, "tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-B", filepath.Join(root, "scripts", "test_go_test_private_home.py"))
	cmd.Dir = root
	cmd.Env = append(baseEnv(home), "TMPDIR="+tmp)
	cmd.WaitDelay = time.Second
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("Go-test wrapper controls exceeded their 30-second bound: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("Go-test wrapper controls did not close successfully: %v\n%s", err, output)
	}
	summary := regexp.MustCompile(`(?m)^Ran 20 tests in [0-9]+(?:\.[0-9]+)?s\r?$`)
	ok := regexp.MustCompile(`(?m)^OK\r?$`)
	if len(summary.FindAll(output, -1)) != 1 || len(ok.FindAll(output, -1)) != 1 {
		t.Fatalf("Go-test wrapper controls must execute all 20 methods with no skips:\n%s", output)
	}
	t.Logf("Go-test wrapper controls closed with all 20 methods:\n%s", output)
}
