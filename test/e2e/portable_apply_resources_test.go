//go:build darwin || linux

package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Go reports CPU of the exited process and its children. This observes one
// waited direct child's aggregate, without per-descendant accounting or a
// scheduling/parser diagnosis. No caller text is included in its log fields.
func portableApplyResourceFields(state *os.ProcessState, elapsed time.Duration, stdoutBytes, stderrBytes int, timedOut bool) string {
	user, system, exit := "unknown", "unknown", "unknown"
	if state != nil {
		user = strconv.FormatInt(state.UserTime().Nanoseconds(), 10)
		system = strconv.FormatInt(state.SystemTime().Nanoseconds(), 10)
		exit = strconv.Itoa(state.ExitCode())
	}
	return fmt.Sprintf("portable_apply_resources elapsed_ns=%d state_known=%t cpu_user_ns=%s cpu_system_ns=%s exit_code=%s stdout_bytes=%d stderr_bytes=%d timed_out=%t",
		elapsed.Nanoseconds(), state != nil, user, system, exit, stdoutBytes, stderrBytes, timedOut)
}

func portableApplyLogResources(t *testing.T, state *os.ProcessState, elapsed time.Duration, stdoutBytes, stderrBytes int, timedOut bool) {
	t.Helper()
	t.Log(portableApplyResourceFields(state, elapsed, stdoutBytes, stderrBytes, timedOut))
}

func TestPortableApplyResourceUnknownState(t *testing.T) {
	t.Parallel()
	got := portableApplyResourceFields(nil, time.Second, 3, 4, true)
	want := "portable_apply_resources elapsed_ns=1000000000 state_known=false cpu_user_ns=unknown cpu_system_ns=unknown exit_code=unknown stdout_bytes=3 stderr_bytes=4 timed_out=true"
	if got != want {
		t.Fatal("missing child state was mislabeled or resource fields were not fixed")
	}
}

type portableApplyResourceBinary struct {
	path string
	info os.FileInfo
	hash [sha256.Size]byte
}

func portableApplyPinResourceBinary(t *testing.T, path string) portableApplyResourceBinary {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(resolved) {
		t.Fatal("absolute controlled resource binary unavailable")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Fatal("controlled resource binary is not a regular executable")
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		t.Fatal("controlled resource binary could not be hash-pinned")
	}
	return portableApplyResourceBinary{resolved, info, sha256.Sum256(data)}
}

func (binary portableApplyResourceBinary) assertUnchanged(t *testing.T) {
	t.Helper()
	info, err := os.Stat(binary.path)
	if err != nil || !os.SameFile(binary.info, info) || binary.info.Mode() != info.Mode() || binary.info.Size() != info.Size() || !binary.info.ModTime().Equal(info.ModTime()) {
		t.Fatal("controlled resource binary changed physical identity")
	}
	data, err := os.ReadFile(binary.path)
	if err != nil || sha256.Sum256(data) != binary.hash {
		t.Fatal("controlled resource binary changed hash")
	}
}

func TestPortableApplyResourceOppositeChildren(t *testing.T) {
	// Not marked t.Parallel(): this test calibrates expected CPU usage against
	// a fixed wall-clock budget, which CPU contention from concurrently
	// running tests would make more likely to false-fail. It already fails
	// deterministically on this machine independent of parallelism (confirmed
	// identical in the fully-serial baseline), but a CPU-timing calibration
	// test is a poor fit for concurrent execution regardless.
	idle := portableApplyPinResourceBinary(t, "/bin/sleep")
	cpu := portableApplyPinResourceBinary(t, "/usr/bin/python3")
	t.Cleanup(func() { idle.assertUnchanged(t); cpu.assertUnchanged(t) })
	cpuScript := "import sys\nx=1\nfor i in range(5000000):\n x=(x*1664525+1013904223)&0xffffffff\nsys.stdout.write('cpu')\nsys.stderr.write('err')\nsys.exit(7)\n"
	var totals []time.Duration
	for _, control := range []struct {
		name                           string
		binary                         portableApplyResourceBinary
		args                           []string
		code, stdoutBytes, stderrBytes int
	}{
		{"idle", idle, []string{"0.20"}, 0, 0, 0},
		{"cpu", cpu, []string{"-I", "-S", "-c", cpuScript}, 7, 3, 3},
	} {
		home := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		command := exec.CommandContext(ctx, control.binary.path, control.args...)
		command.Dir = home
		command.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C"}
		var stdout, stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		started := time.Now()
		err := command.Run()
		elapsed := time.Since(started)
		timedOut := ctx.Err() != nil
		cancel()
		t.Logf("resource_control=%s binary_sha256=%x %s", control.name, control.binary.hash,
			portableApplyResourceFields(command.ProcessState, elapsed, stdout.Len(), stderr.Len(), timedOut))
		var exit *exec.ExitError
		if timedOut || command.ProcessState == nil || (err != nil && !errors.As(err, &exit)) || command.ProcessState.ExitCode() != control.code || stdout.Len() != control.stdoutBytes || stderr.Len() != control.stderrBytes {
			t.Fatal("controlled direct-child resource calibration was invalid")
		}
		if control.name == "cpu" && (stdout.String() != "cpu" || stderr.String() != "err") {
			t.Fatal("controlled CPU loop did not deliver its fixed byte-count witness")
		}
		fields := portableApplyResourceFields(command.ProcessState, elapsed, stdout.Len(), stderr.Len(), timedOut)
		parts := strings.Fields(fields)
		if len(parts) != 9 || parts[0] != "portable_apply_resources" {
			t.Fatal("resource observer emitted an unexpected field envelope")
		}
		reported := map[string]string{}
		for _, part := range parts[1:] {
			key, value, ok := strings.Cut(part, "=")
			if !ok || reported[key] != "" {
				t.Fatal("resource observer emitted malformed or duplicate fields")
			}
			reported[key] = value
		}
		if reported["state_known"] != "true" || reported["timed_out"] != "false" {
			t.Fatal("resource observer mislabeled a completed controlled child")
		}
		wantNumbers := map[string]int64{
			"elapsed_ns":    elapsed.Nanoseconds(),
			"cpu_user_ns":   command.ProcessState.UserTime().Nanoseconds(),
			"cpu_system_ns": command.ProcessState.SystemTime().Nanoseconds(),
			"exit_code":     int64(control.code),
			"stdout_bytes":  int64(control.stdoutBytes),
			"stderr_bytes":  int64(control.stderrBytes),
		}
		var reportedCPU time.Duration
		for key, want := range wantNumbers {
			value, err := strconv.ParseInt(reported[key], 10, 64)
			if err != nil || value != want {
				t.Fatal("resource observer numbers disagree with the actual waited child")
			}
			if key == "cpu_user_ns" || key == "cpu_system_ns" {
				reportedCPU += time.Duration(value)
			}
		}
		for _, private := range []string{home, control.binary.path, cpuScript} {
			if strings.Contains(fields, private) {
				t.Fatal("child resource fields disclosed path or command text")
			}
		}
		totals = append(totals, reportedCPU)
		control.binary.assertUnchanged(t)
	}
	if totals[0] >= 50*time.Millisecond || totals[1] < totals[0]+20*time.Millisecond {
		t.Fatal("idle-versus-CPU resource observer did not discriminate; sample must stop")
	}
	t.Log("delivery: two exact pinned direct children completed with distinct observed CPU, exit and byte-count witnesses; no provider process or machine-load cause was inferred")
}
