package chattransport

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestReadFrameRejectsAmbiguousOrUnboundedInput(t *testing.T) {
	for name, input := range map[string]string{
		"second-object":    "{\"version\":1,\"kind\":\"ping\"} {\"version\":1,\"kind\":\"stop\"}\n",
		"trailing-garbage": "{\"version\":1,\"kind\":\"ping\"} trailing\n",
		"unknown-field":    "{\"version\":1,\"kind\":\"ping\",\"extra\":true}\n",
		"wrong-version":    "{\"version\":2,\"kind\":\"ping\"}\n",
		"invalid-utf8":     "{\"version\":1,\"kind\":\"\xff\"}\n",
		"too-large":        "{\"version\":1,\"kind\":\"" + strings.Repeat("x", 100) + "\"}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readFrame(bufio.NewReaderSize(strings.NewReader(input), 8), 100)
			expectProblem(t, err, ErrFrame)
		})
	}
}

func TestReadFrameRequiresNewlineAndReadsExactlyOneFrame(t *testing.T) {
	_, err := readFrame(bufio.NewReader(strings.NewReader("{\"version\":1,\"kind\":\"ping\"}")), 200)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("unterminated frame error %v, want unexpected EOF", err)
	}
	reader := bufio.NewReader(strings.NewReader("{\"version\":1,\"kind\":\"ping\"}\n{\"version\":1,\"kind\":\"stop\"}\n"))
	first, err := readFrame(reader, 200)
	if err != nil || first.Kind != "ping" {
		t.Fatalf("first frame kind=%q err=%v", first.Kind, err)
	}
	second, err := readFrame(reader, 200)
	if err != nil || second.Kind != "stop" {
		t.Fatalf("second frame kind=%q err=%v", second.Kind, err)
	}
}

type shortFrameWriter struct{ bytes.Buffer }

func (w *shortFrameWriter) Write(data []byte) (int, error) {
	if len(data) > 3 {
		data = data[:3]
	}
	return w.Buffer.Write(data)
}

type stalledFrameWriter struct{}

func (stalledFrameWriter) Write([]byte) (int, error) { return 0, nil }

func TestWriteFrameHandlesPartialWritesAndRejectsNoProgress(t *testing.T) {
	writer := &shortFrameWriter{}
	if err := writeFrame(writer, frame{Kind: "ping"}, 200); err != nil {
		t.Fatal(err)
	}
	value, err := readFrame(bufio.NewReader(&writer.Buffer), 200)
	if err != nil || value.Kind != "ping" {
		t.Fatalf("partial writes corrupted actual frame: kind=%q err=%v", value.Kind, err)
	}
	if err := writeFrame(stalledFrameWriter{}, frame{Kind: "ping"}, 200); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("no-progress error %v", err)
	}
	if err := writeFrame(io.Discard, frame{Kind: "ping"}, 2); err == nil {
		t.Fatal("oversized output frame accepted")
	}
}

func TestInvalidCapacityConfigurationIsRejected(t *testing.T) {
	for name, limits := range map[string]Limits{
		"negative-events":           {JournalEvents: -1},
		"unbounded-clients":         {MaxClients: 65},
		"frame-cannot-hold-command": {FrameBytes: 4096, CommandBytes: 1},
		"event-larger-than-journal": {EventBytes: 1025, JournalBytes: 1024},
	} {
		t.Run(name, func(t *testing.T) { _, err := limits.normalized(); expectProblem(t, err, ErrCapacity) })
	}
}

func TestPartialPostAttachFrameUsesCompletionDeadlineInsteadOfIdleTTL(t *testing.T) {
	f := newTransportFixture(t, Limits{RequestTimeout: 200 * time.Millisecond, DetachedTTL: 5 * time.Second}, idleSession)
	a, initial := f.attached()
	f.synced(a, initial)
	// Serialize against client keepalive while this owned socket intentionally
	// sends one partial frame. The server must bound completion after byte1;
	// the separate idle TTL is longer than awaitStatus's finite 3s deadline.
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := io.WriteString(a.conn, "{"); err != nil {
		t.Fatal(err)
	}
	status := awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "server expired actual partial-frame completion")
	if status.Terminal || status.Generation != initial.Generation || f.calls() != 1 {
		t.Fatal("partial transport frame ended the held session rather than detaching its lease")
	}
}
