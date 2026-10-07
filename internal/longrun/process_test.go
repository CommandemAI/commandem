package longrun

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"testing"
	"time"
)

// longrunHelperEnv marks a subprocess invocation of this test binary as the
// long-lived helper process pgrepFirst/psElapsed tests spawn and pgrep for.
// This follows the project's established "re-exec the test binary with
// -test.run restricted to one selector test" pattern (see
// internal/capbroker/decision_failure_capture_test.go): unset, the selector
// test below is a no-op, so running the suite normally never spawns anyone.
const longrunHelperEnv = "COMMANDEM_LONGRUN_TEST_HELPER"

// TestLongrunHelperProcess is the selector test. Spawned as
// `<thisbinary> -test.run=^TestLongrunHelperProcess$ ... <marker-arg>` with
// longrunHelperEnv set, it sleeps so pgrepFirst/psElapsed have a real,
// killable process to find. The marker lives in argv (a trailing positional
// the testing flag parser leaves untouched), not the env, because pgrep -f
// matches a process's command line, not its environment.
func TestLongrunHelperProcess(t *testing.T) {
	if os.Getenv(longrunHelperEnv) == "" {
		return
	}
	time.Sleep(30 * time.Second)
}

// spawnMarkedProcess starts a real subprocess whose command line contains
// marker, so pgrepFirst(ctx, marker) can find it deterministically without
// risking a match against an unrelated real system process. The process is
// killed and reaped via t.Cleanup.
func spawnMarkedProcess(t *testing.T, marker string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0],
		"-test.run=^TestLongrunHelperProcess$", "-test.v=true", "-test.count=1",
		"commandem-longrun-helper-arg-"+marker)
	cmd.Env = append(os.Environ(), longrunHelperEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("spawn marked helper process: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return cmd
}

// waitForPgrepMatch polls pgrepFirst until it finds pid for marker or the
// deadline passes -- a spawned process does not become pgrep-visible
// instantaneously.
func waitForPgrepMatch(t *testing.T, marker string, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got := pgrepFirst(context.Background(), marker); got == pid {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("pgrepFirst never matched marker %q to pid %d within 5s", marker, pid)
}

func TestPgrepFirst(t *testing.T) {
	marker := fmt.Sprintf("commandem-longrun-pgrep-marker-%d-%d", os.Getpid(), time.Now().UnixNano())
	cmd := spawnMarkedProcess(t, marker)
	waitForPgrepMatch(t, marker, cmd.Process.Pid)

	t.Run("no match returns zero", func(t *testing.T) {
		if got := pgrepFirst(context.Background(), "commandem-longrun-definitely-unmatched-zzz-13572468"); got != 0 {
			t.Errorf("pgrepFirst(unmatched) = %d, want 0", got)
		}
	})
}

func TestPsElapsed(t *testing.T) {
	marker := fmt.Sprintf("commandem-longrun-ps-marker-%d-%d", os.Getpid(), time.Now().UnixNano())
	cmd := spawnMarkedProcess(t, marker)
	pid := cmd.Process.Pid

	var got string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got = psElapsed(context.Background(), pid)
		if got != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got == "" {
		t.Fatalf("psElapsed(%d) stayed empty for a known-running process", pid)
	}
	for _, r := range got {
		if r != ':' && r != '-' && (r < '0' || r > '9') {
			t.Fatalf("psElapsed(%d) = %q has unexpected format character %q", pid, got, r)
		}
	}

	t.Run("nonexistent pid returns empty", func(t *testing.T) {
		quick := exec.Command("sh", "-c", "exit 0")
		if err := quick.Run(); err != nil {
			t.Fatalf("quick helper process failed: %v", err)
		}
		dead := quick.Process.Pid
		if got := psElapsed(context.Background(), dead); got != "" {
			t.Errorf("psElapsed(%d) (already exited) = %q, want empty", dead, got)
		}
	})
}

func TestCachedCompile(t *testing.T) {
	t.Run("caches a compiled pattern by identity", func(t *testing.T) {
		pattern := `cached (\d+) pattern`
		re1 := cachedCompile(pattern)
		if re1 == nil {
			t.Fatal("expected a compiled regexp, got nil")
		}
		re2 := cachedCompile(pattern)
		if re1 != re2 {
			t.Error("expected the identical *regexp.Regexp instance on a cache hit")
		}
	})

	t.Run("invalid pattern returns nil and is never cached", func(t *testing.T) {
		pattern := `commandem-longrun-invalid(unterminated`
		if got := cachedCompile(pattern); got != nil {
			t.Errorf("invalid pattern compiled to %v, want nil", got)
		}
		if got := cachedCompile(pattern); got != nil {
			t.Errorf("invalid pattern compiled to %v on retry, want nil", got)
		}
		compiledRegexCacheMu.Lock()
		_, cached := compiledRegexCache[pattern]
		compiledRegexCacheMu.Unlock()
		if cached {
			t.Error("an invalid pattern was cached")
		}
	})

	t.Run("concurrent callers never race and converge on one instance", func(t *testing.T) {
		pattern := `commandem-longrun-concurrent (\d+) marker`
		var wg sync.WaitGroup
		results := make([]*regexp.Regexp, 32)
		for i := range results {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i] = cachedCompile(pattern)
			}(i)
		}
		wg.Wait()
		for i, re := range results {
			if re == nil {
				t.Fatalf("result %d is nil", i)
			}
			if re != results[0] {
				t.Errorf("result %d is a different *regexp.Regexp instance than result 0", i)
			}
		}
	})
}
