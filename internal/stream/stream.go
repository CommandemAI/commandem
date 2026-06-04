// Package stream is the NDJSON-over-stdout/TCP protocol polaris emits
// to long-lived consumers (the menubar, watch loops, jq pipelines).
//
// It owns the wire format: schema version, the envelope (event + ts),
// and the small typed event set (hello/snapshot/attention_enter/
// attention_leave/error). The polling loop that decides WHEN to emit
// stays in cmd/polaris because it depends on polaris-internal pieces
// (fetchSnapshot, the rules package, ack/snooze state) -- this package
// only owns HOW the wire looks.
//
// Migration trigger from CLAUDE.md fired (the menubar is the second
// always-on consumer); extracted now so a future per-source `change`
// delta or any other new event lands as a typed method here and the
// SchemaVersion bump is one-line, not scattered.
package stream

import (
	"encoding/json"
	"io"
	"net"
	"time"
)

// SchemaVersion is the format version emitted in the hello event.
// Bump on any breaking change to the event vocabulary or payload shape.
// Additive events (a new optional event type) do NOT bump it; consumers
// already tolerate unknown events per the documented contract.
//
// v2 added the `approvals` event (the cross-project approval inbox). It
// is additive (old consumers ignore it), but CLAUDE.md's stream note
// asks for a bump when a new event lands, so v2 records it.
const SchemaVersion = 2

// Encoder serializes events to the underlying writer. One Encoder per
// stream consumer (per stdout, or per TCP conn under --listen) so a
// dropped client ends its own loop instead of blocking the others.
//
// All Emit calls are best-effort: the first write error is captured
// and subsequent calls become no-ops. Callers check Err() at
// convenient checkpoints (tick boundaries, before sleeping). This
// matches the prior inline behavior; the typed helpers preserve it
// exactly so consumers see byte-identical output.
type Encoder struct {
	enc *json.Encoder
	err error
}

// NewEncoder wraps w. Each emit produces one line of JSON followed by
// '\n' (json.Encoder.Encode appends the newline), which is the NDJSON
// contract callers and parsers expect.
func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{enc: json.NewEncoder(w)}
}

// Err returns the first write error, if any. A non-nil Err means every
// subsequent Emit was a no-op; the connection should be dropped.
func (e *Encoder) Err() error { return e.err }

// Emit writes one envelope-wrapped event. The escape hatch for any
// event the typed helpers don't yet cover; new event shapes should
// gain a typed helper here so consumers have a one-line contract to
// read against.
func (e *Encoder) Emit(event string, payload map[string]any) {
	if e.err != nil {
		return
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payload["event"] = event
	payload["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
	e.err = e.enc.Encode(payload)
}

// Hello is the first event every stream connection sees. It carries
// the schema version so a consumer can refuse to parse a stream it
// was not built against (the contract is forward-compatible only for
// additive event types, not for payload-shape changes).
func (e *Encoder) Hello() {
	e.Emit("hello", map[string]any{"schema_version": SchemaVersion})
}

// Snapshot is the periodic full project list. The wire shape is
// {"projects": <any>}; the caller passes whatever the polling
// pipeline produces so we don't import internal/project (which would
// pull half the polaris graph into a protocol package).
func (e *Encoder) Snapshot(projects any) {
	e.Emit("snapshot", map[string]any{"projects": projects})
}

// SnapshotOffline is like Snapshot but includes an "offline" field
// when the flag is true, signaling that network sources were
// unavailable. When offline is false, the wire format is identical
// to Snapshot (the field is omitted for backward compat).
func (e *Encoder) SnapshotOffline(projects any, offline bool) {
	payload := map[string]any{"projects": projects}
	if offline {
		payload["offline"] = true
	}
	e.Emit("snapshot", payload)
}

// AttentionEnter is emitted when a project enters the attention
// bucket between two ticks. The consumer is expected to keep its own
// last-known set; this package's Diff is the canonical helper.
func (e *Encoder) AttentionEnter(project string) {
	e.Emit("attention_enter", map[string]any{"project": project})
}

// AttentionLeave is the symmetric event.
func (e *Encoder) AttentionLeave(project string) {
	e.Emit("attention_leave", map[string]any{"project": project})
}

// Approvals is the full list of pending tool approvals (the
// cross-project inbox). Emitted at startup and whenever the set changes,
// so a consumer replaces its list wholesale (no enter/leave bookkeeping,
// trivial reconnect). The caller passes whatever the approvals registry
// produces so this package doesn't import internal/approvals.
func (e *Encoder) Approvals(items any) {
	e.Emit("approvals", map[string]any{"items": items})
}

// Error reports a source-level failure during a tick. The stream
// continues; the next tick retries. This is NOT for fatal stream
// errors -- those drop the connection (Err() goes non-nil).
func (e *Encoder) Error(message string) {
	e.Emit("error", map[string]any{"message": message})
}

// IsLoopback reports whether host:port binds only the loopback
// interface. Security-relevant: the local-first default for the
// stream `--listen` bind and any future control-surface bind.
//
// Empty host and the explicit all-interface sentinels ("0.0.0.0",
// "::") return false on purpose: net.Listen treats them as binds to
// every interface, which is the opposite of loopback. The prior
// inline impl classified "" as loopback, which let a bare ":port"
// silently bypass the non-loopback warning. Calls into the warning
// path are the security-critical use; preserving an incorrect
// classification there is worse than the small risk of a behavior
// change for a degenerate input.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	switch host {
	case "127.0.0.1", "::1", "localhost":
		return true
	case "", "0.0.0.0", "::":
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// Diff returns the projects that entered (in next but not prev) and
// left (in prev but not next) between two attention sets. Pure;
// independent of the encoder so the polling loop can call it without
// holding the writer.
func Diff(prev, next map[string]struct{}) (enter, leave []string) {
	for k := range next {
		if _, was := prev[k]; !was {
			enter = append(enter, k)
		}
	}
	for k := range prev {
		if _, still := next[k]; !still {
			leave = append(leave, k)
		}
	}
	return enter, leave
}
