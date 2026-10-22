//go:build darwin || linux

package agents

import (
	"bytes"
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
)

type runtimePrivacyPipe struct {
	bytes.Buffer
	writes int
	check  func([]byte)
}

func (p *runtimePrivacyPipe) Write(b []byte) (int, error) {
	p.writes++
	if p.check != nil {
		p.check(b)
	}
	return p.Buffer.Write(b)
}
func (*runtimePrivacyPipe) Close() error                     { return nil }
func (*runtimePrivacyPipe) SetWriteDeadline(time.Time) error { return nil }

func runtimeQueued(t *testing.T, origin, id, text string) []byte {
	t.Helper()
	input, err := claudeUserMessage(text, nil)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(map[string]any{"commandem_input": json.RawMessage(input), "commandem_id": id, "commandem_privacy": map[string]string{"origin": origin, "message_id": id}})
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func runtimeDispatch(t *testing.T, opts ChatOpts, batch [][]byte, pipe *runtimePrivacyPipe) []ChatEvent {
	t.Helper()
	q := make(chan []byte, len(batch))
	for _, wire := range batch {
		q <- wire
	}
	close(q)
	var pending atomic.Int32
	pending.Store(int32(len(batch)))
	var sent atomic.Bool
	var mu sync.Mutex
	var events []ChatEvent
	sendTurns(t.Context(), pipe, q, func(e ChatEvent) { events = append(events, e) }, &sent, &pending, &mu, make(chan struct{}), opts)
	if pipe.writes == 0 && (sent.Load() || pending.Load() != 0) {
		t.Error("refused batch must settle its pending count without a sent marker")
	}
	return events
}

func TestPrivacyOverrideRuntimeDispatchBatchAndReplay(t *testing.T) {
	for _, scenario := range []string{"two_owners", "mixed_automatic", "mixed_steer_missing_owner", "reconnect_same_grant", "mid_queue_policy_change"} {
		t.Run(scenario, func(t *testing.T) {
			opts, audit := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
			var notices, stderr bytes.Buffer
			opts.privacyOverrideStderr = &stderr
			opts, _ = preparePrivacyOverrideOutput(opts, &notices)
			batch := [][]byte{runtimeQueued(t, "owner", "owner-one", "one synthetic request"), runtimeQueued(t, "owner", "owner-two", "second synthetic request")}
			allow := true
			switch scenario {
			case "mixed_automatic":
				batch = append(batch, runtimeQueued(t, "automatic", "auto-three", "automatic continuation"))
				allow = false
			case "mixed_steer_missing_owner":
				batch = append(batch, runtimeQueued(t, "", "steer-three", "correction"))
				allow = false
			case "reconnect_same_grant":
				opts = privacyAutomaticOpts(opts, "startup") // retained object, no capture or preference read
			case "mid_queue_policy_change":
				if err := os.WriteFile(filepath.Join(opts.WorkingDir, "commandem.toml"), []byte("name = \"privacy-chat-fixture\"\n[privacy]\nclassification = \"restricted\"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				allow = false
			}
			pipe := &runtimePrivacyPipe{check: func(wire []byte) {
				if bytes.Contains(wire, []byte("commandem_")) {
					t.Error("local origin metadata escaped to the provider")
				}
				record, err := os.ReadFile(audit)
				if err != nil || bytes.Count(record, []byte("\n")) != 1 {
					t.Error("actual write requires exactly one prior durable batch authorization")
				}
				events := privacyChatWire(t, notices.Bytes())
				if len(events) != 1 || events[0]["privacy_override"] == nil || stderr.Len() == 0 {
					t.Error("actual write requires checked stderr and NDJSON disclosure")
				}
			}}
			events := runtimeDispatch(t, opts, batch, pipe)
			if (pipe.writes == 1) != allow {
				t.Errorf("DISPATCH_ADMISSION: scenario=%s actual writes=%d", scenario, pipe.writes)
			}
			if allow {
				if !strings.Contains(pipe.String(), "one synthetic request") || !strings.Contains(pipe.String(), "second synthetic request") {
					t.Error("batch changed actual admitted text")
				}
			} else {
				if notices.Len() != 0 || stderr.Len() != 0 {
					t.Error("refused combined text must not emit an override disclosure")
				}
				var refused int
				for _, e := range events {
					if e.Privacy != nil {
						refused++
					}
				}
				if refused != len(batch) {
					t.Errorf("refusal must retain each message identity: %d", refused)
				}
			}
		})
	}
}

func TestPrivacyOverrideRuntimeNilGrantWireExact(t *testing.T) {
	opts, _, _, _ := privacyChatFixture(t, "classification = \"internal\"\n")
	for _, identified := range []bool{false, true} {
		t.Run(map[bool]string{false: "bare", true: "identified"}[identified], func(t *testing.T) {
			first, _ := claudeUserMessage("one", nil)
			second, _ := claudeUserMessage("two", nil)
			batch := [][]byte{first, second}
			if identified {
				for i, input := range batch {
					batch[i], _ = json.Marshal(struct {
						Input json.RawMessage `json:"commandem_input"`
						ID    string          `json:"commandem_id"`
					}{input, "legacy-id"})
				}
			}
			want, _ := combineUserTurns([][]byte{first, second})
			want = append(want, '\n')
			pipe := &runtimePrivacyPipe{}
			runtimeDispatch(t, opts, batch, pipe)
			if !bytes.Equal(pipe.Bytes(), want) {
				t.Error("nil-grant provider bytes differ from unchanged fixture")
			}
		})
	}
}

type runtimePrivacyBrokenWriter struct{ short bool }

func (w runtimePrivacyBrokenWriter) Write(b []byte) (int, error) {
	if w.short {
		return len(b) - 1, nil
	}
	return 0, errors.New("private synthetic disclosure failure")
}

func TestPrivacyOverrideRuntimeCheckedDisclosureDeniesBeforeWrite(t *testing.T) {
	for _, where := range []string{"stdout_error", "stdout_short", "stderr_error", "stderr_short", "audit"} {
		t.Run(where, func(t *testing.T) {
			opts, audit := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
			var good bytes.Buffer
			var stdout, stderr io.Writer = &good, &good
			switch where {
			case "stdout_error":
				stdout = runtimePrivacyBrokenWriter{}
			case "stdout_short":
				stdout = runtimePrivacyBrokenWriter{true}
			case "stderr_error":
				stderr = runtimePrivacyBrokenWriter{}
			case "stderr_short":
				stderr = runtimePrivacyBrokenWriter{true}
			case "audit":
				if err := os.Mkdir(audit, 0700); err != nil {
					t.Fatal(err)
				}
			}
			opts.privacyOverrideStderr = stderr
			opts, _ = preparePrivacyOverrideOutput(opts, stdout)
			pipe := &runtimePrivacyPipe{}
			runtimeDispatch(t, opts, [][]byte{runtimeQueued(t, "owner", "owner", "request")}, pipe)
			if pipe.writes != 0 {
				t.Error("failed audit/disclosure must not write provider bytes")
			}
			if where != "audit" {
				data, err := os.ReadFile(audit)
				if err != nil || len(data) == 0 {
					t.Error("disclosure fixture must reach checked durable audit first")
				}
			}
		})
	}
}

// A successful legacy emitter can ignore its write error. The disclosure must
// still refuse after the output stream was damaged, even if later writes work.
type runtimePrivacyAlternatingWriter struct{ calls int }

func (w *runtimePrivacyAlternatingWriter) Write(b []byte) (int, error) {
	w.calls++
	if w.calls == 1 {
		return 1, nil
	}
	return len(b), nil
}
func TestPrivacyOverrideRuntimePoisonedStreamCannotAuthorize(t *testing.T) {
	opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
	broken := &runtimePrivacyAlternatingWriter{}
	opts.privacyOverrideStderr = io.Discard
	opts, out := preparePrivacyOverrideOutput(opts, broken)
	_ = json.NewEncoder(out).Encode(ChatEvent{Event: "hello"})
	pipe := &runtimePrivacyPipe{}
	runtimeDispatch(t, opts, [][]byte{runtimeQueued(t, "owner", "owner", "request")}, pipe)
	if pipe.writes != 0 || broken.calls != 1 {
		t.Error("poisoned NDJSON stream must not authorize a later provider write")
	}
}

func TestPrivacyOverrideRuntimeDeniedBatchPreservesSeedAndDeliveredEffects(t *testing.T) {
	opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
	var notices bytes.Buffer
	opts.privacyOverrideStderr = io.Discard
	opts, _ = preparePrivacyOverrideOutput(opts, &notices)
	holder := &reseedHolder{seed: "synthetic carried context\n"}
	tail := &convTail{}
	roadmap := newSessionRoadmapRecorder(opts.Project, "claude", opts.Account)
	opts.privacyClaudeDispatch = &privacyClaudeDispatch{reseed: holder, tail: tail, roadmap: roadmap}
	denied := runtimeQueued(t, "automatic", "denied", "refused text")
	pipe := &runtimePrivacyPipe{}
	events := runtimeDispatch(t, opts, [][]byte{denied}, pipe)
	if pipe.writes != 0 || len(events) == 0 || holder.seed != "synthetic carried context\n" || len(tail.msgs) != 0 || len(roadmap.pending) != 0 {
		t.Error("denied dispatch consumed seed or recorded delivered effects")
	}
	allowed := runtimeQueued(t, "owner", "allowed", "admitted text")
	var entry privacyQueuedClaudeInput
	if json.Unmarshal(allowed, &entry) != nil {
		t.Fatal("INVALID queue")
	}
	entry.Privacy.Text = "admitted text"
	allowed, _ = json.Marshal(entry)
	pipe = &runtimePrivacyPipe{}
	runtimeDispatch(t, opts, [][]byte{allowed}, pipe)
	if pipe.writes != 1 || holder.seed != "" || !strings.Contains(pipe.String(), "synthetic carried context") || len(tail.msgs) != 1 || len(roadmap.pending) != 1 {
		t.Error("successful dispatch did not consume seed and record exactly one result slot")
	}
	if tail.msgs[0].text != "admitted text" {
		t.Error("denied text polluted the sidecar context")
	}
	roadmap.complete("later-session", true)
	if len(roadmap.pending) != 0 {
		t.Error("denied reference mis-associated with the later result")
	}
}

func TestPrivacyOverrideRuntimeCorrectionRefusalAndResetPending(t *testing.T) {
	opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
	var out bytes.Buffer
	opts.privacyOverrideStderr = io.Discard
	opts, _ = preparePrivacyOverrideOutput(opts, &out)
	q := make(chan []byte, 2)
	q <- runtimeQueued(t, "automatic", "correction", "held correction")
	q <- runtimeQueued(t, "automatic", "correction-two", "second correction")
	close(q)
	var pending atomic.Int32
	var sent atomic.Bool
	var mu sync.Mutex
	var events []ChatEvent
	sendTurns(t.Context(), &runtimePrivacyPipe{}, q, func(e ChatEvent) { events = append(events, e) }, &sent, &pending, &mu, make(chan struct{}), opts)
	if pending.Load() < 0 {
		t.Error("reset pending count became negative on dispatch refusal")
	}
	if len(events) != 3 || events[1].Event != "steer_failed" || events[1].UserMessageID != "correction" || events[1].Privacy == nil || events[1].Privacy.Phase != "steer" {
		t.Error("dispatch refusal lost correction disposition/identity")
	}
}

type runtimeUnboundedPipe struct{ bytes.Buffer }

func (*runtimeUnboundedPipe) Close() error { return nil }

type runtimeDeadlineFailure struct{ runtimePrivacyPipe }

func (*runtimeDeadlineFailure) SetWriteDeadline(time.Time) error {
	return errors.New("synthetic unavailable deadline")
}

func TestPrivacyOverrideRuntimeUnsupportedDeadlineRefusesWithoutEffects(t *testing.T) {
	for _, where := range []string{"unsupported", "deadline_error"} {
		t.Run(where, func(t *testing.T) {
			opts, audit := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
			var notices bytes.Buffer
			opts.privacyOverrideStderr = io.Discard
			opts, _ = preparePrivacyOverrideOutput(opts, &notices)
			holder := &reseedHolder{seed: "retained"}
			opts.privacyClaudeDispatch = &privacyClaudeDispatch{reseed: holder}
			plain := &runtimeUnboundedPipe{}
			broken := &runtimeDeadlineFailure{}
			var writer io.Writer = plain
			if where == "deadline_error" {
				writer = broken
			}
			input, _ := claudeUserMessage("request", nil)
			_, err := privacyClaudeWrite(opts, []privacyQueuedOrigin{{Origin: "owner", MessageID: "owner"}}, input, writer)
			if err == nil || plain.Len() != 0 || broken.writes != 0 || notices.Len() != 0 || holder.seed != "retained" {
				t.Error("unbounded channel changed admission or delivery state")
			}
			if data, _ := os.ReadFile(audit); len(data) != 0 {
				t.Error("unsupported channel emitted an override audit")
			}
		})
	}
}

func TestPrivacyOverrideRuntimeExcludedAfterCaptureCannotLift(t *testing.T) {
	for _, excluded := range []string{"unattended", "agent", "plugin"} {
		t.Run(excluded, func(t *testing.T) {
			opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
			var output bytes.Buffer
			opts.privacyOverrideStderr = io.Discard
			opts, _ = preparePrivacyOverrideOutput(opts, &output)
			opts = privacyTurnOpts(opts, userTurn{PrivacyOrigin: "owner", PrivacyMessageID: "owner"}, "turn")
			switch excluded {
			case "unattended":
				opts.Unattended = true
			case "agent":
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			case "plugin":
				t.Setenv("COMMANDEM_PLUGIN", "1")
			}
			if err := privacyPreflight(opts, "claude", "request", true); err == nil || output.Len() != 0 {
				t.Error("excluded context borrowed captured owner authority")
			}
		})
	}
}
