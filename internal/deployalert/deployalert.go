// Package deployalert finds NEW failed deploy receipts, once per receipt.
//
// Trigger (owner decision 2026-11-04): a failed deploy is one of the few things
// allowed to interrupt, but it had no signal of its own (it only surfaced as a
// generic attention entry). The durable signal already exists: `commandem
// deploy` appends one receipt per attempt to deploys.jsonl with `ok`.
//
// ONCE PER CHANNEL, SURVIVING RESTARTS. Consumers (the app's stream, `notify`,
// `daemon --notify`, web push) do not keep their own memory. They claim a
// receipt against a persisted cursor (deploy_alerts.json) per CHANNEL
// ("desktop", "phone"), so the app and a notify daemon share ONE desktop alert
// and the phone gets its own, and a restart or binary swap neither loses nor
// repeats a failure. See Claim.
//
// WHAT COUNTS. A receipt with ok=false: the project's deploy_command exited
// nonzero. A FORCED deploy (gate overridden) counts the same way. NOT counted,
// because no receipt is written for them: a `--check` that says not ready, a
// deploy the person declined at the confirm prompt, or one refused by the gate.
// NOT counted, and honestly unknown: a deploy whose command succeeded but whose
// post-deploy monitor checks then failed. That verification result is written
// to monitor state, not to the receipt, so this package cannot see it (a failing
// monitor still raises the normal monitor-down attention reason).
package deployalert

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Receipt is the subset of a deploys.jsonl line this package reads.
type Receipt struct {
	TS          string `json:"ts"`
	Project     string `json:"project"`
	Version     string `json:"version"`
	Environment string `json:"environment,omitempty"`
	OK          bool   `json:"ok"`
	Forced      bool   `json:"forced"`
}

// Key is the receipt's identity for once-only alerting.
func (r Receipt) Key() string { return r.Project + "|" + r.Environment + "|" + r.TS }

// Read returns the receipts in deploys.jsonl, oldest first. Tolerant: a missing
// file is empty and malformed lines are skipped.
func Read() []Receipt { return Parse(readFile()) }

func readFile() []byte {
	data, err := os.ReadFile(support.Path("deploys.jsonl"))
	if err != nil {
		return nil
	}
	return data
}

