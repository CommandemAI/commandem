//go:build !windows

package capbroker

// TestDecisionFailureCaptureSurvivesFailedTestProcess is isolated behind
// !windows because it needs real POSIX process-group semantics (negative-PID
// kill to reap a whole group, SysProcAttr.Setpgid to put the spawned witness
// in its own group) that internal/process.Signal's own Windows stub already
// documents as "not supported on Windows yet" -- this is not a workaround,
// it is the same honest limit the rest of the codebase already states.
// Reimplementing group-kill via Windows Job Objects is real, separate work
// (tracked as part of Mission 586's remaining tasks), not a build-tag
// dodge; this isolation only restores GOOS=windows vet/test-compile, which
// is this task's actual scope (docs/known-limitations.md's "four test
// packages ... deferred, not an oversight" gap).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDecisionFailureCaptureSurvivesFailedTestProcess(t *testing.T) {
	for _, tc := range []struct {
		mode, phase string
		failed      bool
	}{
		{"read", "acknowledgement_read", true},
		{"dial", "dial", true},
		{"write", "request_write", true},
		{"invariant", "fixture", true},
		{"healthy", "", false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDecisionFailureCaptureChild$", "-test.v=true", "-test.count=1")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			// The test process owns this group. On timeout, terminate its children
			// as well; never leave a process-table helper behind the failed witness.
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			cmd.WaitDelay = 2 * time.Second
			home := t.TempDir()
			for _, entry := range os.Environ() {
				key, _, _ := strings.Cut(entry, "=")
				if key != decisionFailureChildEnv && key != "HOME" && key != "COMMANDEM_HOME" {
					cmd.Env = append(cmd.Env, entry)
				}
			}
			cmd.Env = append(cmd.Env, decisionFailureChildEnv+"="+tc.mode, "HOME="+home,
				"COMMANDEM_HOME="+filepath.Join(home, "support"), "COMMANDEM_SUPPORT_DIR="+filepath.Join(home, "support"))
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil || errors.Is(err, exec.ErrWaitDelay) {
				t.Fatalf("child witness timed out or failed to reap: %s", out)
			}
			if cmd.Process == nil {
				t.Fatalf("child witness did not start: %v", err)
			}
			if killErr := syscall.Kill(-cmd.Process.Pid, 0); !errors.Is(killErr, syscall.ESRCH) {
				t.Fatalf("owned child group not empty: %v", killErr)
			}
			var exit *exec.ExitError
			if tc.failed {
				if !errors.As(err, &exit) || exit.ExitCode() != 1 {
					t.Fatalf("expected genuine failed test process, got %v: %s", err, out)
				}
			} else if err != nil {
				t.Fatalf("healthy child failed: %v: %s", err, out)
			}
			text := string(out)
			if decisionFailureHasUnexpectedRuntime(text) {
				t.Fatalf("unexpected child runtime diagnostic invalidates witness: %s", out)
			}
			status := "PASS"
			if tc.failed {
				status = "FAIL"
			}
			if strings.Count(text, "=== RUN   TestDecisionFailureCaptureChild\n") != 1 ||
				strings.Count(text, "=== RUN   TestDecisionFailureCaptureChild/request\n") != 1 ||
				strings.Count(text, "--- "+status+": TestDecisionFailureCaptureChild (") != 1 ||
				strings.Count(text, "--- "+status+": TestDecisionFailureCaptureChild/request (") != 1 ||
				strings.Contains(text, "--- SKIP:") || strings.Contains(text, "fixture invalid:") {
				t.Fatalf("wrong child execution or fixture validity: %s", out)
			}
			if tc.mode == "read" || tc.mode == "healthy" || tc.mode == "invariant" {
				if strings.Count(text, "capbroker_failure_fixture_cleanup=complete") != 1 ||
					strings.Count(text, "capbroker_failure_fixture_privacy=complete") != 1 {
					t.Fatalf("actual ceremony/processing cleanup or JSON privacy not proven: %s", out)
				}
			}
			records := decisionFailureRecords(t, out)
			if !tc.failed {
				if len(records) != 0 {
					t.Fatal("healthy opposite emitted a failure diagnostic")
				}
				t.Log("capbroker_failure_capture_witness mode=healthy exit=0 record_count=0")
				return
			}
			wantRecords := 2 // immediate failure plus later supplemental snapshot
			if tc.mode == "invariant" {
				wantRecords = 1
			}
			if len(records) != wantRecords || records[0].Phase != tc.phase || records[len(records)-1].Phase != "fixture" {
				t.Fatalf("wrong failure phases/count: %+v", records)
			}
			if tc.mode == "read" {
				p := records[0].Progress.Requests
				if len(p) != 1 || p[0].Stage != "action" || p[0].Finished || p[0].ActionMicros != 0 || p[0].StageMicros <= 0 {
					t.Fatal("timeout did not retain the real active ceremony phase")
				}
			}
			data, marshalErr := json.Marshal(records)
			if marshalErr != nil {
				t.Fatal("validated witness evidence could not be encoded")
			}
			// Retain qualified records, not raw child stdout or its socket paths.
			t.Logf("capbroker_failure_capture_witness mode=%s exit=1 records=%s", tc.mode, data)
		})
	}
}

func decisionFailureRecords(t *testing.T, out []byte) []decisionFailureEvidence {
	t.Helper()
	var records []decisionFailureEvidence
	for _, line := range strings.Split(string(out), "\n") {
		i := strings.Index(line, decisionFailureMarker)
		if i < 0 {
			continue
		}
		data := []byte(line[i+len(decisionFailureMarker):])
		for _, private := range [][]byte{[]byte("capture-private"), []byte("cap-"), []byte("cmdm-cap-"), []byte(os.TempDir())} {
			if bytes.Contains(data, private) {
				t.Fatal("private fixture metadata entered JSON evidence")
			}
		}
		var record decisionFailureEvidence
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&record); err != nil {
			t.Fatal("failure diagnostic was not strict JSON")
		}
		if err := dec.Decode(new(any)); err != io.EOF || record.Schema != 1 || record.Progress.Schema != 1 || !record.Progress.Enabled || len(record.Progress.Requests) > diagnosticLimit {
			t.Fatal("failure diagnostic schema, bound or termination changed")
		}
		records = append(records, record)
	}
	return records
}
