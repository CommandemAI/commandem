package main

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
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
)

// fakeAttachClient is an in-memory stand-in for *chattransport.Client, so
// bridgeChatTransportAttach's pull/sync/submit/ack sequencing is tested
// without a real socket or process. Mission m-60289f3a / t-5158b9d9's
// design doc names this exact gap ("Swift follow-up" item 3 needs a Go CLI
// client the Go kernel itself never shipped) -- this fixture lets the new
// bridge's PROTOCOL DISCIPLINE (never Submit/Ack before Synced, ordinal
// continuity, Stop only on an explicit signal) be proven red-first against
// a fake before trusting it against the real kernel.
type fakeAttachClient struct {
	mu          sync.Mutex
	events      []chattransport.Event
	synced      bool
	syncedCalls int
	acked       uint64
	submitted   []json.RawMessage
	nextOrdinal uint64
	stopped     bool
	stopCalls   int
	eventsErr   error
	submitErr   error
}

func (f *fakeAttachClient) Events(ctx context.Context, after uint64, limit int) ([]chattransport.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.eventsErr != nil {
		return nil, f.eventsErr
	}
	var out []chattransport.Event
	for _, e := range f.events {
		if e.Sequence > after {
			out = append(out, e)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}
func (f *fakeAttachClient) Synced(ctx context.Context, barrier uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.synced = true
	f.syncedCalls++
	return nil
}
func (f *fakeAttachClient) Submit(ctx context.Context, ordinal uint64, payload json.RawMessage) (chattransport.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.synced {
		return chattransport.Receipt{}, errors.New("submit before synced: protocol violation")
	}
	if f.submitErr != nil {
		return chattransport.Receipt{}, f.submitErr
	}
	if f.nextOrdinal != 0 && ordinal != f.nextOrdinal {
		return chattransport.Receipt{}, errors.New("ordinal gap")
	}
	f.nextOrdinal = ordinal + 1
	f.submitted = append(f.submitted, append(json.RawMessage(nil), payload...))
	return chattransport.Receipt{Ordinal: ordinal}, nil
}
func (f *fakeAttachClient) Ack(ctx context.Context, offset uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.synced {
		return errors.New("ack before synced: protocol violation")
	}
	if offset < f.acked {
		return errors.New("ack went backwards")
	}
	f.acked = offset
	return nil
}
func (f *fakeAttachClient) Stop(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	f.stopCalls++
	return nil
}

func (f *fakeAttachClient) appendEvent(seq uint64, payload string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, chattransport.Event{Sequence: seq, Payload: json.RawMessage(payload)})
}

// controlLines splits recorded stdout into decoded control lines and the
// remaining (ordinary ChatEvent-shaped) lines, mirroring how a desktop
// caller would peel chat_transport_control lines off before handing the
// rest to its existing ChatEvent decoder.
func controlLines(t *testing.T, out []byte) ([]chatTransportAttachControl, []string) {
	t.Helper()
	var controls []chatTransportAttachControl
	var rest []string
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		var probe map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &probe); err == nil {
			if _, ok := probe["chat_transport_control"]; ok {
				var c chatTransportAttachControl
				if err := json.Unmarshal([]byte(line), &c); err != nil {
					t.Fatalf("malformed control line: %v", err)
				}
				controls = append(controls, c)
				continue
			}
		}
		rest = append(rest, line)
	}
	return controls, rest
}

