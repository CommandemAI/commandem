package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
)

type consumerClientFixture struct {
	mu          sync.Mutex
	events      []chattransport.Event
	calls       []string
	history     map[uint64]chattransport.Receipt
	inputs      int
	remoteStops int
	submitErr   error
	badReceipt  bool
	blocked     chan struct{}
	closed      bool
	polled      chan uint64
}

func (c *consumerClientFixture) Events(ctx context.Context, after uint64, limit int) ([]chattransport.Event, error) {
	c.mu.Lock()
	c.calls = append(c.calls, "events")
	if c.polled != nil {
		select {
		case c.polled <- after:
		default:
		}
	}
	if c.blocked != nil {
		close(c.blocked)
		c.mu.Unlock()
		<-ctx.Done()
		c.mu.Lock()
		c.closed = true // Mirrors actual Client.call after a cancelled read.
		c.mu.Unlock()
		return nil, ctx.Err()
	}
	defer c.mu.Unlock()
	var events []chattransport.Event
	for _, event := range c.events {
		if event.Sequence > after {
			events = append(events, event)
			if len(events) == limit {
				break
			}
		}
	}
	return events, nil
}
func (c *consumerClientFixture) Synced(context.Context, uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "synced")
	return nil
}
func (c *consumerClientFixture) Ack(context.Context, uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "ack")
	return nil
}
func (c *consumerClientFixture) Submit(_ context.Context, ordinal uint64, payload json.RawMessage) (chattransport.Receipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "submit")
	if c.submitErr != nil {
		return chattransport.Receipt{}, c.submitErr
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	if prior, ok := c.history[ordinal]; ok {
		if prior.Digest != digest {
			return chattransport.Receipt{}, &chattransport.ProtocolError{Code: chattransport.ErrConflict}
		}
		prior.Duplicate = true
		return prior, nil
	}
	if c.history == nil {
		c.history = make(map[uint64]chattransport.Receipt)
	}
	receipt := chattransport.Receipt{Ordinal: ordinal, Digest: digest}
	c.history[ordinal] = receipt
	c.inputs++
	if c.badReceipt {
		receipt.Digest = strings.Repeat("f", 64)
	}
	return receipt, nil
}
func (c *consumerClientFixture) Stop(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "stop")
	if c.closed {
		return &chattransport.ProtocolError{Code: chattransport.ErrStopped}
	}
	c.remoteStops++
	return nil
}
func (c *consumerClientFixture) snapshot() ([]string, int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...), c.inputs, c.remoteStops
}

type consumerHarness struct {
	t       *testing.T
	input   *io.PipeWriter
	output  *io.PipeReader
	frames  chan map[string]any
	done    chan error
	cancel  context.CancelFunc
	client  *consumerClientFixture
	info    chattransport.AttachInfo
	readEnd chan struct{}
	joined  chan struct{}
}

func newConsumerHarness(t *testing.T, client *consumerClientFixture, info chattransport.AttachInfo, drain bool) *consumerHarness {
	t.Helper()
	parent, cancel := context.WithCancel(context.Background())
	in, input := io.Pipe()
	output, out := io.Pipe()
	ingress, err := startConsumerIngress(parent, in, out)
	if err != nil {
		t.Fatal(err)
	}
	h := &consumerHarness{t: t, input: input, output: output, frames: make(chan map[string]any, 32), done: make(chan error, 1), cancel: cancel, client: client, info: info, readEnd: make(chan struct{}), joined: make(chan struct{})}
	go func() {
		defer close(h.joined)
		err := bridgeChatTransportConsumer(parent, ingress, client, info, chattransport.Scope{}, 0, out)
		if finishErr := ingress.finish(); finishErr != nil {
			err = finishErr
		}
		h.done <- err
	}()
	if drain {
		go func() {
			defer close(h.readEnd)
			decoder := json.NewDecoder(output)
			for {
				var frame map[string]any
				if decoder.Decode(&frame) != nil {
					return
				}
				h.frames <- frame
			}
		}()
	} else {
		close(h.readEnd)
	}
	t.Cleanup(func() {
		_ = input.Close()
		cancel()
		_ = output.Close()
		<-h.readEnd
		select {
		case <-h.joined:
		case <-time.After(3 * time.Second):
			t.Error("consumer fixture worker did not join")
		}
	})
	return h
}

