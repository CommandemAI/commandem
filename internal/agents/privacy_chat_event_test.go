package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
)

// These observations use only the pre-treatment Go API. The optional privacy
// payload is inspected through JSON so the same tests compile on the baseline.
type privacyChatInput struct{ reads atomic.Int32 }

func (r *privacyChatInput) Read([]byte) (int, error) { r.reads.Add(1); return 0, io.EOF }

func privacyChatFixture(t *testing.T, policy string) (ChatOpts, string, string, string) {
	t.Helper()
	root := t.TempDir()
	project, state, receipts, bin, profile := filepath.Join(root, "project"), filepath.Join(root, "state"), filepath.Join(root, "receipts"), filepath.Join(root, "bin"), filepath.Join(root, "profile")
	for _, path := range []string{project, state, receipts, bin, profile} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal("INVALID fixture: private directory creation failed")
		}
	}
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte("name = \"privacy-chat-fixture\"\n[privacy]\n"+policy), 0600); err != nil {
		t.Fatal("INVALID fixture: manifest write failed")
	}
	marker := filepath.Join(root, "provider-started")
	provider := filepath.Join(bin, "claude")
	// Shell builtins only. The same pinned fake is calibrated by the healthy
	// startup and ordinary-provider-error opposites; no vendor CLI is resolved.
	script := `#!/bin/sh
printf 'started\n' > "$COMMANDEM_TEST_PRIVACY_CHAT_MARKER"
while IFS= read -r line; do :; done
if [ "$COMMANDEM_TEST_PRIVACY_CHAT_FAILURE" = "1" ]; then
  printf '%s\n' 'ORDINARY_PROVIDER_FAILURE_FIXTURE' >&2
  exit 1
fi
printf '%s\n' '{"type":"result","subtype":"success","is_error":false}'
`
	if err := os.WriteFile(provider, []byte(script), 0700); err != nil {
		t.Fatal("INVALID fixture: fake provider write failed")
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", receipts)
	t.Setenv("COMMANDEM_CLAUDE_BIN", provider)
	t.Setenv("CLAUDE_CONFIG_DIR", profile)
	t.Setenv("COMMANDEM_TEST_PRIVACY_CHAT_MARKER", marker)
	t.Setenv("COMMANDEM_TEST_PRIVACY_CHAT_FAILURE", "")
	t.Setenv("PATH", bin)
	// Drain the async approval-lifecycle writer (recordApproval ->
	// interactionevents' process-wide defaultApprovalQueue) before this
	// fixture's own temp HOME/COMMANDEM_HOME is torn down -- the same race
	// TestPermGateRegistryAndSocketDecision hit. This fixture is shared
	// (directly or via runtimeOverrideFixture/runtimeRPCFixture) by test
	// files that DO exercise recordApproval through runCodexApprovalTurn /
	// runACPApprovalTurn (privacy_override_rpc_test.go), so the cleanup
	// belongs at this common root rather than duplicated per caller.
	t.Cleanup(interactionevents.FlushApprovalJournal)
	return ChatOpts{Project: "privacy-chat-fixture", WorkingDir: project, AgentHome: profile, Account: "default", Mode: "plan", PrivacyMode: "standard", NoSeed: true}, root, marker, receipts
}

func privacyChatWire(t *testing.T, data []byte) []map[string]json.RawMessage {
	t.Helper()
	var events []map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var event map[string]json.RawMessage
		err := decoder.Decode(&event)
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatal("INVALID event observation: stdout must remain JSON events")
		}
		events = append(events, event)
	}
}

func privacyChatString(t *testing.T, event map[string]json.RawMessage, key string) string {
	t.Helper()
	var value string
	if raw, ok := event[key]; ok {
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Errorf("event field %s must be a string", key)
		}
	}
	return value
}

func privacyChatIssue(t *testing.T, event map[string]json.RawMessage, kind, phase string, auditFailed bool) {
	t.Helper()
	raw, ok := event["privacy"]
	if !ok || bytes.Equal(raw, []byte("null")) {
		t.Error("PRIVACY_WIRE_MISSING: the actual privacy failure must carry a closed categorical payload")
		return
	}
	var issue map[string]json.RawMessage
	if err := json.Unmarshal(raw, &issue); err != nil {
		t.Error("privacy payload must be an object")
		return
	}
	// kind, phase and audit_failed are the frozen core. Everything else is
	// additive and content-free: closed vocabulary values, never text.
	for k := range issue {
		switch k {
		case "kind", "phase", "audit_failed":
		case "occurrence_id", "ackable", "categories":
		case "rule_id", "rule_source", "authorship", "cause":
		default:
			t.Errorf("privacy payload carries an unlisted key %q", k)
		}
	}
	for _, core := range []string{"kind", "phase", "audit_failed"} {
		if _, ok := issue[core]; !ok {
			t.Errorf("privacy payload lost its core key %q", core)
		}
	}
	if privacyChatString(t, issue, "kind") != kind || privacyChatString(t, issue, "phase") != phase {
		t.Error("privacy payload must retain the exact categorical decision and phase")
	}
	var reportedAudit bool
	if raw, ok := issue["audit_failed"]; !ok || json.Unmarshal(raw, &reportedAudit) != nil || reportedAudit != auditFailed {
		t.Error("privacy payload must report the actual audit health as a boolean")
	}
}