// TestBridgeChatTransportAttachFreshSessionSyncsBeforeSubmitting proves the
// first-ever-owner path: nothing already buffered (Floor/Barrier both 0), so
// the bridge must still Synced before it is allowed to forward the user's
// first turn, and the submitted ordinal starts at 1.
func TestBridgeChatTransportAttachFreshSessionSyncsBeforeSubmitting(t *testing.T) {
	client := &fakeAttachClient{}
	info := chattransport.AttachInfo{Generation: 1, Barrier: 0, CommandHighWater: 0}
	stdin, stdinW := io.Pipe()
	var stdout bytes.Buffer
	var mu sync.Mutex
	done := make(chan error, 1)
	go func() {
		done <- bridgeChatTransportAttach(context.Background(), client, info, 0, stdin, syncedWriter{&stdout, &mu})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		ready := bytes.Contains(stdout.Bytes(), []byte(`"ready"`))
		mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("bridge never reported ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := stdinW.Write([]byte(`{"text":"hello"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		client.mu.Lock()
		n := len(client.submitted)
		client.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("submit never reached the fake client")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if client.nextOrdinal != 2 {
		t.Fatalf("expected ordinal 1 consumed (nextOrdinal=2), got %d", client.nextOrdinal)
	}
	stdinW.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("plain stdin EOF must end the bridge cleanly, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge did not exit after stdin EOF")
	}
	client.mu.Lock()
	stopped := client.stopped
	client.mu.Unlock()
	if stopped {
		t.Fatal("a plain stdin EOF (no signal) must DETACH, never Stop -- that is the whole point: the session must survive to be reattached")
	}
}

// syncedWriter guards concurrent writes from the test's assertions and the
// bridge's own writer goroutine against the same buffer.
type syncedWriter struct {
	buf *bytes.Buffer
	mu  *sync.Mutex
}

func (w syncedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

// TestBridgeChatTransportAttachReconnectResumesOrdinalAndReplaysBuffered
// proves the RECONNECT path: a nonzero CommandHighWater/Barrier/offset (as a
// real reattach would report) is honored -- ordinals continue rather than
// restarting at 1, and already-buffered events are forwarded once before the
// ready/offset control lines, which is exactly what a desktop caller needs to
// dedupe replayed events against whatever it already rendered.
func TestBridgeChatTransportAttachReconnectResumesOrdinalAndReplaysBuffered(t *testing.T) {
	client := &fakeAttachClient{}
	client.appendEvent(5, `{"event":"message","text":"buffered-before-reconnect"}`)
	info := chattransport.AttachInfo{Generation: 2, Barrier: 5, CommandHighWater: 3}
	stdin, stdinW := io.Pipe()
	var stdout bytes.Buffer
	var mu sync.Mutex
	done := make(chan error, 1)
	go func() {
		done <- bridgeChatTransportAttach(context.Background(), client, info, 4, stdin, syncedWriter{&stdout, &mu})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		text := stdout.String()
		mu.Unlock()
		if strings.Contains(text, "buffered-before-reconnect") && strings.Contains(text, `"ready"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("buffered replay + ready never arrived; stdout=%q", text)
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	_, rest := controlLines(t, stdout.Bytes())
	mu.Unlock()
	if len(rest) != 1 || !strings.Contains(rest[0], "buffered-before-reconnect") {
		t.Fatalf("expected exactly one replayed event line, got %v", rest)
	}
	if _, err := stdinW.Write([]byte(`{"text":"continue"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		client.mu.Lock()
		n := client.nextOrdinal
		client.mu.Unlock()
		if n == 5 { // CommandHighWater(3)+1=4 was submitted, so nextOrdinal advanced to 5
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected the reconnect to continue ordinals from CommandHighWater+1=4, got nextOrdinal=%d", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	stdinW.Close()
	<-done
}

// TestBridgeChatTransportAttachSignalStopsTheSession proves the OTHER half
// of the detach-vs-stop distinction: ctx cancellation (what SIGTERM becomes
// via signal.NotifyContext, Swift's existing explicit "stop this chat"
// path) must fully Stop the session, not merely detach it.
func TestBridgeChatTransportAttachSignalStopsTheSession(t *testing.T) {
	client := &fakeAttachClient{}
	info := chattransport.AttachInfo{Generation: 1, Barrier: 0, CommandHighWater: 0}
	stdin, _ := io.Pipe()
	var stdout bytes.Buffer
	var mu sync.Mutex
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- bridgeChatTransportAttach(ctx, client, info, 0, stdin, syncedWriter{&stdout, &mu}) }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		ready := bytes.Contains(stdout.Bytes(), []byte(`"ready"`))
		mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("bridge never reported ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("bridge did not exit after signal-driven cancellation")
	}
	client.mu.Lock()
	stopped, calls := client.stopped, client.stopCalls
	client.mu.Unlock()
	if !stopped || calls != 1 {
		t.Fatalf("an explicit signal must Stop exactly once, stopped=%v calls=%d", stopped, calls)
	}
}

// TestBridgeChatTransportAttachErrStoppedFromEventsEndsCleanly proves a
// session ended by ANY party (a stale caller's own Stop, DetachedTTL expiry)
// is reported as a clean finish, not a bridge failure.
func TestBridgeChatTransportAttachErrStoppedFromEventsEndsCleanly(t *testing.T) {
	client := &fakeAttachClient{eventsErr: &chattransport.ProtocolError{Code: chattransport.ErrStopped}}
	info := chattransport.AttachInfo{Generation: 1, Barrier: 0, CommandHighWater: 0}
	stdin, _ := io.Pipe()
	var stdout bytes.Buffer
	var mu sync.Mutex
	err := bridgeChatTransportAttach(context.Background(), client, info, 0, stdin, syncedWriter{&stdout, &mu})
	if err != nil {
		t.Fatalf("a terminal ErrStopped from Events must be a clean finish, got %v", err)
	}
}

func TestReadChatTransportAttachDescriptor(t *testing.T) {
	dir := t.TempDir()
	if _, err := readChatTransportAttachDescriptor(dir); err == nil {
		t.Fatal("expected an error for a missing descriptor.json")
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, chatTransportDescriptorName), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("not json")
	if _, err := readChatTransportAttachDescriptor(dir); err == nil {
		t.Fatal("expected an error for malformed JSON")
	}
	write(`{"protocol_version":1,"transport":"stdio","descriptor":{}}`)
	if _, err := readChatTransportAttachDescriptor(dir); err == nil {
		t.Fatal("expected an error for the wrong transport")
	}
	write(`{"protocol_version":999,"transport":"unix-v1","descriptor":{}}`)
	if _, err := readChatTransportAttachDescriptor(dir); err == nil {
		t.Fatal("expected an error for a future/unknown protocol_version")
	}
	write(`{"protocol_version":1,"transport":"unix-v1","descriptor":{"socket_path":"/tmp/x.sock"}}`)
	descriptor, err := readChatTransportAttachDescriptor(dir)
	if err != nil {
		t.Fatalf("expected a valid descriptor to parse, got %v", err)
	}
	if descriptor.SocketPath != "/tmp/x.sock" {
		t.Fatalf("descriptor fields did not round-trip: %+v", descriptor)
	}
}

// TestAwaitChatTransportAttachDescriptorRetriesUntilPublished proves the
// fresh-spawn race this exists for: the desktop launches a host and its
// first attacher back-to-back with no synchronous wait of its own, so the
// attacher must retry until the host finishes publishing descriptor.json
// rather than erroring on the very first, likely-too-early, read.
//
// The late publish below writes via a tmp-file + rename, mirroring how
// publishChatTransportDescriptorWithControl actually makes descriptor.json
// visible (write-to-temp, fsync, close, then one atomic directory-entry
// operation). A plain os.WriteFile to the final path was tried here first
// and is NOT equivalent: open+truncate+write is two-plus syscalls, so a
// concurrent poller that opens the path between the truncate and the write
// completing observes a torn (empty/partial) file -- confirmed by a
// standalone repro (os.WriteFile raced against a concurrent reader tore
// ~10% of 2000 iterations; the same repro against a tmp+rename publish
// never tore in 2000 iterations) and by this test itself flaking 3/200 on
// an unmodified tree with "chat transport descriptor is not valid JSON:
// unexpected end of JSON input" -- the exact torn-read signature, not a
// real product bug: awaitChatTransportAttachDescriptor correctly keeps
// retrying on os.ErrNotExist (the file doesn't exist yet) and correctly
// stops retrying on a JSON parse error (a stable corrupt descriptor must
// stay a terminal error, not something the attacher waits out) -- it was
// this test's unrealistic non-atomic publish producing a transient state
// the real host never produces.
func TestAwaitChatTransportAttachDescriptorRetriesUntilPublished(t *testing.T) {
	dir := t.TempDir()
	done := make(chan error, 1)
	go func() {
		_, err := awaitChatTransportAttachDescriptor(context.Background(), dir)
		done <- err
	}()
	time.Sleep(80 * time.Millisecond) // give it a couple of failed polls first
	body := `{"protocol_version":1,"transport":"unix-v1","descriptor":{"socket_path":"/tmp/x.sock"}}`
	finalPath := filepath.Join(dir, chatTransportDescriptorName)
	tmp, err := os.CreateTemp(dir, ".descriptor-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.Write([]byte(body)); err != nil {
		tmp.Close()
		t.Fatal(err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp.Name(), finalPath); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected the retry to pick up the late-published descriptor, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("await never noticed the published descriptor")
	}
}

func TestAwaitChatTransportAttachDescriptorGivesUpAfterDeadline(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := awaitChatTransportAttachDescriptor(ctx, dir); err == nil {
		t.Fatal("expected an error when the descriptor never appears and the context expires")
	}
}
