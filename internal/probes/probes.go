// Package probes holds the Go side of the Probes vocabulary (Mission 1142).
// Probes are the things Commandem does on its own to keep a chat moving; the
// macOS app runs them, and this package carries the wire strings and the
// counted noun so every client prints "1 probe" and "2 probes", never
// "1 probes". contract/vocab.json is the source of truth; a test asserts it.
package probes

import "strconv"

// Kind names one sort of probe. The values cross the Go/Swift boundary.
type Kind string

const (
	RestartContinue Kind = "restart_continue"
	StuckTurn       Kind = "stuck_turn"
	IdleNudge       Kind = "idle_nudge"
	LimitReset      Kind = "limit_reset"
	TransientRetry  Kind = "transient_retry"
)

// Feature, Singular and Plural are the owner-chosen words.
const (
	Feature  = "Probes"
	Singular = "probe"
	Plural   = "probes"
)

// Kinds lists every kind.
func Kinds() []string {
	return []string{string(RestartContinue), string(StuckTurn), string(IdleNudge), string(LimitReset), string(TransientRetry)}
}

// Count renders a number with its noun: "0 probes", "1 probe", "2 probes".
func Count(n int) string {
	if n == 1 {
		return "1 " + Singular
	}
	return strconv.Itoa(n) + " " + Plural
}