func TestPrivacyChatStartupFailureEmitsSafeCategoricalErrorBeforeProvider(t *testing.T) {
	for _, tc := range []struct {
		name, policy, kind string
		decision           privacy.DecisionName
		auditFailed        bool
		refused            bool
	}{
		{name: "block", policy: "classification = \"restricted\"\n", kind: "blocked", decision: privacy.DecisionBlock, refused: true},
		{name: "review", policy: "categories = [\"customer_data\"]\n", kind: "review_required", decision: privacy.DecisionRequireAck, refused: true},
		{name: "malformed_policy", policy: "classification = \"invalid-fixture-classification\"\n", kind: "check_failed"},
		{name: "blocked_receipt_failure", policy: "classification = \"restricted\"\n", kind: "blocked", decision: privacy.DecisionBlock, auditFailed: true, refused: true},
		{name: "allow_receipt_failure", policy: "classification = \"internal\"\n", kind: "check_failed", decision: privacy.DecisionAllow, auditFailed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, root, marker, receipts := privacyChatFixture(t, tc.policy)
			preview, previewErr := privacygate.Decide(privacygate.Request{Project: opts.Project, WorkingDir: opts.WorkingDir, Provider: "claude", Account: opts.Account, PrivacyMode: opts.PrivacyMode, OpaqueWorkspace: true})
			if tc.decision == "" {
				if previewErr == nil {
					t.Fatal("INVALID fixture: malformed policy must fail before a decision")
				}
			} else if previewErr != nil || preview.Decision.Decision != tc.decision {
				t.Fatal("INVALID fixture: intended startup decision was not delivered")
			}
			if tc.auditFailed {
				if err := os.Mkdir(filepath.Join(receipts, "privacy_receipts.jsonl"), 0700); err != nil {
					t.Fatal("INVALID fixture: audit failure directory creation failed")
				}
			}
			input := &privacyChatInput{}
			var output bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := Chat(ctx, opts, input, &output)
			if ctx.Err() != nil {
				t.Fatal("INVALID fixture: startup did not return naturally")
			}
			if err == nil || privacygate.IsRefusal(err) != tc.refused {
				t.Error("startup must preserve refusal versus operational failure and never authorize this request")
			}
			if input.reads.Load() != 0 {
				t.Error("startup privacy failure must not read the first input")
			}
			if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
				t.Error("startup privacy failure must not launch the fake provider")
			}
			events := privacyChatWire(t, output.Bytes())
			if len(events) != 1 {
				t.Error("STARTUP_PRIVACY_EVENT_MISSING: exactly one error event is required without hello or ready")
				return
			}
			if privacyChatString(t, events[0], "event") != "error" || privacyChatString(t, events[0], "message") == "" {
				t.Error("startup privacy failure must retain the legacy error event and safe explanation")
			}
			if strings.Contains(output.String(), root) || strings.Contains(output.String(), "invalid-fixture-classification") {
				t.Error("privacy event must not reflect raw policy or filesystem error context")
			}
			privacyChatIssue(t, events[0], tc.kind, "startup", tc.auditFailed)
		})
	}
}

