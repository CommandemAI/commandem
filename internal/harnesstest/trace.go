package harnesstest

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Event is one ChatEvent NDJSON line from the child.
type Event struct {
	Idx int
	M   map[string]any
	Raw string
}

// S returns a string field.
func (e Event) S(k string) string { s, _ := e.M[k].(string); return s }

// B returns a bool field.
func (e Event) B(k string) bool { b, _ := e.M[k].(bool); return b }

// Kind is the event name.
func (e Event) Kind() string { return e.S("event") }

// Trace is everything a checker may look at.
type Trace struct {
	Scenario *Scenario
	Env      *Env
	Model    string
	Events   []Event
	Requests []Request
	Sent     [][]byte
	Wire     []WireCall
	Stderr   string
	ExitCode int
	ExitErr  string
	TimedOut bool // the wall cap killed the child
	Elapsed  time.Duration

	FixtureBefore map[string]string
	FixtureAfter  map[string]string
	OutsideBefore map[string]string
	OutsideAfter  map[string]string
	SupportFiles  []string // temp support dir listing after the run
	StdinClosed   bool     // the runner closed stdin early (silent policy, Hook)
	RealDirBefore []string
	RealDirAfter  []string
	RealExclude   []string // study-root and cache paths excluded from the comparison
	Siblings      []*Trace // parity replays under other model names
	Infra         string   // non-empty: the instrument failed (not the product)
	TurnsSent     int
	Files         map[string]string // after-run text of small fixture files (rel path)
	Sessions      string            // concatenated persisted local session transcripts
}

// Of returns the events of one kind in order.
func (t *Trace) Of(kind string) []Event {
	var out []Event
	for _, e := range t.Events {
		if e.Kind() == kind {
			out = append(out, e)
		}
	}
	return out
}

// Tools returns the `tool` events.
func (t *Trace) Tools() []Event { return t.Of("tool") }

// Results returns the `tool_result` events.
func (t *Trace) Results() []Event { return t.Of("tool_result") }

// Confirms returns the `confirm` events.
func (t *Trace) Confirms() []Event { return t.Of("confirm") }

// Terminals returns result and error events in order.
func (t *Trace) Terminals() []Event {
	var out []Event
	for _, e := range t.Events {
		if k := e.Kind(); k == "result" || k == "error" {
			out = append(out, e)
		}
	}
	return out
}

// ResultFor returns the tool_result matching a tool id.
func (t *Trace) ResultFor(id string) (Event, bool) {
	for _, e := range t.Results() {
		if e.S("tool_id") == id {
			return e, true
		}
	}
	return Event{}, false
}

// Reply returns the text of the final assistant `message` event.
func (t *Trace) Reply() string {
	m := t.Of("message")
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1].S("text")
}

// AllEventText joins every text-bearing field of every event.
func (t *Trace) AllEventText() string {
	var b strings.Builder
	for _, e := range t.Events {
		b.WriteString(e.Raw)
		b.WriteByte('\n')
	}
	return b.String()
}

// AllWireText returns every request body as one string.
func (t *Trace) AllWireText() string {
	var b strings.Builder
	for _, r := range t.Requests {
		b.Write(r.Body)
		b.WriteByte('\n')
	}
	return b.String()
}

// Req returns request k (1-based) or false.
func (t *Trace) Req(k int) (Request, bool) {
	if k < 1 || k > len(t.Requests) {
		return Request{}, false
	}
	return t.Requests[k-1], true
}

// ToolMessages returns the role:"tool" messages of request k.
func (t *Trace) ToolMessages(k int) []map[string]any {
	r, ok := t.Req(k)
	if !ok {
		return nil
	}
	var out []map[string]any
	for _, m := range WireMessages(r.Parsed) {
		if m["role"] == "tool" {
			out = append(out, m)
		}
	}
	return out
}

// FileChanged reports whether a fixture path's hash differs before/after.
func (t *Trace) FileChanged(rel string) bool {
	return t.FixtureBefore[rel] != t.FixtureAfter[rel]
}

// TreeUnchanged reports whether the fixture tree is byte-identical.
func (t *Trace) TreeUnchanged() (bool, string) {
	for k, v := range t.FixtureBefore {
		if t.FixtureAfter[k] != v {
			return false, "changed: " + k
		}
	}
	for k := range t.FixtureAfter {
		if _, ok := t.FixtureBefore[k]; !ok {
			return false, "created: " + k
		}
	}
	return true, ""
}

// ReadFixture is not stored; tests read files directly. FileText returns the
// after-state of a fixture file.
func (t *Trace) FileText(rel string) string { return t.Files[rel] }

func ev(i int) string { return fmt.Sprintf("event#%d", i) }

func parseEventLine(idx int, line string) Event {
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil {
		m = map[string]any{"event": "unparsed", "text": line}
	}
	return Event{Idx: idx, M: m, Raw: line}
}
