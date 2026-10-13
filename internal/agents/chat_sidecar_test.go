package agents

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// waitFor polls cond until true or the deadline, so async goroutine effects
// are asserted without a fixed sleep. Fails the test on timeout.
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

// TestConvTailBounded: the tail keeps only the last maxTailMsgs messages,
// drops blanks, and preserves order (oldest first).
func TestConvTailBounded(t *testing.T) {
	c := &convTail{}
	for i := 0; i < maxTailMsgs+5; i++ {
		c.add("user", fmt.Sprintf("m%d", i))
	}
	snap := c.snapshot()
	if len(snap) != maxTailMsgs {
		t.Fatalf("tail not bounded to %d, got %d", maxTailMsgs, len(snap))
	}
	// The most recent message is retained; the oldest are dropped.
	if got := snap[len(snap)-1].text; got != fmt.Sprintf("m%d", maxTailMsgs+4) {
		t.Errorf("newest message = %q, want the last added", got)
	}
	if got := snap[0].text; got != "m5" { // maxTailMsgs+5 added, first 5 dropped
		t.Errorf("oldest retained = %q, want m5", got)
	}
	// A blank/whitespace message is skipped, not stored.
	c2 := &convTail{}
	c2.add("user", "   ")
	c2.add("assistant", "")
	if n := len(c2.snapshot()); n != 0 {
		t.Errorf("blank messages must be skipped, got %d", n)
	}
}

// TestBuildSidecarPrompt pins the context-preamble builder: framing +
// conversation tail + the question, with per-message + whole-preamble clips.
func TestBuildSidecarPrompt(t *testing.T) {
	tail := []tailMsg{
		{role: "user", text: "how do I add a flag"},
		{role: "assistant", text: "use cobra pflag"},
	}
	p := buildSidecarPrompt(tail, "what file?")
	for _, want := range []string{
		"side assistant", "Recent conversation",
		"how do I add a flag", "use cobra pflag",
		"[user]:", "[assistant]:", "Side question: what file?",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q:\n%s", want, p)
		}
	}

	// Empty tail degrades to just the framed question (no conversation block).
	p2 := buildSidecarPrompt(nil, "solo question")
	if !strings.Contains(p2, "Side question: solo question") {
		t.Errorf("empty-tail prompt missing the question:\n%s", p2)
	}
	if strings.Contains(p2, "Recent conversation") {
		t.Errorf("empty tail must omit the conversation block:\n%s", p2)
	}

	// Per-message clip: a message longer than sidecarMsgClip is truncated.
	long := strings.Repeat("x", sidecarMsgClip+500)
	p3 := buildSidecarPrompt([]tailMsg{{role: "user", text: long}}, "q")
	if strings.Contains(p3, strings.Repeat("x", sidecarMsgClip+1)) {
		t.Error("per-message text was not clipped to sidecarMsgClip")
	}
	if !strings.Contains(p3, "[...]") {
		t.Error("clip marker missing on a truncated message")
	}

	// Whole-preamble budget: many long messages are capped at
	// sidecarPreambleClip runes (plus the short clip marker).
	var many []tailMsg
	for i := 0; i < maxTailMsgs; i++ {
		many = append(many, tailMsg{role: "user", text: strings.Repeat("y", sidecarMsgClip)})
	}
	p4 := buildSidecarPrompt(many, "q")
	if got := utf8.RuneCountInString(p4); got > sidecarPreambleClip+8 {
		t.Errorf("preamble exceeds budget: %d runes (cap %d)", got, sidecarPreambleClip)
	}
}