func TestPrivacyChatHealthyAndOrdinaryProviderFailureAreNotPrivacyFailures(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "healthy"
		if fail {
			name = "ordinary_provider_error"
		}
		t.Run(name, func(t *testing.T) {
			opts, _, marker, _ := privacyChatFixture(t, "classification = \"internal\"\n")
			if fail {
				t.Setenv("COMMANDEM_TEST_PRIVACY_CHAT_FAILURE", "1")
			}
			input := &privacyChatInput{}
			var output bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := Chat(ctx, opts, input, &output)
			if ctx.Err() != nil {
				t.Fatal("INVALID fixture: fake provider did not return naturally")
			}
			if (err != nil) != fail {
				t.Error("fake provider outcome did not retain its ordinary disposition")
			}
			if _, statErr := os.Stat(marker); statErr != nil || input.reads.Load() == 0 {
				t.Fatal("INVALID fixture: healthy gate must actually deliver provider startup and input EOF")
			}
			var hello, ready, ordinaryErrors int
			for _, event := range privacyChatWire(t, output.Bytes()) {
				if _, exists := event["privacy"]; exists {
					t.Error("ordinary provider/lifecycle events must not acquire a privacy classification")
				}
				switch privacyChatString(t, event, "event") {
				case "hello":
					hello++
				case "ready":
					ready++
				case "error":
					ordinaryErrors++
				}
			}
			if hello != 1 || ready != 1 || (ordinaryErrors > 0) != fail {
				t.Error("healthy/ordinary-error opposite must retain real hello, ready and terminal behavior")
			}
		})
	}
}

func TestPrivacyChatClassifierPreservesTurnAndIdentifiedFailureDisposition(t *testing.T) {
	for _, identified := range []bool{false, true} {
		name, disposition, phase := "ordinary", "error", "turn"
		if identified {
			name, disposition, phase = "identified", "steer_failed", "steer"
		}
		t.Run(name, func(t *testing.T) {
			opts, root, _, _ := privacyChatFixture(t, "classification = \"internal\"\n")
			credential := "AKIA" + strings.Repeat("7", 16)
			turn := userTurn{Text: "token=" + credential}
			if identified {
				turn.ID = "privacy-message-fixture"
			}
			encoded, err := json.Marshal(turn)
			if err != nil {
				t.Fatal("INVALID fixture: input encoding failed")
			}
			var output bytes.Buffer
			emitter := json.NewEncoder(&output)
			turns := make(chan []byte, 2)
			var pending atomic.Int32
			classifyInput(t.Context(), bytes.NewReader(append(encoded, '\n')), nil, func(event ChatEvent) {
				if err := emitter.Encode(event); err != nil {
					t.Error("INVALID fixture: event encoding failed")
				}
			}, &pending, turns, nil, opts, make(chan struct{}), io.Discard, &sync.Mutex{}, nil, nil, &reseedHolder{}, nil, nil, nil)
			for range turns {
				t.Error("privacy-refused turn must not be queued for provider delivery")
			}
			events := privacyChatWire(t, output.Bytes())
			if len(events) != 1 {
				t.Error("privacy failure must emit exactly its existing error disposition")
				return
			}
			if privacyChatString(t, events[0], "event") != disposition || privacyChatString(t, events[0], "user_message_id") != turn.ID {
				t.Error("privacy metadata must preserve existing event and message identity")
			}
			if strings.Contains(output.String(), credential) || strings.Contains(output.String(), root) {
				t.Error("privacy event must not reflect prompt or filesystem context")
			}
			privacyChatIssue(t, events[0], "blocked", phase, false)
		})
	}
}

func TestPrivacyChatAgentProxyRefusalUsesTurnMetadataBeforeCommandCreation(t *testing.T) {
	opts, root, _, _ := privacyChatFixture(t, "classification = \"internal\"\n")
	credential := "AKIA" + strings.Repeat("8", 16)
	input, err := json.Marshal(userTurn{Text: "token=" + credential})
	if err != nil {
		t.Fatal("INVALID fixture: input encoding failed")
	}
	agent := &fakeAgent{}
	var output bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := ChatViaAgent(ctx, agent, opts, bytes.NewReader(append(input, '\n')), &output); err != nil || ctx.Err() != nil {
		t.Fatal("INVALID fixture: resume-per-turn proxy did not finish naturally")
	}
	if agent.commands != 0 {
		t.Error("refused adapter turn must not create a provider command")
	}
	var failures []map[string]json.RawMessage
	for _, event := range privacyChatWire(t, output.Bytes()) {
		if privacyChatString(t, event, "event") == "error" {
			failures = append(failures, event)
		}
	}
	if len(failures) != 1 {
		t.Error("adapter privacy failure must emit exactly one legacy error event")
		return
	}
	if strings.Contains(output.String(), credential) || strings.Contains(output.String(), root) {
		t.Error("adapter privacy event must not reflect prompt or filesystem context")
	}
	privacyChatIssue(t, failures[0], "blocked", "turn", false)
}

