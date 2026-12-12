package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestReleaseExportContracts(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("release-export fixture checks require Python 3; no publication is performed")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// The Python suite launches several real Git and export subprocesses.
	// Give the suite room to finish on a busy host; its individual operations
	// still have their own deadlines.
	const fixtureBudget = 3 * time.Minute
	ctx, cancel := context.WithTimeout(t.Context(), fixtureBudget)
	defer cancel()
	if _, err := os.Stat(filepath.Join(root, "scripts", "test_release_public.py")); err != nil {
		t.Skip("scripts/test_release_public.py is private tooling, withheld from the public export")
	}
	cmd := exec.CommandContext(ctx, python, filepath.Join(root, "scripts", "test_release_public.py"))
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	if output, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			t.Fatalf("local release-export fixtures: %v (budget %s): %v\n%s", ctx.Err(), fixtureBudget, err, output)
		}
		t.Fatalf("local release-export fixtures: %v\n%s", err, output)
	}
}
