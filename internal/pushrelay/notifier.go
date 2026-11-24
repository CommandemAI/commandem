package pushrelay

import (
	"context"
	"sync"
	"time"
)

// Notifier decides when a waiting approval card is worth a wake: at most one
// wake per card, at most one per device within MinGap, only when the owner's
// "Wake my phone for approvals" setting is on, and only for pairings that
// stored relay info. The phone fetches every pending card when it wakes, so a
// coalesced wake loses nothing.
type Notifier struct {
	Client *Client
	// Enabled reports the "Wake my phone for approvals" setting. It is read on
	// every call so a settings change applies at once. Nil means enabled.
	Enabled func() bool
	// MinGap is the debounce window per device (default 10 seconds).
	MinGap time.Duration
	Now    func() time.Time

	mu       sync.Mutex
	cards    map[string]time.Time // card id -> when woken
	lastWake map[string]time.Time // device id -> last attempt
}

const (
	maxCards = 1024
	cardTTL  = 24 * time.Hour
)

// Result describes what happened for one pairing.
type Result struct {
	DeviceID string
	Sent     bool
	Skipped  string // why nothing was sent, if so
	Err      error
}

// WakeForCard is called when a card starts waiting for the owner. It returns
// one Result per pairing and never blocks past ctx. Callers run it off the
// approval path (a goroutine); a failure must never block or fail the card.
func (n *Notifier) WakeForCard(ctx context.Context, cardID string, pairings []Pairing) []Result {
	now := time.Now
	if n.Now != nil {
		now = n.Now
	}
	gap := n.MinGap
	if gap == 0 {
		gap = 10 * time.Second
	}
	var out []Result
	if n.Enabled != nil && !n.Enabled() {
		for _, p := range pairings {
			out = append(out, Result{DeviceID: p.DeviceID, Skipped: "disabled"})
		}
		return out
	}
	c := n.Client
	if c == nil {
		c = &Client{}
	}
	for _, p := range pairings {
		r := Result{DeviceID: p.DeviceID}
		if !p.Ready() {
			r.Skipped = "no relay info"
			out = append(out, r)
			continue
		}
		t := now()
		n.mu.Lock()
		if n.cards == nil {
			n.cards, n.lastWake = map[string]time.Time{}, map[string]time.Time{}
		}
		key := cardID + "\x00" + p.DeviceID
		switch {
		case !n.cards[key].IsZero():
			r.Skipped = "card already woken"
		case t.Sub(n.lastWake[p.DeviceID]) < gap:
			r.Skipped = "debounced"
		default:
			n.prune(t)
			n.cards[key], n.lastWake[p.DeviceID] = t, t
		}
		n.mu.Unlock()
		if r.Skipped == "" {
			if err := c.Wake(ctx, p); err != nil {
				r.Err = err
			} else {
				r.Sent = true
			}
		}
		out = append(out, r)
	}
	return out
}

// prune drops old card records. Caller holds mu.
func (n *Notifier) prune(t time.Time) {
	if len(n.cards) < maxCards {
		return
	}
	for k, at := range n.cards {
		if t.Sub(at) > cardTTL {
			delete(n.cards, k)
		}
	}
	if len(n.cards) >= maxCards { // still full: start over rather than grow
		n.cards = map[string]time.Time{}
	}
}
