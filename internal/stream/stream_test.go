package stream

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestEncoderHelloShape pins the wire shape of the first event. Every
// consumer reads `event`, `schema_version`, and `ts` -- a regression
// here is a stream-protocol break, not a refactor.
func TestEncoderHelloShape(t *testing.T) {
	var buf bytes.Buffer
	NewEncoder(&buf).Hello()
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("hello not valid JSON: %v", err)
	}
	if got["event"] != "hello" {
		t.Errorf("event = %v, want hello", got["event"])
	}
	if got["schema_version"] != float64(SchemaVersion) {
		t.Errorf("schema_version = %v, want %d",
			got["schema_version"], SchemaVersion)
	}
	if _, ok := got["ts"].(string); !ok {
		t.Errorf("ts missing or not a string: %v", got["ts"])
	}
}

// TestEncoderEventsAreNewlineDelimited pins NDJSON: each Emit
// produces exactly one line (one '\n', no embedded newlines in the
// JSON itself). A consumer that splits on '\n' must see one event per
// line.
func TestEncoderEventsAreNewlineDelimited(t *testing.T) {
	var buf bytes.Buffer
	e := NewEncoder(&buf)
	e.Hello()
	e.AttentionEnter("foo")
	e.AttentionLeave("bar")
	e.Error("x")
	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("want 4 events; got %d (raw=%q)", len(lines), out)
	}
	for i, ln := range lines {
		var any map[string]any
		if err := json.Unmarshal([]byte(ln), &any); err != nil {
			t.Errorf("line %d not JSON: %v (%q)", i, err, ln)
		}
	}
}

// TestEncoderEmitOnceWriteErrorStopsFuture verifies the documented
// no-op-after-error behavior: a single write error captures into
// Err() and subsequent Emits do nothing.
func TestEncoderStopsAfterWriteError(t *testing.T) {
	w := &errWriter{}
	e := NewEncoder(w)
	e.Hello()     // fails
	e.Snapshot(0) // must be no-op
	e.Error("hi") // must be no-op
	if e.Err() == nil {
		t.Fatal("Err() = nil after a write failure")
	}
	if w.writes != 1 {
		t.Errorf("writer saw %d writes; want exactly 1", w.writes)
	}
}

type errWriter struct{ writes int }

func (w *errWriter) Write(p []byte) (int, error) {
	w.writes++
	return 0, errSentinel
}

var errSentinel = sentinelErr("forced write failure")

type sentinelErr string

func (s sentinelErr) Error() string { return string(s) }

// TestIsLoopback pins the security-relevant boundary between bind
// addresses we treat as loopback (safe to listen on by default) and
// addresses we warn on (would expose dispatch to the network).
// Behavior is byte-faithful to the prior inline impl in cmd/polaris.
// The "" entry preserves a known false-positive (bare ":port" is
// 0.0.0.0:port to net.Listen) -- fix lands in its own commit.
func TestIsLoopback(t *testing.T) {
	loop := []string{
		"127.0.0.1", "127.0.0.1:7337", "::1", "[::1]:7337",
		"localhost", "localhost:8080", "", "127.5.5.5",
	}
	for _, a := range loop {
		if !IsLoopback(a) {
			t.Errorf("IsLoopback(%q) = false, want true", a)
		}
	}
	notLoop := []string{
		"0.0.0.0", "0.0.0.0:7337", "192.168.1.10", "10.0.0.1:9000",
		"8.8.8.8", "example.com", "example.com:443",
	}
	for _, a := range notLoop {
		if IsLoopback(a) {
			t.Errorf("IsLoopback(%q) = true, want false", a)
		}
	}
}

// TestDiff covers the enter/leave computation. Sorted before
// comparison because Diff iterates maps (no order contract).
func TestDiff(t *testing.T) {
	prev := setOf("a", "b", "c")
	next := setOf("b", "c", "d", "e")
	enter, leave := Diff(prev, next)
	sort.Strings(enter)
	sort.Strings(leave)
	if !reflect.DeepEqual(enter, []string{"d", "e"}) {
		t.Errorf("enter = %v, want [d e]", enter)
	}
	if !reflect.DeepEqual(leave, []string{"a"}) {
		t.Errorf("leave = %v, want [a]", leave)
	}

	// Empty sets must produce nil slices, not panic.
	e, l := Diff(map[string]struct{}{}, map[string]struct{}{})
	if e != nil || l != nil {
		t.Errorf("empty diff want (nil, nil); got (%v, %v)", e, l)
	}
}

func setOf(keys ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		m[k] = struct{}{}
	}
	return m
}