func consumerInfo() chattransport.AttachInfo {
	return chattransport.AttachInfo{Epoch: "owned-epoch", Generation: 3, Limits: chattransport.DefaultLimits()}
}
func (h *consumerHarness) read(kind string) map[string]any {
	h.t.Helper()
	select {
	case frame := <-h.frames:
		if frame["kind"] != kind || frame["chat_transport_consumer"] != chatTransportConsumerVersion {
			h.t.Fatalf("expected %s, got %v", kind, frame)
		}
		return frame
	case <-time.After(3 * time.Second):
		h.t.Fatalf("missing actual consumer %s frame", kind)
		return nil
	}
}
func (h *consumerHarness) send(kind string, fields map[string]any) {
	h.t.Helper()
	fields["chat_transport_consumer"], fields["kind"] = chatTransportConsumerVersion, kind
	fields["epoch"], fields["generation"] = h.info.Epoch, h.info.Generation
	encoded, err := json.Marshal(fields)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.input.Write(append(encoded, '\n')); err != nil {
		h.t.Fatal(err)
	}
}
func (h *consumerHarness) ack(batch, offset uint64) {
	h.send("ack", map[string]any{"batch_id": batch, "offset": offset, "checkpoint_digest": strings.Repeat("a", 64)})
}
func (h *consumerHarness) ready() {
	h.read("attached")
	batch := h.read("batch")
	h.ack(uint64(batch["batch_id"].(float64)), uint64(batch["to"].(float64)))
	h.read("acked")
	h.read("ready")
}
func (h *consumerHarness) wait() error {
	h.t.Helper()
	select {
	case err := <-h.done:
		return err
	case <-time.After(3 * time.Second):
		h.t.Fatal("consumer did not join within fixture bound")
		return nil
	}
}
func (h *consumerHarness) submit(disposition string, ordinal uint64, payload []byte) {
	h.t.Helper()
	prepared, err := chattransport.PrepareSubmission(h.info.Limits, h.info.Generation, ordinal, payload)
	if err != nil {
		h.t.Fatal(err)
	}
	h.send("submit", map[string]any{"request_id": "owned-request", "ordinal": ordinal, "disposition": disposition,
		"encoding": prepared.Encoding, "payload_base64": base64.StdEncoding.EncodeToString(payload), "digest": prepared.Digest})
}

