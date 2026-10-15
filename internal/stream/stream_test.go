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

func TestEncoderMonitorSnapshotAndDeltaShapes(t *testing.T) {
	var out bytes.Buffer
	enc := NewEncoder(&out)
	enc.MonitorSnapshot("g1", map[string]any{"schema_version": 1})
	enc.MonitorDelta(map[string]any{"base_generation": "g1", "generation": "g2"})
	lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	var first, second map[string]any
	if json.Unmarshal(lines[0], &first) != nil || first["event"] != EventMonitorSnapshot || first["generation"] != "g1" {
		t.Fatalf("snapshot = %#v", first)
	}
	if json.Unmarshal(lines[1], &second) != nil || second["event"] != EventMonitorDelta || second["delta"] == nil {
		t.Fatalf("delta = %#v", second)
	}
}

// TestEncoderEmitOnceWriteErrorStopsFuture verifies the documented
// no-op-after-error behavior: a single write error captures into
// Err() and subsequent Emits do nothing.
func TestEncoderStopsAfterWriteError(t *testing.T) {
	w := &errWriter{}
	e := NewEncoder(w)
	e.Hello()             // fails
	e.AttentionEnter("x") // must be no-op
	e.Error("hi")         // must be no-op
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
// "" and "0.0.0.0"/"::" -- all-interface binds -- must be NOT
// loopback so a bare ":port" trips the warning instead of silently
// binding public.
func TestIsLoopback(t *testing.T) {
	loop := []string{
		"127.0.0.1", "127.0.0.1:7337", "::1", "[::1]:7337",
		"localhost", "localhost:8080", "127.5.5.5",
	}
	for _, a := range loop {
		if !IsLoopback(a) {
			t.Errorf("IsLoopback(%q) = false, want true", a)
		}
	}
	notLoop := []string{
		"", "0.0.0.0", "0.0.0.0:7337", "::", "[::]:7337",
		"192.168.1.10", "10.0.0.1:9000",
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

// --- additional coverage below ---

// TestDiffIdenticalSets verifies that identical prev/next produce no
// enter or leave events.
func TestDiffIdenticalSets(t *testing.T) {
	s := setOf("a", "b", "c")
	enter, leave := Diff(s, s)
	if enter != nil || leave != nil {
		t.Errorf("identical sets: enter=%v leave=%v, want nil nil", enter, leave)
	}
}

// TestDiffNilMaps verifies that nil inputs (as opposed to empty maps)
// do not panic and produce the correct result.
func TestDiffNilMaps(t *testing.T) {
	// nil -> non-empty: everything enters.
	enter, leave := Diff(nil, setOf("x", "y"))
	sort.Strings(enter)
	if !reflect.DeepEqual(enter, []string{"x", "y"}) {
		t.Errorf("nil prev: enter = %v, want [x y]", enter)
	}
	if leave != nil {
		t.Errorf("nil prev: leave = %v, want nil", leave)
	}

	// non-empty -> nil: everything leaves.
	enter2, leave2 := Diff(setOf("a"), nil)
	if enter2 != nil {
		t.Errorf("nil next: enter = %v, want nil", enter2)
	}
	if !reflect.DeepEqual(leave2, []string{"a"}) {
		t.Errorf("nil next: leave = %v, want [a]", leave2)
	}

	// nil -> nil: no change.
	e, l := Diff(nil, nil)
	if e != nil || l != nil {
		t.Errorf("nil both: (%v, %v), want (nil, nil)", e, l)
	}
}

// TestDiffDisjointSets verifies the edge case where prev and next
// share no elements.
func TestDiffDisjointSets(t *testing.T) {
	enter, leave := Diff(setOf("a", "b"), setOf("c", "d"))
	sort.Strings(enter)
	sort.Strings(leave)
	if !reflect.DeepEqual(enter, []string{"c", "d"}) {
		t.Errorf("enter = %v, want [c d]", enter)
	}
	if !reflect.DeepEqual(leave, []string{"a", "b"}) {
		t.Errorf("leave = %v, want [a b]", leave)
	}
}

// TestEncoderAttentionEnterShape pins the attention_enter wire shape.
func TestEncoderAttentionEnterShape(t *testing.T) {
	var buf bytes.Buffer
	NewEncoder(&buf).AttentionEnter("polaris")

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if got["event"] != "attention_enter" {
		t.Errorf("event = %v", got["event"])
	}
	if got["project"] != "polaris" {
		t.Errorf("project = %v, want polaris", got["project"])
	}
	if _, ok := got["ts"].(string); !ok {
		t.Error("ts missing")
	}
}

// TestEncoderAttentionLeaveShape pins the attention_leave wire shape.
func TestEncoderAttentionLeaveShape(t *testing.T) {
	var buf bytes.Buffer
	NewEncoder(&buf).AttentionLeave("beacon")

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if got["event"] != "attention_leave" {
		t.Errorf("event = %v", got["event"])
	}
	if got["project"] != "beacon" {
		t.Errorf("project = %v, want beacon", got["project"])
	}
}

// TestEncoderErrorShape pins the error event wire shape.
func TestEncoderErrorShape(t *testing.T) {
	var buf bytes.Buffer
	NewEncoder(&buf).Error("source timeout")

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if got["event"] != "error" {
		t.Errorf("event = %v", got["event"])
	}
	if got["message"] != "source timeout" {
		t.Errorf("message = %v", got["message"])
	}
}

// TestEncoderEmitNilPayload verifies that Emit with a nil payload map
// produces valid JSON with at least event and ts.
func TestEncoderEmitNilPayload(t *testing.T) {
	var buf bytes.Buffer
	e := NewEncoder(&buf)
	e.Emit("custom", nil)

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("nil payload not valid JSON: %v", err)
	}
	if got["event"] != "custom" {
		t.Errorf("event = %v, want custom", got["event"])
	}
	if _, ok := got["ts"].(string); !ok {
		t.Error("ts missing on nil-payload emit")
	}
}

// TestEncoderErrNilBeforeFailure verifies that Err() is nil on a
// fresh encoder that hasn't encountered an error.
func TestEncoderErrNilBeforeFailure(t *testing.T) {
	var buf bytes.Buffer
	e := NewEncoder(&buf)
	if e.Err() != nil {
		t.Errorf("Err() = %v on fresh encoder, want nil", e.Err())
	}
	e.Hello()
	if e.Err() != nil {
		t.Errorf("Err() = %v after successful Hello, want nil", e.Err())
	}
}

// TestIsLoopbackBarePort verifies that ":port" (empty host) is NOT
// classified as loopback -- it binds all interfaces.
func TestIsLoopbackBarePort(t *testing.T) {
	if IsLoopback(":7337") {
		t.Error("IsLoopback(:7337) = true, want false (bare port binds all interfaces)")
	}
}

// TestIsLoopbackIPv6Brackets verifies bracket-wrapped IPv6 with port.
func TestIsLoopbackIPv6Brackets(t *testing.T) {
	if !IsLoopback("[::1]:9000") {
		t.Error("IsLoopback([::1]:9000) = false, want true")
	}
	if IsLoopback("[::]:9000") {
		t.Error("IsLoopback([::]:9000) = true, want false")
	}
}

// TestSchemaVersionIsPositive is a guard: the constant must stay a
// positive integer so consumers can rely on it for version checks.
func TestSchemaVersionIsPositive(t *testing.T) {
	if SchemaVersion < 1 {
		t.Errorf("SchemaVersion = %d, must be >= 1", SchemaVersion)
	}
}

// TestEncoderApprovalsShape pins the approvals event wire format: an
// "approvals" event carrying an "items" array plus the standard ts.
func TestEncoderApprovalsShape(t *testing.T) {
	var buf bytes.Buffer
	NewEncoder(&buf).Approvals([]map[string]any{
		{"id": "tu1", "project": "p", "tool": "Bash", "preview": "go test"},
	})
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if got["event"] != "approvals" {
		t.Errorf("event = %v, want approvals", got["event"])
	}
	items, ok := got["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("items = %v, want a 1-element array", got["items"])
	}
	if _, ok := got["ts"].(string); !ok {
		t.Error("ts missing")
	}
}

// TestSnapshotFleetAdditive pins that fleet_attention rides the snapshot event
// additively: present when non-nil, omitted (wire unchanged) when nil, so an
// older consumer that predates the field is unaffected.
func TestSnapshotFleetAdditive(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	enc.SnapshotFleet([]any{}, false, []map[string]string{{"run": "box:1", "phase": "failed"}})
	enc.SnapshotOffline([]any{}, false) // no fleet -> must omit the key

	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("want 2 events, got %d", len(lines))
	}
	var withFleet, without map[string]any
	_ = json.Unmarshal(lines[0], &withFleet)
	_ = json.Unmarshal(lines[1], &without)
	if withFleet["event"] != EventSnapshot || withFleet["fleet_attention"] == nil {
		t.Errorf("first snapshot should carry fleet_attention: %v", withFleet)
	}
	if _, present := without["fleet_attention"]; present {
		t.Errorf("second snapshot must OMIT fleet_attention when empty: %v", without)
	}
}

// TestSnapshotWithReviewAdditive pins the bell-vs-inbox count-mismatch fix's
// wire contract: review_total rides the snapshot event ONLY when the caller
// used SnapshotWithReview (never SnapshotFull/Fleet/Offline, which predate
// it), and it is present even when the count is a real zero -- unlike
// fleet_attention/smart_groups, a zero review queue is a meaningful answer,
// not an "absent" sentinel, so it must not be omitted the way an empty list
// is.
func TestSnapshotWithReviewAdditive(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	enc.SnapshotWithReview([]any{}, false, nil, nil, 0)
	enc.SnapshotFull([]any{}, false, nil, nil) // predates review_total -> must omit the key

	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("want 2 events, got %d", len(lines))
	}
	var withReview, without map[string]any
	if err := json.Unmarshal(lines[0], &withReview); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(lines[1], &without); err != nil {
		t.Fatal(err)
	}
	got, present := withReview["review_total"]
	if !present {
		t.Fatalf("SnapshotWithReview must carry review_total even when 0: %v", withReview)
	}
	if n, ok := got.(float64); !ok || n != 0 {
		t.Errorf("review_total = %v, want 0 (present, not omitted)", got)
	}
	if _, present := without["review_total"]; present {
		t.Errorf("SnapshotFull must OMIT review_total (it predates the field): %v", without)
	}
}
