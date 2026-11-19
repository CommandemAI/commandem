package capbroker

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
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