// Polling is independent of command handling: these controls observe ordinary
// idle Events calls while proving local prepare and rejected identity frames do
// not cause command admission, an extra checkpoint ACK, or remote Stop.
func TestConsumerIdlePrepareAndIdentityKeepOrdinaryPolling(t *testing.T) {
	for _, arm := range []string{"prepare", "bad-identity"} {
		t.Run(arm, func(t *testing.T) {
			c := &consumerClientFixture{polled: make(chan uint64, 32)}
			h := newConsumerHarness(t, c, consumerInfo(), true)
			h.ready()
			// Initial barrier Events, then two empty idle pulls. This witnesses
			// an actual no-pending-batch state without guessed sleeps.
			for i := 0; i < 3; i++ {
				select {
				case offset := <-c.polled:
					if offset != 0 {
						t.Fatal("idle poll moved beyond committed offset")
					}
				case <-time.After(3 * time.Second):
					t.Fatal("ordinary idle polling was not delivered")
				}
			}
			if arm == "prepare" {
				h.send("prepare", map[string]any{"request_id": "idle-local", "ordinal": 1,
					"payload_base64": base64.StdEncoding.EncodeToString([]byte(`{ "type": "input" }`))})
				prepared := h.read("prepared")
				if prepared["request_id"] != "idle-local" || prepared["ordinal"] != float64(1) || prepared["encoding"] != chattransport.SubmissionEncoding {
					t.Fatal("local prepare response did not bind its request")
				}
				_ = h.input.Close()
				if err := h.wait(); err != nil {
					t.Fatalf("idle EOF detach: %v", err)
				}
			} else {
				h.info.Epoch = "wrong-epoch"
				h.send("prepare", map[string]any{"request_id": "idle-refused", "ordinal": 1,
					"payload_base64": base64.StdEncoding.EncodeToString([]byte(`{}`))})
				if frame := h.read("error"); frame["code"] != "identity" {
					t.Fatalf("wrong idle identity outcome: %v", frame)
				}
				if err := h.wait(); err == nil || !strings.Contains(err.Error(), "identity") {
					t.Fatalf("identity refusal did not fail: %v", err)
				}
			}
			calls, inputs, stops := c.snapshot()
			var stateful []string
			polls := 0
			for _, call := range calls {
				if call == "events" {
					polls++
				} else {
					stateful = append(stateful, call)
				}
			}
			if polls < 3 || !reflect.DeepEqual(stateful, []string{"synced", "ack"}) || inputs != 0 || stops != 0 {
				t.Fatalf("idle handler changed admission/checkpoint/stop state: calls=%v inputs=%d stops=%d", calls, inputs, stops)
			}
			t.Logf("CONSUMER_IDLE_FACTS arm=%s observed_idle_polls=%d command_inputs=0 additional_ack=0 remote_stops=0 initial_command_high_water=0", arm, polls)
		})
	}
}

