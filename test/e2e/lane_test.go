package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The real binary, run with no terminal and no Admiral binding, must refuse
// every lane action, say so on stderr with clean stdout, and leave a refusal
// receipt and no staged request.
func TestLaneVerbRefusedWithoutAdmiralRealCLI(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	support := filepath.Join(home, "support")
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := t.Context(), func() {}
	defer cancel()
	for _, args := range [][]string{{"lane", "stop", "anyproj", "tab"}, {"lane", "start", "anyproj", "--agent", "claude"}} {
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Env = append(baseEnv(home), "COMMANDEM_HOME="+support)
		cmd.WaitDelay = time.Second
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err := cmd.Run()
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() == 0 {
			t.Fatalf("%v: want non-zero exit, got %v", args, err)
		}
		if out.Len() != 0 || !strings.Contains(errOut.String(), "commandem: lane: refused") {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errOut.String())
		}
	}
	if _, err := os.Stat(filepath.Join(support, "lane_requests")); err == nil {
		t.Fatal("a refused call staged a request")
	}
	raw, _ := os.ReadFile(filepath.Join(support, "lane_receipts.jsonl"))
	if strings.Count(string(raw), `"status":"refused"`) != 2 {
		t.Fatalf("receipts = %q", raw)
	}
}
