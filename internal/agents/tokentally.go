package agents

// TokenTally accumulates a run's reported token usage ACROSS turns.
//
// Trigger: the 498 evidence week needs per-run token totals, and the turn
// seam (TurnFunc) reports only text, session id, cost and error -- cost is
// zero under a subscription, so a subscription run had no size signal at all.
// Mechanism: every provider already reports usage on its terminal result
// event (claude stream-json `usage`, the codex/gemini result events parsed
// into ChatEvent.PromptTokens/OutputTokens). Rather than widen TurnFunc's
// signature through every caller, a tally rides the run context: the command
// layer attaches one for the whole run, and each turn adds to it.
//
// The tally is additive and best-effort: a provider that reports no usage
// leaves it zero, which the omitempty fields then simply omit.

import (
	"context"
	"sync"
)

type TokenTally struct {
	mu  sync.Mutex
	in  int64
	out int64
	// cached sums provider-reported cached-input tokens (a SUBSET of in).
	// inTurns counts turns that reported input; splitTurns those that also
	// reported a cached count. The split is known only when they are equal.
	cached     int64
	inTurns    int
	splitTurns int
	model      string
}

// Add records one turn's reported usage with no cache split. Negative values
// are ignored. A turn added this way makes the run's split unknown.
func (t *TokenTally) Add(in, out int64) { t.AddUsage(in, nil, out) }

// AddUsage records one turn's usage; cached is the provider-reported
// cached-input count (nil when the provider did not report one, which is
// unknown, not zero).
func (t *TokenTally) AddUsage(in int64, cached *int64, out int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if in > 0 {
		t.in += in
		t.inTurns++
		if cached != nil && *cached >= 0 && *cached <= in {
			t.cached += *cached
			t.splitTurns++
		}
	}
	if out > 0 {
		t.out += out
	}
}

// CachedTotal reports the run's cached-input tokens and whether the split is
// known, which requires every input-bearing turn to have reported one.
func (t *TokenTally) CachedTotal() (int64, bool) {
	if t == nil {
		return 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.inTurns == 0 || t.splitTurns != t.inTurns {
		return 0, false
	}
	return t.cached, true
}

// SetActualModel records the model the provider reported actually running.
// An empty value never erases an earlier one.
func (t *TokenTally) SetActualModel(m string) {
	if t == nil || m == "" {
		return
	}
	t.mu.Lock()
	t.model = m
	t.mu.Unlock()
}

// ActualModel is the provider-reported model, or "" when none was reported.
func (t *TokenTally) ActualModel() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.model
}

// Totals reports the accumulated input and output tokens.
func (t *TokenTally) Totals() (int64, int64) {
	if t == nil {
		return 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.in, t.out
}

type tokenTallyKey struct{}

// WithTokenTally attaches a fresh tally to ctx and returns both. Turns run
// under the returned context accumulate into it.
func WithTokenTally(ctx context.Context) (context.Context, *TokenTally) {
	t := &TokenTally{}
	return context.WithValue(ctx, tokenTallyKey{}, t), t
}

// TallyFrom returns the tally attached to ctx, or nil. A nil tally absorbs
// Add calls, so callers never need to branch.
func TallyFrom(ctx context.Context) *TokenTally {
	t, _ := ctx.Value(tokenTallyKey{}).(*TokenTally)
	return t
}