func TestConsumerCommitBoundaryBackpressureAndPreviousAck(t *testing.T) {
	info := consumerInfo()
	info.Barrier = 2
	info.Limits.JournalEvents = 2 // Must not request an unconditional 64.
	c := &consumerClientFixture{events: []chattransport.Event{{Sequence: 1, Payload: []byte(`{"event":"hello"}`)}, {Sequence: 2, Payload: []byte(`{"event":"delta","text":"owned"}`)}}}
	h := newConsumerHarness(t, c, info, true)
	h.read("attached")
	batch := h.read("batch")
	if batch["to"] != float64(2) {
		t.Fatal("initial batch did not reach the actual barrier")
	}
	if calls, _, _ := c.snapshot(); !reflect.DeepEqual(calls, []string{"events"}) {
		t.Fatalf("stdout delivery performed implicit RPCs: %v", calls)
	}
	h.send("prepare", map[string]any{"request_id": "prepare-owned", "ordinal": 1,
		"payload_base64": base64.StdEncoding.EncodeToString([]byte("{ \"text\" : \"\u2028 owned\" }"))})
	prepared := h.read("prepared")
	if prepared["encoding"] != chattransport.SubmissionEncoding || !consumerDigestValid(prepared["digest"].(string)) {
		t.Fatal("local preparation did not return exact encoding/digest")
	}
	if calls, _, _ := c.snapshot(); !reflect.DeepEqual(calls, []string{"events"}) {
		t.Fatalf("local prepare performed remote RPCs/released backpressure: %v", calls)
	}
	c.mu.Lock()
	c.events = append(c.events, chattransport.Event{Sequence: 3, Payload: []byte(`{"event":"result"}`)})
	c.mu.Unlock()
	h.ack(1, 2)
	h.read("acked")
	h.read("ready")
	second := h.read("batch")
	if second["from"] != float64(2) || second["to"] != float64(3) {
		t.Fatal("next batch lost contiguous cursor")
	}
	before, _, _ := c.snapshot()
	if !reflect.DeepEqual(before, []string{"events", "synced", "ack", "events"}) {
		t.Fatalf("commit order changed: %v", before)
	}
	h.ack(1, 2)
	old := h.read("acked")
	if old["batch_id"] != float64(1) {
		t.Fatal("previous ACK tuple was rebound to the current batch")
	}
	if calls, _, _ := c.snapshot(); !reflect.DeepEqual(calls, before) {
		t.Fatalf("previous ACK released/pulled/pruned new batch: %v", calls)
	}
	h.ack(2, 3)
	h.read("acked")
	_ = h.input.Close()
	if err := h.wait(); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerInvalidAckAndIdentityNeverCommit(t *testing.T) {
	for _, arm := range []string{"partial", "future", "batch", "digest", "epoch", "generation", "early-submit"} {
		t.Run(arm, func(t *testing.T) {
			info := consumerInfo()
			info.Barrier = 1
			c := &consumerClientFixture{events: []chattransport.Event{{Sequence: 1, Payload: []byte(`{"event":"owned"}`)}}}
			h := newConsumerHarness(t, c, info, true)
			h.read("attached")
			h.read("batch")
			if arm == "early-submit" {
				h.submit("new", 1, []byte(`{"text":"owned"}`))
			} else {
				fields := map[string]any{"batch_id": 1, "offset": 1, "checkpoint_digest": strings.Repeat("a", 64)}
				switch arm {
				case "partial":
					fields["offset"] = 0
				case "future":
					fields["offset"] = 2
				case "batch":
					fields["batch_id"] = 2
				case "digest":
					fields["checkpoint_digest"] = "invalid"
				case "epoch":
					h.info.Epoch = "foreign-epoch"
				case "generation":
					h.info.Generation++
				}
				h.send("ack", fields)
			}
			h.read("error")
			if err := h.wait(); err == nil {
				t.Fatal("invalid consumer operation succeeded")
			}
			if calls, inputs, stops := c.snapshot(); !reflect.DeepEqual(calls, []string{"events"}) || inputs != 0 || stops != 0 {
				t.Fatalf("invalid frame performed remote operation: %v inputs=%d stops=%d", calls, inputs, stops)
			}
		})
	}
}

func TestConsumerExplicitOrdinalAndUncertainReceipts(t *testing.T) {
	for _, arm := range []string{"new-and-duplicate", "unadmitted-reconcile", "unstable-bytes", "conflict", "evicted", "bad-receipt"} {
		t.Run(arm, func(t *testing.T) {
			info, c := consumerInfo(), &consumerClientFixture{}
			if arm == "conflict" || arm == "evicted" {
				info.CommandHighWater = 1
				code := chattransport.ErrConflict
				if arm == "evicted" {
					code = chattransport.ErrCommandGap
				}
				c.submitErr = &chattransport.ProtocolError{Code: code}
			}
			c.badReceipt = arm == "bad-receipt"
			h := newConsumerHarness(t, c, info, true)
			h.ready() // Explicit empty bootstrap checkpoint; zero fabricated events.
			if arm == "new-and-duplicate" {
				h.submit("new", 1, []byte(`{"text":"owned"}`))
				first := h.read("receipt")
				h.submit("reconcile", 1, []byte(`{"text":"owned"}`))
				second := h.read("receipt")
				if first["duplicate"] != false || second["duplicate"] != true || first["digest"] != second["digest"] {
					t.Fatal("explicit ordinal receipt changed")
				}
				_ = h.input.Close()
				if err := h.wait(); err != nil {
					t.Fatal(err)
				}
				_, inputs, _ := c.snapshot()
				if inputs != 1 {
					t.Fatalf("uncertain receipt retry forwarded %d inputs, want 1", inputs)
				}
				return
			}
			payload, disposition := []byte(`{"text":"owned"}`), "new"
			if arm == "unadmitted-reconcile" || arm == "conflict" || arm == "evicted" {
				disposition = "reconcile"
			}
			if arm == "unstable-bytes" {
				payload = []byte("{\"text\":\"\u2028\"}") // Compact alone accepts; actual codec changes it.
			}
			h.submit(disposition, 1, payload)
			failure := h.read("error")
			if err := h.wait(); err == nil {
				t.Fatal("unsafe/uncertain submission succeeded")
			}
			calls, inputs, _ := c.snapshot()
			submits := 0
			for _, call := range calls {
				if call == "submit" {
					submits++
				}
			}
			if arm == "unadmitted-reconcile" || arm == "unstable-bytes" {
				if submits != 0 || inputs != 0 {
					t.Fatal("preflight failure crossed Submit boundary")
				}
			} else if submits != 1 {
				t.Fatalf("uncertain receipt was automatically retried: %v", calls)
			}
			if arm == "bad-receipt" && (inputs != 1 || failure["code"] != "receipt_unconfirmed") {
				t.Fatal("post-admission receipt mismatch falsely treated as zero admission")
			}
		})
	}
}

func TestConsumerEOFAndSignalCloseWorkersHonestly(t *testing.T) {
	for _, arm := range []string{"eof-pending", "eof-blocked-stdout", "eof-blocked-rpc", "signal-healthy", "signal-blocked-rpc", "explicit-stop"} {
		t.Run(arm, func(t *testing.T) {
			c := &consumerClientFixture{}
			if strings.HasSuffix(arm, "blocked-rpc") {
				c.blocked = make(chan struct{})
			}
			h := newConsumerHarness(t, c, consumerInfo(), arm != "eof-blocked-stdout")
			if c.blocked != nil {
				h.read("attached")
				select {
				case <-c.blocked:
				case <-time.After(3 * time.Second):
					t.Fatal("blocked RPC treatment missing")
				}
			} else if arm != "eof-blocked-stdout" {
				h.read("attached")
				h.read("batch")
			}
			if arm == "explicit-stop" {
				h.send("stop", map[string]any{})
				h.read("stopped")
			} else if strings.HasPrefix(arm, "signal") {
				h.cancel()
			} else {
				_ = h.input.Close()
			}
			err := h.wait()
			calls, _, remote := c.snapshot()
			attempts := 0
			for _, call := range calls {
				if call == "stop" {
					attempts++
				}
			}
			if strings.HasPrefix(arm, "eof") && attempts != 0 {
				t.Fatal("EOF attempted Stop instead of detaching")
			}
			if arm == "signal-blocked-rpc" {
				if err == nil || err.Error() != "chat transport consumer: stop_unconfirmed" || remote != 0 || attempts != 1 {
					t.Fatalf("closed RPC falsely confirmed remote Stop: err=%v calls=%v remote=%d", err, calls, remote)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if arm == "signal-healthy" || arm == "explicit-stop" {
				if remote != 1 {
					t.Fatalf("healthy Stop requires one actual reply, got %d", remote)
				}
			} else if remote != 0 {
				t.Fatal("EOF/broken transport stopped remote session")
			}
		})
	}
}

type consumerBlockedWriteWitness struct {
	io.WriteCloser
	once    sync.Once
	entered chan struct{}
}

func (w *consumerBlockedWriteWitness) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.entered) })
	return w.WriteCloser.Write(p)
}