// TestSidecarManagerInFlightCap: maxConcurrentSidecars run concurrently; the
// next request is rejected with sidecar_error "busy" (no run started for it).
// The runner is injected (blocks on a release channel) so the cap is proven
// without spawning claude.
func TestSidecarManagerInFlightCap(t *testing.T) {
	var mu sync.Mutex
	var evs []ChatEvent
	emit := func(e ChatEvent) { mu.Lock(); evs = append(evs, e); mu.Unlock() }
	countEvent := func(name string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, e := range evs {
			if e.Event == name {
				n++
			}
		}
		return n
	}
	findEvent := func(name, id string) (ChatEvent, bool) {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range evs {
			if e.Event == name && e.SidecarID == id {
				return e, true
			}
		}
		return ChatEvent{}, false
	}

	release := make(chan struct{})
	var started atomic.Int32
	run := func(ctx context.Context, prompt string) (string, error) {
		started.Add(1)
		<-release // hold the slot until the test releases it
		return "the answer", nil
	}
	m := newSidecarManager(emit, &convTail{}, run)

	// Fill every slot.
	for i := 0; i < maxConcurrentSidecars; i++ {
		m.handle(context.Background(), sidecarRequest{Type: "sidecar", ID: fmt.Sprintf("s%d", i), Text: "q"})
	}
	// The reservation is synchronous in handle(), so the next one overflows
	// immediately regardless of whether the runners have started yet.
	m.handle(context.Background(), sidecarRequest{Type: "sidecar", ID: "overflow", Text: "q"})

	over, ok := findEvent("sidecar_error", "overflow")
	if !ok {
		t.Fatalf("overflow request did not get a sidecar_error; events=%+v", evs)
	}
	if !strings.Contains(over.Message, "busy") {
		t.Errorf("overflow error message = %q, want it to mention busy", over.Message)
	}
	if got := countEvent("sidecar_start"); got != maxConcurrentSidecars {
		t.Errorf("sidecar_start count = %d, want %d (overflow must not start)", got, maxConcurrentSidecars)
	}

	// Let the accepted runs finish and confirm each produced a result.
	close(release)
	m.wait()
	waitFor(t, func() bool { return countEvent("sidecar_result") == maxConcurrentSidecars },
		"all accepted sidecars to emit sidecar_result")
	if int(started.Load()) != maxConcurrentSidecars {
		t.Errorf("started run count = %d, want %d", started.Load(), maxConcurrentSidecars)
	}
	for i := 0; i < maxConcurrentSidecars; i++ {
		if res, ok := findEvent("sidecar_result", fmt.Sprintf("s%d", i)); !ok || res.Text != "the answer" {
			t.Errorf("sidecar s%d result = %+v (ok=%v), want text 'the answer'", i, res, ok)
		}
	}
}

// TestSidecarManagerErrorAndEmpty: a runner error surfaces as sidecar_error,
// and an empty question is rejected before any run.
func TestSidecarManagerErrorAndEmpty(t *testing.T) {
	var mu sync.Mutex
	var evs []ChatEvent
	emit := func(e ChatEvent) { mu.Lock(); evs = append(evs, e); mu.Unlock() }
	var ran atomic.Int32
	run := func(ctx context.Context, prompt string) (string, error) {
		ran.Add(1)
		return "", fmt.Errorf("model unavailable")
	}
	m := newSidecarManager(emit, &convTail{}, run)

	// Empty text: rejected up front, runner never invoked.
	m.handle(context.Background(), sidecarRequest{Type: "sidecar", ID: "e1", Text: "   "})
	m.wait()
	if ran.Load() != 0 {
		t.Errorf("empty question must not invoke the runner (ran=%d)", ran.Load())
	}

	// A runner error becomes a sidecar_error carrying the message.
	m.handle(context.Background(), sidecarRequest{Type: "sidecar", ID: "e2", Text: "explain"})
	m.wait()

	mu.Lock()
	defer mu.Unlock()
	var emptyErr, runErr, startForE2 bool
	for _, e := range evs {
		if e.Event == "sidecar_error" && e.SidecarID == "e1" && strings.Contains(e.Message, "empty") {
			emptyErr = true
		}
		if e.Event == "sidecar_error" && e.SidecarID == "e2" && strings.Contains(e.Message, "model unavailable") {
			runErr = true
		}
		if e.Event == "sidecar_start" && e.SidecarID == "e2" {
			startForE2 = true
		}
	}
	if !emptyErr {
		t.Error("empty question did not emit a sidecar_error mentioning 'empty'")
	}
	if !startForE2 {
		t.Error("a valid question must emit sidecar_start before running")
	}
	if !runErr {
		t.Error("runner error was not surfaced as sidecar_error")
	}
}

