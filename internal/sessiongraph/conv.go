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

// ConvSession is one session's full turns, tagged with the engine that
// produced it ("claude" | "codex" | "gemini"). The per-engine readers
// (claude via the cmd layer, codex.SearchSessions, gemini.SearchSessions)
// all converge to this type so `chatsearch` searches them uniformly.
type ConvSession struct {
	ID           string
	Source       string
	Title        string
	LastActivity time.Time
	Turns        []ConvTurn
}