// A full ingress queue must not prevent EOF detection while stdout is blocked.
// Successful writes of both complete frames plus the blocked output witness
// admit the treatment. Timeout is graded only after those facts and teardown.
func TestConsumerQueuedIngressEOFJoinsWithBlockedOutput(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, input := io.Pipe()
	output, out := io.Pipe()
	defer output.Close()
	defer input.Close()
	witness := &consumerBlockedWriteWitness{WriteCloser: out, entered: make(chan struct{})}
	ingress, err := startConsumerIngress(parent, in, witness)
	if err != nil {
		t.Fatal(err)
	}
	c := &consumerClientFixture{}
	type outcome struct{ runErr, finishErr error }
	done := make(chan outcome, 1)
	stateDone := make(chan struct{})
	go func() {
		defer close(stateDone)
		err := bridgeChatTransportConsumer(parent, ingress, c, consumerInfo(), chattransport.Scope{}, 0, witness)
		finishErr := ingress.finish()
		done <- outcome{runErr: err, finishErr: finishErr}
	}()
	select {
	case <-witness.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("CONSUMER_INGRESS_INSTRUMENT_INVALID: blocked output not entered")
	}
	line := func(kind string, fields map[string]any) []byte {
		fields["chat_transport_consumer"], fields["kind"] = chatTransportConsumerVersion, kind
		fields["epoch"], fields["generation"] = "owned-epoch", 3
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return append(b, '\n')
	}
	first := line("ack", map[string]any{"batch_id": 1, "offset": 0, "checkpoint_digest": strings.Repeat("a", 64)})
	second := line("prepare", map[string]any{"request_id": "owned-queued", "ordinal": 1, "payload_base64": "e30="})
	n1, e1 := input.Write(first)
	n2, e2 := input.Write(second)
	if n1 != len(first) || e1 != nil || n2 != len(second) || e2 != nil {
		_ = output.Close()
		_ = input.Close()
		<-done
		t.Fatalf("CONSUMER_INGRESS_INSTRUMENT_INVALID: queued bytes not delivered: %d/%d %v %d/%d %v", n1, len(first), e1, n2, len(second), e2)
	}
	// Reading frame two required the reader to finish sending frame one. The
	// main state machine is blocked in its first output Write and cannot drain it.
	queued := len(ingress.frames) == 1
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	joinedBeforeCleanup := false
	var actual outcome
	select {
	case actual = <-done:
		joinedBeforeCleanup = true
	case <-time.After(2 * time.Second):
	}
	calls, inputs, stops := c.snapshot()
	_ = output.Close() // Explicit owned teardown, never confused with treatment EOF.
	if !joinedBeforeCleanup {
		select {
		case actual = <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("CONSUMER_INGRESS_INSTRUMENT_INVALID: cleanup failed to join")
		}
	}
	select {
	case <-stateDone:
	case <-time.After(3 * time.Second):
		t.Fatal("CONSUMER_INGRESS_INSTRUMENT_INVALID: state worker did not join")
	}
	closed := func(ch <-chan struct{}) bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	readerJoined, watcherJoined := closed(ingress.done), closed(ingress.watchDone)
	finishSucceeded := actual.finishErr == nil
	if !finishSucceeded || !readerJoined || !watcherJoined {
		t.Fatalf("CONSUMER_INGRESS_INSTRUMENT_INVALID: cleanup finish=%v reader=%t watcher=%t", actual.finishErr, readerJoined, watcherJoined)
	}
	facts, _ := json.Marshal(map[string]any{"blocked_output_entered": true, "two_complete_frames_delivered": true, "queued_first_frame": queued,
		"stdin_writer_closed": true, "joined_before_output_cleanup": joinedBeforeCleanup, "rpc_calls_before_cleanup": calls, "inputs": inputs, "remote_stops": stops,
		"finish_succeeded": finishSucceeded, "reader_joined": readerJoined, "watcher_joined": watcherJoined, "state_worker_joined": true,
		"owned_workers_joined": finishSucceeded && readerJoined && watcherJoined, "rpc_scope": "bridge client interface only"})
	t.Log("CONSUMER_INGRESS_FACTS " + string(facts))
	if !queued || len(calls) != 0 || inputs != 0 || stops != 0 {
		t.Fatal("CONSUMER_INGRESS_INSTRUMENT_INVALID: treatment or zero-RPC witness changed")
	}
	if !joinedBeforeCleanup {
		t.Error("CONSUMER_INGRESS_EOF_STALLED: full queue hid actual stdin EOF behind blocked stdout")
		return
	}
	if actual.runErr != nil && actual.runErr.Error() != "chat transport consumer: ingress_capacity" {
		t.Fatalf("unexpected overflow/EOF outcome: %v", actual.runErr)
	}
}