// Parse decodes receipt lines.
func Parse(data []byte) []Receipt {
	var out []Receipt
	for _, line := range store.SplitLines(data) {
		var r Receipt
		if json.Unmarshal(line, &r) != nil || r.Project == "" || r.TS == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Channels. One alert per receipt per channel.
const (
	ChannelDesktop = "desktop"
	ChannelPhone   = "phone"
)

// CatchUpWindow is how far back a failure that happened while no consumer was
// running is still announced on the next start. Older ones stay quiet.
const CatchUpWindow = 24 * time.Hour

const (
	cursorFile          = "deploy_alerts.json"
	cursorSchemaVersion = 1
	claimedRetention    = 48 * time.Hour
)

// cursor is the persisted claim state. channels[channel] holds the moment the
// channel's cursor was created (Baseline: a fresh install baselines to now, so
// history never alerts) and, per project, the receipts already claimed.
type cursor struct {
	SchemaVersion int                       `json:"schema_version"`
	Channels      map[string]*channelCursor `json:"channels"`
}

type channelCursor struct {
	Baseline string                       `json:"baseline"`
	Claimed  map[string]map[string]string `json:"claimed,omitempty"` // project -> receipt key -> receipt ts
}

// ErrNewerCursor is returned when deploy_alerts.json was written by a newer
// binary. Nothing is claimed and nothing is rewritten.
var ErrNewerCursor = errors.New("deploy_alerts.json was written by a newer commandem; not claiming deploy alerts")

// Claim atomically claims, for channel, every failed receipt that has not been
// claimed on that channel. A failure alerts when it is unclaimed, occurred at or
// after the channel's baseline, and is within CatchUpWindow of now. The first
// call for a channel creates its baseline at now and returns nothing, so an
// existing history stays quiet. Concurrent consumers serialize on a file lock;
// exactly one of them receives a given receipt. A corrupt cursor is quarantined
// and treated as absent (it re-baselines to now rather than re-alerting
// history).
func Claim(channel string, rs []Receipt, now time.Time) ([]Receipt, error) {
	path := support.Path(cursorFile)
	var out []Receipt
	var innerErr error
	err := store.WithLock(path, func() error {
		cur := loadCursor(path)
		if cur.SchemaVersion > cursorSchemaVersion {
			innerErr = ErrNewerCursor
			return nil
		}
		cur.SchemaVersion = cursorSchemaVersion
		ch := cur.Channels[channel]
		fresh := ch == nil
		if fresh {
			ch = &channelCursor{Baseline: now.UTC().Format(time.RFC3339Nano)}
			cur.Channels[channel] = ch
		}
		base, _ := time.Parse(time.RFC3339Nano, ch.Baseline)
		base = base.Truncate(time.Second) // receipts carry second precision
		dirty := fresh
		for _, r := range rs {
			if r.OK {
				continue
			}
			ts, ok := parseTS(r.TS)
			if !ok || ts.Before(base) || now.Sub(ts) > CatchUpWindow {
				continue
			}
			proj := ch.Claimed[r.Project]
			if _, done := proj[r.Key()]; done {
				continue
			}
			if ch.Claimed == nil {
				ch.Claimed = map[string]map[string]string{}
			}
			if ch.Claimed[r.Project] == nil {
				ch.Claimed[r.Project] = map[string]string{}
			}
			ch.Claimed[r.Project][r.Key()] = r.TS
			out = append(out, r)
			dirty = true
		}
		if prune(ch, now) {
			dirty = true
		}
		if !dirty {
			return nil
		}
		b, err := json.Marshal(cur)
		if err != nil {
			innerErr = err
			out = nil
			return nil
		}
		if err := store.WriteAtomic(path, b, 0o644); err != nil {
			// Not persisted: do not alert, or a retry would alert twice.
			innerErr = err
			out = nil
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, innerErr
}

// Release gives a claimed receipt back to channel, for a consumer whose send
// failed, so the next poll retries it. AT-MOST-ONCE otherwise: a claim is
// persisted BEFORE the banner is sent, so a crash between claim and send loses
// that alert (accepted: the failure stays in deploys.jsonl and the activity
// feed, and doubling is worse). Only an ordinary send error is releasable.
func Release(channel string, r Receipt) error {
	path := support.Path(cursorFile)
	var werr error
	err := store.WithLock(path, func() error {
		cur := loadCursor(path)
		if cur.SchemaVersion > cursorSchemaVersion {
			werr = ErrNewerCursor
			return nil
		}
		ch := cur.Channels[channel]
		if ch == nil || ch.Claimed[r.Project] == nil {
			return nil
		}
		if _, ok := ch.Claimed[r.Project][r.Key()]; !ok {
			return nil
		}
		delete(ch.Claimed[r.Project], r.Key())
		b, err := json.Marshal(cur)
		if err != nil {
			werr = err
			return nil
		}
		werr = store.WriteAtomic(path, b, 0o644)
		return nil
	})
	if err != nil {
		return err
	}
	return werr
}

// Forget drops the cached file stat so the next Next re-reads deploys.jsonl
// (used after Release).
func (p *Poller) Forget() { p.polled = false; p.size = 0; p.mod = time.Time{} }

func loadCursor(path string) cursor {
	empty := cursor{SchemaVersion: cursorSchemaVersion, Channels: map[string]*channelCursor{}}
	data, err := os.ReadFile(path)
	if err != nil {
		return empty
	}
	var c cursor
	if json.Unmarshal(data, &c) != nil {
		_, _ = store.QuarantineCorrupt(path)
		return empty
	}
	if c.Channels == nil {
		c.Channels = map[string]*channelCursor{}
	}
	return c
}

// prune drops claims older than the retention; they can no longer re-alert
// because CatchUpWindow is shorter.
func prune(ch *channelCursor, now time.Time) bool {
	changed := false
	for proj, m := range ch.Claimed {
		for k, ts := range m {
			if t, ok := parseTS(ts); ok && now.Sub(t) > claimedRetention {
				delete(m, k)
				changed = true
			}
		}
		if len(m) == 0 {
			delete(ch.Claimed, proj)
			changed = true
		}
	}
	return changed
}

func parseTS(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// Poller is a consumer's handle: it avoids re-reading deploys.jsonl on a tick
// when the file's size and mtime are unchanged since the last poll.
type Poller struct {
	Channel string
	size    int64
	mod     time.Time
	polled  bool
}

// Next returns the failed receipts this channel has not yet announced. It
// returns nothing, without reading the file, when deploys.jsonl is unchanged
// since the previous call. The first call always reads (catch-up).
func (p *Poller) Next(now time.Time) []Receipt {
	path := support.Path("deploys.jsonl")
	fi, err := os.Stat(path)
	if err != nil {
		if !p.polled {
			// No deploys yet: still create the channel baseline so the first
			// failure ever recorded afterwards alerts.
			if _, cerr := Claim(p.Channel, nil, now); cerr != nil {
				return nil
			}
			p.polled = true
		}
		return nil
	}
	if p.polled && fi.Size() == p.size && fi.ModTime().Equal(p.mod) {
		return nil
	}
	rs := Parse(readFile())
	got, cerr := Claim(p.Channel, rs, now)
	if cerr != nil {
		// Leave the stat stale so the next tick retries the claim.
		return nil
	}
	p.size, p.mod, p.polled = fi.Size(), fi.ModTime(), true
	return got
}