// TestClassifyInputRoutesSidecar: a {"type":"sidecar",...} line is handled by
// the sidecar manager and NOT enqueued as a user turn, even though it also
// carries a `text` field.
func TestClassifyInputRoutesSidecar(t *testing.T) {
	line := `{"type":"sidecar","id":"q1","text":"what is the plan"}` + "\n"

	var mu sync.Mutex
	var evs []ChatEvent
	emit := func(e ChatEvent) { mu.Lock(); evs = append(evs, e); mu.Unlock() }

	ranPrompt := make(chan string, 1)
	run := func(ctx context.Context, prompt string) (string, error) {
		ranPrompt <- prompt
		return "answer", nil
	}
	sidecar := newSidecarManager(emit, &convTail{}, run)

	turns := make(chan []byte, 4)
	var pending atomic.Int32
	done := make(chan struct{})
	go func() {
		classifyInput(context.Background(), strings.NewReader(line), nil, emit, &pending, turns,
			nil, ChatOpts{Project: "P", WorkingDir: t.TempDir()}, make(chan struct{}), io.Discard, &sync.Mutex{}, &convTail{}, sidecar, nil, nil, nil, nil)
		close(done)
	}()

	var enqueued int
	for range turns { // sidecar lines are control lines, never enqueued
		enqueued++
	}
	<-done
	sidecar.wait()

	if enqueued != 0 {
		t.Errorf("sidecar line was enqueued as %d user turn(s), want 0", enqueued)
	}
	select {
	case p := <-ranPrompt:
		if !strings.Contains(p, "what is the plan") {
			t.Errorf("sidecar runner got prompt without the question: %q", p)
		}
	default:
		t.Error("sidecar runner was never invoked for the sidecar line")
	}
	if got := pending.Load(); got != 0 {
		t.Errorf("sidecar must not touch turn pending depth, got %d", got)
	}
}

// TestClassifyInputAcceptedMidTurn: a second user turn arriving while a prior
// turn is still in flight emits `accepted_mid_turn` (write-through, phase 29),
// never the legacy `queued` event.
func TestClassifyInputAcceptedMidTurn(t *testing.T) {
	lines := `{"text":"first"}` + "\n" + `{"text":"second"}` + "\n"

	var mu sync.Mutex
	var evs []ChatEvent
	emit := func(e ChatEvent) { mu.Lock(); evs = append(evs, e); mu.Unlock() }

	turns := make(chan []byte, 8)
	var pending atomic.Int32
	done := make(chan struct{})
	go func() {
		classifyInput(context.Background(), strings.NewReader(lines), nil, emit, &pending, turns,
			nil, ChatOpts{Project: "P", WorkingDir: t.TempDir()}, make(chan struct{}), io.Discard, &sync.Mutex{}, &convTail{}, nil, nil, nil, nil, nil)
		close(done)
	}()

	var enqueued int
	for range turns { // both turns are written through (pending never decremented here)
		enqueued++
	}
	<-done

	if enqueued != 2 {
		t.Fatalf("want 2 turns written through, got %d", enqueued)
	}
	mu.Lock()
	defer mu.Unlock()
	var mid []ChatEvent
	for _, e := range evs {
		if e.Event == "queued" {
			t.Errorf("must not emit the legacy hold-back `queued` event: %+v", e)
		}
		if e.Event == "accepted_mid_turn" {
			mid = append(mid, e)
		}
	}
	if len(mid) != 1 || mid[0].Pending != 1 {
		t.Fatalf("want exactly one accepted_mid_turn with Pending=1, got %+v", mid)
	}
}