func TestConsumerStrictFramesAndBase64(t *testing.T) {
	valid := `{"chat_transport_consumer":"checkpoint-v1","kind":"ack","epoch":"owned","generation":3,"batch_id":1,"offset":0,"checkpoint_digest":"` + strings.Repeat("a", 64) + `"}`
	for name, line := range map[string]string{
		"duplicate": strings.Replace(valid, `"kind":"ack"`, `"kind":"ack","kind":"stop"`, 1),
		"unknown":   strings.Replace(valid, `"epoch":"owned"`, `"epoch":"owned","other":1`, 1),
		"version":   strings.Replace(valid, "checkpoint-v1", "checkpoint-v2", 1),
		"null":      strings.Replace(valid, `"offset":0`, `"offset":null`, 1),
		"float":     strings.Replace(valid, `"offset":0`, `"offset":1.0`, 1),
		"overflow":  strings.Replace(valid, `"offset":0`, `"offset":18446744073709551616`, 1),
		"utf8":      strings.Replace(valid, "owned", "\xff", 1),
		"trailing":  valid + `{}`,
		"partial":   strings.TrimSuffix(valid, "}"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readConsumerFrame(bufio.NewReader(strings.NewReader(line + "\n"))); err == nil {
				t.Fatal("malformed consumer frame accepted")
			}
		})
	}
	if _, err := readConsumerFrame(bufio.NewReader(strings.NewReader(valid))); err == nil {
		t.Fatal("unterminated frame accepted")
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(`{"text":"owned"}`))
	for _, bad := range []string{encoded + "\r\n", "!" + encoded, strings.TrimRight(encoded, "=")} {
		if bad == encoded {
			continue
		}
		if _, err := consumerPayload(bad, 128); err == nil {
			t.Fatal("noncanonical base64 accepted")
		}
	}
	decoded, err := consumerPayload(encoded, len(`{"text":"owned"}`))
	if err != nil || !bytes.Equal(decoded, []byte(`{"text":"owned"}`)) {
		t.Fatalf("exact canonical base64 failed: %v", err)
	}
	if _, err := consumerPayload(encoded, 1); err == nil {
		t.Fatal("oversize payload decoded past admission limit")
	}
}

