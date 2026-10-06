package capbroker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

type decisionFailurePhase int

const (
	decisionFailureDial decisionFailurePhase = iota + 1
	decisionFailureWrite
	decisionFailureRead
	decisionFailureFixture
)

func decisionFailurePhaseName(phase decisionFailurePhase) string {
	switch phase {
	case decisionFailureDial:
		return "dial"
	case decisionFailureWrite:
		return "request_write"
	case decisionFailureRead:
		return "acknowledgement_read"
	case decisionFailureFixture:
		return "fixture"
	default:
		return "unknown"
	}
}

type decisionFailureEvidence struct {
	Schema   int                `json:"schema"`
	Phase    string             `json:"phase"`
	Progress RequestDiagnostics `json:"progress"`
}

const decisionFailureMarker = "capbroker_failure_progress="

// Only the existing content-free snapshot and a closed phase name enter this
// record. Existing test errors are intentionally not arguments to this helper.
func reportDecisionFailure(t *testing.T, b *Broker, phase decisionFailurePhase) {
	t.Helper()
	data, err := decisionFailureJSON(b, phase)
	if err != nil {
		t.Log("capbroker_failure_progress_encode_failed")
		return
	}
	t.Log(decisionFailureMarker + string(data))
}

func decisionFailureJSON(b *Broker, phase decisionFailurePhase) ([]byte, error) {
	return json.Marshal(decisionFailureEvidence{1, decisionFailurePhaseName(phase), b.RequestDiagnostics()})
}

func decisionBrokerForTest(t *testing.T, runID, project, dir string, supervisor int) *Broker {
	t.Helper()
	b, err := NewWithDiagnostics(runID, project, dir, nil, supervisor)
	if err != nil {
		t.Fatal(err)
	}
	// Existing deferred Close executes first. This later snapshot supplements
	// immediate transport-failure capture; it is not an active-stage or join proof.
	t.Cleanup(func() {
		if t.Failed() {
			reportDecisionFailure(t, b, decisionFailureFixture)
		}
	})
	return b
}

func TestDecisionFailurePhaseNamesAreClosed(t *testing.T) {
	for _, phase := range []decisionFailurePhase{-1, 0, 100} {
		if got := decisionFailurePhaseName(phase); got != "unknown" {
			t.Fatal("unknown phase did not use the fixed fallback")
		}
	}
}

const decisionFailureChildEnv = "COMMANDEM_TEST_DECISION_FAILURE_CAPTURE"

// Expected assertion failures exit 1 too. Never let that mask an unrelated
// child race or runtime failure when grading a controlled negative.
func decisionFailureHasUnexpectedRuntime(text string) bool {
	for _, marker := range []string{"WARNING: DATA RACE", "race detected during execution of test", "panic:", "fatal error:"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func TestDecisionFailureCaptureRejectsUnexpectedRuntime(t *testing.T) {
	healthy := "--- FAIL: TestDecisionFailureCaptureChild (1.00s)\nFAIL\n"
	if decisionFailureHasUnexpectedRuntime(healthy) {
		t.Fatal("ordinary controlled failure was rejected as a runtime failure")
	}
	for _, marker := range []string{"WARNING: DATA RACE", "race detected during execution of test", "panic:", "fatal error:"} {
		if !decisionFailureHasUnexpectedRuntime(healthy + marker) {
			t.Fatal("unexpected runtime diagnostic could masquerade as controlled failure")
		}
	}
}

// This selector runs only in the bounded child test process below. Expected
// Fatal branches genuinely fail that process, without making the parent fail.
func TestDecisionFailureCaptureChild(t *testing.T) {
	mode := os.Getenv(decisionFailureChildEnv)
	if mode == "" {
		return
	}
	t.Run("request", func(t *testing.T) {
		isolate(t)
		b := decisionBrokerForTest(t, testRunID(t, "capture-private-run"), "capture-private-project", t.TempDir(), os.Getpid())
		defer b.Close()
		if mode == "dial" {
			b.Close()
			sendBrokerDecision(t, b, "capture-private-id", "allow", "capture-private-nonce")
			t.Fatal("fixture invalid: missing socket unexpectedly acknowledged")
		}
		if mode == "write" {
			local, remote := net.Pipe()
			defer local.Close()
			_ = remote.Close()
			sendBrokerDecisionOnConnection(t, b, local, "capture-private-id", "allow", "capture-private-nonce")
			t.Fatal("fixture invalid: closed connection unexpectedly acknowledged")
		}
		if mode != "read" && mode != "healthy" && mode != "invariant" {
			t.Fatal("fixture invalid: unknown child mode")
		}
		p, err := b.publishPending([]string{"git", "push", "capture-private-argv"}, b.now())
		if err != nil {
			t.Fatal("fixture invalid: pending request unavailable")
		}
		e, ok, err := approvals.Get(p.ID)
		if err != nil || !ok {
			t.Fatal("fixture invalid: routing entry unavailable")
		}
		entered, release := make(chan struct{}), make(chan struct{})
		b.authorize = func(card Card) (*Grant, error) {
			close(entered)
			if mode == "read" {
				<-release
				return nil, errors.New("capture-private-error")
			}
			return mkGrant(card, "capture-private-factor"), nil
		}
		t.Cleanup(func() {
			close(release)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				s := b.RequestDiagnostics()
				if len(s.Requests) == 1 && s.Requests[0].Finished {
					select {
					case <-entered:
					default:
						t.Error("fixture invalid: ceremony never entered")
						return
					}
					b.mu.Lock()
					grants := len(b.grants)
					b.mu.Unlock()
					wantGrants := 1
					if mode == "read" {
						wantGrants = 0
					}
					if grants != wantGrants {
						t.Error("fixture invalid: authority count changed")
						return
					}
					data, marshalErr := decisionFailureJSON(b, decisionFailureFixture)
					if marshalErr != nil {
						t.Error("fixture invalid: privacy snapshot encoding failed")
						return
					}
					for _, private := range []string{b.token, b.sock, p.ID, e.Nonce, "capture-private-run", "capture-private-project", "capture-private-argv", "capture-private-factor", "capture-private-error"} {
						if private == "" || bytes.Contains(data, []byte(private)) {
							t.Error("fixture invalid: private value entered JSON evidence")
							return
						}
					}
					t.Log("capbroker_failure_fixture_privacy=complete")
					// Finished proves handler processing ended, not socket close.
					t.Log("capbroker_failure_fixture_cleanup=complete")
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Error("fixture invalid: handler processing did not finish")
		})
		allowed, detail := sendBrokerDecision(t, b, p.ID, "allow", e.Nonce)
		if !allowed || detail != "" {
			t.Fatal("fixture invalid: healthy decision did not acknowledge")
		}
		if mode == "invariant" {
			t.Fatal("controlled later invariant failure")
		}
	})
}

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
			cmd.Env = append(cmd.Env, decisionFailureChildEnv+"="+tc.mode, "HOME="+home, "COMMANDEM_HOME="+filepath.Join(home, "support"))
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
