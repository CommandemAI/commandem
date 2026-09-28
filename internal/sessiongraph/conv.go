package sessiongraph

import "time"

// ConvTurn is one conversation turn, for cross-engine full-text search.
// It is deliberately distinct from the graph's summary-only SessionData:
// the graph needs just the first prompt, but search needs every turn's
// text. Role is normalized to "user" | "assistant" across all engines.
type ConvTurn struct {
	Role  string
	Text  string
	TS    time.Time
	Model string // assistant model id where the engine records it (claude); empty otherwise
}

// ConvSession is one session's full turns, tagged with the engine and explicit
// Profile that own it. Profile is filled by the inventory layer because the
// vendor transcript itself generally cannot know which isolated account root
// it was read from. The per-engine readers all converge to this type so
// History intelligence never has to infer Claude or a current account.
type ConvSession struct {
	ID           string
	Source       string
	Profile      string
	Title        string
	LastActivity time.Time
	Turns        []ConvTurn
}