func TestConsumerOpenRejectsNestedScopeAmbiguity(t *testing.T) {
	scope := chattransport.Scope{Namespace: "fixture", Project: "fixture", Tab: "owned-tab", Provider: "fixture", Account: "fixture", Home: "fixture", Privacy: "standard"}
	encoded, err := json.Marshal(map[string]any{"chat_transport_consumer": chatTransportConsumerVersion, "kind": "open", "epoch": "owned",
		"expected_generation": 0, "offset": 0, "scope": scope})
	if err != nil {
		t.Fatal(err)
	}
	valid := string(encoded)
	for name, input := range map[string]string{
		"scope-duplicate": strings.Replace(valid, `"tab":"owned-tab"`, `"tab":"owned-tab","tab":"foreign"`, 1),
		"scope-unknown":   strings.Replace(valid, `"tab":"owned-tab"`, `"tab":"owned-tab","unknown":"foreign"`, 1),
		"scope-null":      strings.Replace(valid, `"tab":"owned-tab"`, `"tab":null`, 1),
		"scope-object":    strings.Replace(valid, `"tab":"owned-tab"`, `"tab":{"nested":"foreign"}`, 1),
		"null-generation": strings.Replace(valid, `"expected_generation":0`, `"expected_generation":null`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readConsumerFrame(bufio.NewReader(strings.NewReader(input + "\n"))); err == nil {
				t.Fatal("ambiguous Scope/open frame accepted")
			}
		})
	}
	frame, err := readConsumerFrame(bufio.NewReader(strings.NewReader(valid + "\n")))
	if err != nil || frame.Scope != scope || frame.Offset != 0 || frame.ExpectedGeneration != 0 {
		t.Fatalf("valid explicit offset-zero open failed: %+v %v", frame, err)
	}
}

func TestConsumerCapabilityRejectsNonAttachAndUnknownBeforeDispatch(t *testing.T) {
	for _, args := range [][]string{
		{"--transport-consumer=checkpoint-v1"},
		{"--transport=unix-v1", "--transport-consumer=checkpoint-v1"},
		{"--transport=unix-v1", "--transport-attach", "--transport-consumer=checkpoint-v2"},
	} {
		root := newRootCmd()
		chat, _, err := root.Find([]string{"chat"})
		if err != nil || chat.ParseFlags(args) != nil {
			t.Fatal("actual consumer flags failed parser admission")
		}
		if _, _, err := readChatTransportAttachOptions(chat); err == nil {
			t.Fatalf("invalid consumer capability reached dispatch: %v", args)
		}
	}
}

