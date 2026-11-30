package stashguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildEnv builds a shim dir plus a "real" dir holding a fake go, swift and
// commandem that each log their argv to a file.
func buildEnv(t *testing.T) (shimDir, fakeDir, logFile string) {
	t.Helper()
	shimDir = setupAux(t, t.TempDir())
	fakeDir = t.TempDir()
	logFile = filepath.Join(t.TempDir(), "calls.log")
	for _, n := range []string{"go", "swift", "commandem"} {
		body := "#!/bin/sh\necho \"" + n + " $*\" >> " + logFile + "\n"
		if err := os.WriteFile(filepath.Join(fakeDir, n), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func runBuild(t *testing.T, shimDir, fakeDir, name string, extraEnv []string, args ...string) (stderr string, code int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(shimDir, name), args...)
	cmd.Env = append([]string{"PATH=" + shimDir + ":" + fakeDir + ":/bin:/usr/bin"}, extraEnv...)
	var eb strings.Builder
	cmd.Stderr = &eb
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %s: %v", name, err)
		}
		code = ee.ExitCode()
	}
	return eb.String(), code
}

func calls(t *testing.T, f string) string {
	b, _ := os.ReadFile(f)
	return strings.TrimSpace(string(b))
}

func TestGoTestOutsideSlotRoutesThroughSlotRun(t *testing.T) {
	s, f, log := buildEnv(t)
	errOut, code := runBuild(t, s, f, "go", nil, "test", "./x")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	want := "commandem slot run --label shim-go-test -- " + f + "/go test ./x"
	if got := calls(t, log); got != want {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	if !strings.Contains(errOut, "Heavy builds and test runs go through commandem slot run") {
		t.Fatalf("missing disclosure: %q", errOut)
	}
}

func TestGoTestInsideSlotRunsRealDirectly(t *testing.T) {
	s, f, log := buildEnv(t)
	_, code := runBuild(t, s, f, "go", []string{BuildSlotHeldEnv + "=1"}, "test", "./x")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := calls(t, log); got != "go test ./x" {
		t.Fatalf("calls = %q, want the real go directly", got)
	}
}

func TestGoBuildPassesThrough(t *testing.T) {
	s, f, log := buildEnv(t)
	runBuild(t, s, f, "go", nil, "build", "./...")
	if got := calls(t, log); got != "go build ./..." {
		t.Fatalf("calls = %q", got)
	}
}

func TestSwiftTestWithoutFilterWarnsFullSuite(t *testing.T) {
	s, f, log := buildEnv(t)
	errOut, _ := runBuild(t, s, f, "swift", nil, "test")
	if !strings.Contains(errOut, "the full Swift suite runs in the VM, not on the host") {
		t.Fatalf("missing full-suite warning: %q", errOut)
	}
	if !strings.Contains(calls(t, log), "slot run --label shim-swift-test") {
		t.Fatalf("not routed: %q", calls(t, log))
	}
	errOut, _ = runBuild(t, s, f, "swift", nil, "test", "--filter", "FooTests")
	if strings.Contains(errOut, "full Swift suite") {
		t.Fatalf("filtered run must not warn: %q", errOut)
	}
}

func TestSwiftBuildRoutesAndBypassPassesThrough(t *testing.T) {
	s, f, log := buildEnv(t)
	runBuild(t, s, f, "swift", nil, "build")
	if !strings.Contains(calls(t, log), "slot run --label shim-swift-build") {
		t.Fatalf("swift build not routed: %q", calls(t, log))
	}
	os.Remove(log)
	errOut, _ := runBuild(t, s, f, "swift", []string{BuildBypassEnv + "=1"}, "build")
	if got := calls(t, log); got != "swift build" {
		t.Fatalf("bypass calls = %q", got)
	}
	if !strings.Contains(errOut, BuildBypassEnv) {
		t.Fatalf("bypass not disclosed: %q", errOut)
	}
}