// This uses the existing native RPC fake before adding privacy metadata to
// codexSteerResult. A refused correction must never reach turn/steer, while the
// healthy opposite must actually deliver that RPC and retain its acknowledgement.
func TestPrivacyChatNativeCodexSteeringMetadataPreservesDisposition(t *testing.T) {
	for _, scenario := range []string{"privacy", "accept"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range []string{"support", "receipts", "codex"} {
				if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
					t.Fatal("INVALID fixture: private native directory creation failed")
				}
			}
			t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
			t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", filepath.Join(root, "receipts"))
			t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
			events, trace := runCodexSteeringProxy(t, scenario)
			var held, accepted, results, baseline, override int
			var refused map[string]json.RawMessage
			for _, event := range events {
				encoded, err := json.Marshal(event)
				if err != nil {
					t.Fatal("INVALID fixture: native event encoding failed")
				}
				wire := privacyChatWire(t, encoded)[0]
				if event.Event == "steer_failed" {
					held++
					refused = wire
					if event.UserMessageID != "correction" || event.Message == "" {
						t.Error("held correction must retain its identity and safe explanation")
					}
				} else if _, exists := wire["privacy"]; exists {
					t.Error("native lifecycle and accepted events must not acquire privacy metadata")
				}
				switch event.Event {
				case "accepted_mid_turn":
					accepted++
					if event.UserMessageID != "correction" {
						t.Error("accepted correction identity changed")
					}
				case "result":
					results++
				case "message":
					if event.Text == "BASELINE" {
						baseline++
					}
					if event.Text == "OVERRIDE" {
						override++
					}
				}
				if strings.Contains(string(encoded), "AKIA"+strings.Repeat("7", 16)) || strings.Contains(string(encoded), root) {
					t.Error("native privacy wire must not reflect prompt or filesystem context")
				}
			}
			starts := strings.Count(trace, `"Method":"turn/start"`)
			steers := strings.Count(trace, `"Method":"turn/steer"`)
			if scenario == "privacy" {
				if held != 1 || accepted != 0 || starts != 1 || steers != 0 || results != 1 || baseline != 1 || override != 0 || strings.Contains(trace, "AKIA") {
					t.Fatal("INVALID fixture: refused native correction leaked, was sent, or altered the active turn")
				}
				privacyChatIssue(t, refused, "blocked", "steer", false)
			} else if held != 0 || accepted != 1 || starts != 1 || steers != 1 || results != 1 || baseline != 0 || override != 1 {
				t.Fatal("INVALID fixture: native healthy opposite did not deliver and acknowledge exactly one correction")
			}
		})
	}
}

type privacyChatFailingWriter struct{ calls int }

func (w *privacyChatFailingWriter) Write([]byte) (int, error) {
	w.calls++
	return 0, errors.New("synthetic privacy event write failure")
}

// Observe the future emission marker through an interface so these controls
// compile on the pre-marker baseline. Error classification alone cannot prove
// the safe event was written to the caller's output.
func TestPrivacyChatStartupEmissionMarkerRequiresSuccessfulWrite(t *testing.T) {
	for _, succeeds := range []bool{true, false} {
		name := "write_failed"
		if succeeds {
			name = "written"
		}
		t.Run(name, func(t *testing.T) {
			opts, _, marker, _ := privacyChatFixture(t, "classification = \"restricted\"\n")
			var output bytes.Buffer
			failed := &privacyChatFailingWriter{}
			var writer io.Writer = failed
			if succeeds {
				writer = &output
			}
			input := &privacyChatInput{}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := Chat(ctx, opts, input, writer)
			if ctx.Err() != nil || err == nil || !privacygate.IsRefusal(err) || input.reads.Load() != 0 {
				t.Fatal("INVALID fixture: actual startup refusal or original error identity was lost")
			}
			if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
				t.Fatal("INVALID fixture: provider started during startup refusal")
			}
			var emitted interface{ PrivacyChatEventEmitted() bool }
			marked := errors.As(err, &emitted) && emitted.PrivacyChatEventEmitted()
			if succeeds {
				events := privacyChatWire(t, output.Bytes())
				if len(events) != 1 || privacyChatString(t, events[0], "event") != "error" {
					t.Fatal("INVALID fixture: successful output did not receive exactly one actual startup event")
				}
				privacyChatIssue(t, events[0], "blocked", "startup", false)
				if !marked {
					t.Error("PRIVACY_EMISSION_MARKER_MISSING: successfully written startup event must be distinguishable at the outer boundary")
				}
			} else {
				if failed.calls != 1 {
					t.Error("INVALID fixture: failing writer was not called exactly once")
				}
				if marked {
					t.Error("FAILED_PRIVACY_WRITE_MARKED_EMITTED: error provenance alone must never suppress outer fallback")
				}
			}
		})
	}
}