// Faults occur at actual Write calls, including after a successful kernel ACK
// interface reply. They qualify failure propagation and owned worker joins;
// the supplied digest remains a caller attestation, not filesystem proof.
type consumerFailingWriter struct {
	writer *io.PipeWriter
	kind   string
	failed bool
}

func (w *consumerFailingWriter) Write(data []byte) (int, error) {
	var frame struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(data, &frame) == nil && frame.Kind == w.kind {
		w.failed = true
		return 0, io.ErrClosedPipe
	}
	return w.writer.Write(data)
}
func (w *consumerFailingWriter) Close() error { return w.writer.Close() }

func TestConsumerStdoutFailureBeforeAckAndAfterAckReply(t *testing.T) {
	for _, arm := range []string{"batch", "acked"} {
		t.Run(arm, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			in, input := io.Pipe()
			output, out := io.Pipe()
			t.Cleanup(func() { input.Close(); output.Close() })
			writer := &consumerFailingWriter{writer: out, kind: arm}
			ingress, err := startConsumerIngress(parent, in, writer)
			if err != nil {
				t.Fatal(err)
			}
			type outcome struct{ run, finish error }
			done := make(chan outcome, 1)
			stateDone := make(chan struct{})
			c := &consumerClientFixture{}
			go func() {
				defer close(stateDone)
				run := bridgeChatTransportConsumer(parent, ingress, c, consumerInfo(), chattransport.Scope{}, 0, writer)
				finish := ingress.finish()
				done <- outcome{run, finish}
			}()
			frames := make(chan map[string]any, 8)
			readerDone := make(chan error, 1)
			go func() {
				decoder := json.NewDecoder(output)
				for {
					var frame map[string]any
					if err := decoder.Decode(&frame); err != nil {
						readerDone <- err
						return
					}
					frames <- frame
				}
			}()
			receive := func(kind string) {
				t.Helper()
				select {
				case frame := <-frames:
					if frame["kind"] != kind {
						t.Fatalf("expected %s got %v", kind, frame)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("missing writer-boundary frame")
				}
			}
			receive("attached")
			if arm == "acked" {
				receive("batch")
				frame := map[string]any{"chat_transport_consumer": chatTransportConsumerVersion, "kind": "ack", "epoch": consumerInfo().Epoch, "generation": consumerInfo().Generation, "batch_id": 1, "offset": 0, "checkpoint_digest": strings.Repeat("a", 64)}
				if err := json.NewEncoder(input).Encode(frame); err != nil {
					t.Fatal(err)
				}
			}
			var result outcome
			select {
			case result = <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("failed stdout state worker did not return")
			}
			<-stateDone
			if result.finish != nil || result.run != io.ErrClosedPipe || !writer.failed {
				t.Fatalf("writer failure not honestly joined: run=%v finish=%v delivered=%t", result.run, result.finish, writer.failed)
			}
			select {
			case err := <-readerDone:
				if err != io.EOF {
					t.Fatalf("partial output or reader failure: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("owned output reader did not join")
			}
			for _, closed := range []<-chan struct{}{ingress.done, ingress.watchDone, stateDone} {
				select {
				case <-closed:
				default:
					t.Fatal("owned worker closure missing")
				}
			}
			calls, inputs, stops := c.snapshot()
			expected := []string{"events"}
			if arm == "acked" {
				expected = append(expected, "synced", "ack")
			}
			if !reflect.DeepEqual(calls, expected) || inputs != 0 || stops != 0 || len(frames) != 0 {
				t.Fatalf("stdout failure retried/committed/dispatched/stopped: calls=%v inputs=%d stops=%d extra_frames=%d", calls, inputs, stops, len(frames))
			}
			t.Logf("CONSUMER_STDOUT_FAILURE_FACTS arm=%s write_fault_delivered=true finish_succeeded=true reader_joined=true watcher_joined=true state_joined=true inputs=0 remote_stops=0 calls=%v", arm, calls)
		})
	}
}
