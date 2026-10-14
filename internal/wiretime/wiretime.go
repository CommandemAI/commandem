// Package wiretime closes a real drift that shipped: a project's compliance
// view carried "last_action_time": "0001-01-01T00:00:00Z" (and the matching
// "git.last_commit_time") in `commandem status --json`, which the app
// rendered as "739897d ago" -- the Go zero time crossing the wire as if it
// were a real, very old timestamp.
//
// The root cause is a standing encoding/json gotcha: `,omitempty` NEVER
// fires for a plain `time.Time` field. isEmptyValue (the stdlib's omitempty
// check) only recognizes Array/Map/Slice/String length, Bool false,
// numeric zero, and nil Interface/Ptr -- a struct kind (time.Time is a
// struct) is never considered empty, so a zero time.Time with an
// `,omitempty` tag still renders in full.
//
// The fix in this package is the standard Go idiom for overriding exactly
// one field's serialization without having to hand-write every other
// field: a MarshalJSON method type-aliases the struct (so the alias has no
// methods, breaking recursion) and embeds it inside an anonymous struct
// alongside a *time.Time field carrying the SAME json tag name. The
// encoding/json field-resolution rule (shallower struct depth wins for an
// identical JSON name) makes the directly-declared pointer field replace
// the embedded zero-value time.Time in the output; `omitempty` DOES work
// on a pointer (nil is empty), so a zero time is genuinely OMITTED -- not
// rendered as null, not rendered as the zero sentinel. Every other field on
// the struct passes through unchanged because the alias keeps its
// original tags.
//
// Applied additively wherever a wire struct carries a "last/started/
// ended/finished/observed/etc." time.Time that can legitimately be unset:
// status/stream (internal/project), the inbox, queue/agent runs, activity,
// receipts, and the web API that reuses these same types. A consumer
// (Swift/iOS) that already treats the field as optional sees either a
// present ISO-8601 string or an absent key -- both decode to nil for a
// `Date?`-typed property, so this is backward compatible, not a schema
// break.
package wiretime

import "time"

// Ptr returns nil for a zero time.Time, else a pointer to a COPY of t (so
// the returned pointer never aliases the caller's value). Pair with a
// `*time.Time `json:"same_tag,omitempty"“ shadow field per the package
// doc comment above.
func Ptr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	cp := t
	return &cp
}
