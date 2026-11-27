//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A probe must not leave a process behind: a helper the vendor CLI forks writes
// into the caller's HOME after the probe returned (the Muse e2e TempDir flake).
func writeStragglerCLI(t *testing.T, dir, tail string) (bin, marker string) {
	t.Helper()
	marker = filepath.Join(dir, "late-write")
	bin = filepath.Join(dir, "fakecli")
	script := "#!/bin/sh\n(sleep 1; echo late > '" + marker + "') >/dev/null 2>&1 &\n" + tail
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, marker
}

func assertNoLateWrite(t *testing.T, marker string) {
	t.Helper()
	time.Sleep(2 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a helper forked by the probe outlived it and wrote after the probe returned")
	}
}

func TestCLIProbeLeavesNoStragglerAfterNormalExit(t *testing.T) {
	bin, marker := writeStragglerCLI(t, t.TempDir(), "echo 'tool 1.2.3'\n")
	out, reason := runCLIProbe(context.Background(), cliProbeCommand{Binary: bin, Args: []string{"--version"}, Env: os.Environ()}, nil)
	if reason != "" || out == "" {
		t.Fatalf("probe: %q %q", out, reason)
	}
	assertNoLateWrite(t, marker)
}

func TestCLIProbeLeavesNoStragglerAfterCancel(t *testing.T) {
	bin, marker := writeStragglerCLI(t, t.TempDir(), "sleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	// Drive the production runner under a short deadline (runCLIProbe's own
	// 15 s timeout is the same mechanism).
	_ = execCLIProbe(ctx, cliProbeCommand{Binary: bin, Args: []string{"--version"}, Env: os.Environ()}, discardWriter{}, discardWriter{})
	assertNoLateWrite(t, marker)
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

// The group kill must happen while the leader is still an unreaped zombie: after
// the reap an empty group's id can be reused and the kill would hit an unrelated
// process group. kill(pid, 0) succeeds on a zombie and fails once it is reaped.
func TestCLIProbeKillsTheGroupBeforeReapingTheLeader(t *testing.T) {
	bin, _ := writeStragglerCLI(t, t.TempDir(), "echo 'tool 1.2.3'\n")
	var leaderAlive []bool
	orig := killProbeGroup
	killProbeGroup = func(pgid int) {
		leaderAlive = append(leaderAlive, syscall.Kill(pgid, 0) == nil)
		orig(pgid)
	}
	defer func() { killProbeGroup = orig }()
	if err := execCLIProbe(context.Background(), cliProbeCommand{Binary: bin, Args: []string{"--version"}, Env: os.Environ()}, discardWriter{}, discardWriter{}); err != nil {
		t.Fatal(err)
	}
	if len(leaderAlive) == 0 {
		t.Fatal("the group was never killed")
	}
	for i, alive := range leaderAlive {
		if !alive {
			t.Fatalf("group kill #%d ran after the leader was reaped (pid reuse hazard)", i+1)
		}
	}
}

func TestCLIProbeCancelReportsTheContextError(t *testing.T) {
	bin, _ := writeStragglerCLI(t, t.TempDir(), "sleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := execCLIProbe(ctx, cliProbeCommand{Binary: bin, Args: []string{"--version"}, Env: os.Environ()}, discardWriter{}, discardWriter{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}
