package admiral

// Lookout is the always-on deterministic watcher. One Tick reads the sources,
// evaluates the triggers (internal/rules), updates state.json and appends at
// most one coalesced wake to wakes.jsonl. It makes no model calls. Delivery of
// wakes to the Admiral tab is a later slice; wakes.jsonl is the seam.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
)

// TickEvery is the daemon's tick period.
const TickEvery = 60 * time.Second

var triggerRE = regexp.MustCompile(`^T([1-9]|1[0-3])$`)

// ValidTrigger reports whether s names a Lookout trigger.
func ValidTrigger(s string) bool {
	return triggerRE.MatchString(s) || s == rules.TriggerRegressedAfterPass || s == rules.TriggerDoneWithoutReceipt || s == rules.TriggerIdleLaneReadyWork || s == rules.TriggerCLIBehind
}

// Watch is the Lookout. Sources and Now are injected for tests.
type Watch struct {
	Dir     string
	Sources func() Sources
	Now     func() time.Time
	// Relay sends answered owner steps back to the lanes that raised them. It
	// runs at the start of each tick, best effort, so an answer the app did not
	// relay is retried and T11 reads fresh delivery records. Nil is skipped.
	Relay func()
	// Nudge sends the banner's Continue line to idle lanes that have ready
	// work, at most once per NudgeEvery per lane. Best effort, skipped while the
	// watch is paused. Nil is skipped.
	Nudge func()
	// ReconcileSquadrons closes boards whose work is settled, best effort.
	ReconcileSquadrons func()
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Watch) lockPath() string { return filepath.Join(w.Dir, stateFileName) }

// TickResult says what one tick did.
type TickResult struct {
	At          time.Time    `json:"at"`
	State       string       `json:"state"`
	Skipped     bool         `json:"skipped"`
	HeavySkip   bool         `json:"heavy_skipped"`
	SkipReason  string       `json:"skip_reason,omitempty"`
	Quarantined bool         `json:"state_quarantined,omitempty"`
	Firing      int          `json:"firing"`
	Wake        *WakeRecord  `json:"wake"`
	Alert       *AlertResult `json:"alert,omitempty"`
}

// AlertResult records that the frequency alert became active. The legacy
// delivery fields remain in tick JSON for existing readers.
type AlertResult struct {
	Title     string `json:"title"`
	OwnerStep bool   `json:"owner_step"`
	Notified  bool   `json:"notified"`
	Error     string `json:"error,omitempty"`
}

// Tick runs one evaluation under the state lock.
func (w *Watch) Tick() (TickResult, error) {
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		return TickResult{}, err
	}
	if w.Relay != nil {
		w.Relay()
	}
	if w.Nudge != nil {
		if st, _, lerr := LoadState(w.Dir, false); lerr == nil && st.State != StatePaused {
			w.Nudge()
		}
	}
	var res TickResult
	var tickErr error
	err := store.WithLock(w.lockPath(), func() error {
		res, tickErr = w.tickLocked()
		return tickErr
	})
	if err != nil {
		return res, err
	}
	return res, nil
}

// reconcile folds a crash between "append wake" and "write state" back in:
// any wake in the file above state.Seq marks its escalations as woken, so a
// restart never wakes the same escalation twice.
func (w *Watch) reconcile(st *StateFile) {
	ws, err := ReadWakes(w.Dir, st.Seq)
	if err != nil {
		return
	}
	for _, rec := range ws {
		if rec.Seq > st.Seq {
			st.Seq = rec.Seq
		}
		at := rec.At
		if st.LastWakeAt == nil || at.After(*st.LastWakeAt) {
			st.LastWakeAt = &at
		}
		var trigs []string
		for _, e := range rec.Escalations {
			trigs = append(trigs, e.Trigger)
			o, ok := st.Open[e.ID]
			if !ok {
				o = OpenEsc{FirstSeen: rec.At, Trigger: e.Trigger}
			}
			if o.WakeSeq == 0 {
				o.WakeSeq = rec.Seq
			}
			st.Open[e.ID] = o
		}
		st.Wakes = append(st.Wakes, WakeStamp{Seq: rec.Seq, At: rec.At, Triggers: trigs})
	}
}

func (w *Watch) tickLocked() (TickResult, error) {
	now := w.now().UTC()
	st, quarantined, err := LoadState(w.Dir, true)
	if err != nil {
		return TickResult{}, err
	}
	w.reconcile(&st)
	started := time.Now()
	res := TickResult{At: now, State: st.State, Quarantined: quarantined}

	src := w.Sources()
	src.SupportDir = "" // the watch owns the state file; Gather must not re-read it
	// Read load once, up front: it decides how much of the tick runs.
	var loadPC float64
	var loadErr error
	if src.Load != nil {
		var heavyBusy int
		loadPC, heavyBusy, loadErr = src.Load()
		l, h, e := loadPC, heavyBusy, loadErr
		src.Load = func() (float64, int, error) { return l, h, e }
	}
	if src.Slots != nil {
		st.BuildSlots = src.Slots()
	}
	t := now
	st.LastTick = &t
	if loadErr == nil && loadPC > LoadSkipLine {
		res.Skipped = true
		res.SkipReason = fmt.Sprintf("load %.1f per core is over %.1f; tick skipped", loadPC, LoadSkipLine)
		st.LastSkip = &Skip{At: now, Whole: true, LoadPerCore: loadPC, Reason: res.SkipReason}
		return res, saveState(w.Dir, st)
	}
	if loadErr == nil && loadPC > LoadHeavyLine {
		res.HeavySkip = true
		res.SkipReason = fmt.Sprintf("load %.1f per core is over %.1f; heavy reads (verifier) skipped", loadPC, LoadHeavyLine)
		st.LastSkip = &Skip{At: now, LoadPerCore: loadPC, Reason: res.SkipReason}
		src.Verifier = nil
		u := map[string]string{}
		for k, v := range src.Unavailable {
			u[k] = v
		}
		u["verifier"] = "skipped: " + res.SkipReason
		src.Unavailable = u
	}

	if !res.HeavySkip && st.State != StatePaused && w.ReconcileSquadrons != nil {
		w.ReconcileSquadrons()
	}
	var observed []rules.AdmSquadron
	squadrons := src.Squadrons
	if squadrons != nil {
		src.Squadrons = func() ([]rules.AdmSquadron, error) {
			rows, err := squadrons()
			if err == nil {
				observed = rows
			}
			return rows, err
		}
	}
	status := Gather(src)
	// Expire mutes, then drop muted triggers from the firing set.
	for tr, until := range st.Mutes {
		if !until.After(now) {
			delete(st.Mutes, tr)
		}
	}
	var firing []Escalation
	for _, e := range status.Escalations {
		if _, muted := st.Mutes[e.Trigger]; !muted {
			firing = append(firing, e)
		}
	}
	res.Firing = len(firing)

	// Open set: an id that keeps firing is one escalation, not one per tick.
	cur := map[string]bool{}
	for _, e := range firing {
		cur[e.ID] = true
		if _, ok := st.Open[e.ID]; !ok {
			if c, was := st.Closed[e.ID]; was && now.Sub(c.ClosedAt) < ReopenGrace {
				// The same condition flapped: keep its wake, do not wake again.
				st.Open[e.ID] = OpenEsc{FirstSeen: c.FirstSeen, Trigger: c.Trigger, WakeSeq: c.WakeSeq}
			} else {
				st.Open[e.ID] = OpenEsc{FirstSeen: now, Trigger: e.Trigger}
			}
			delete(st.Closed, e.ID)
		}
	}
	for id, o := range st.Open {
		if !cur[id] {
			if o.WakeSeq > 0 { // remember a woken one; an unwoken one has nothing to dedupe
				st.Closed[id] = ClosedEsc{FirstSeen: o.FirstSeen, Trigger: o.Trigger, WakeSeq: o.WakeSeq, ClosedAt: now}
			}
			delete(st.Open, id)
		}
	}
	for id, c := range st.Closed {
		if now.Sub(c.ClosedAt) >= ReopenGrace {
			delete(st.Closed, id)
		}
	}

	var pending []Escalation
	for _, e := range firing {
		if st.Open[e.ID].WakeSeq == 0 {
			pending = append(pending, e)
		}
	}

	st.NextWake = nil
	if len(pending) > 0 && st.State != StatePaused {
		pending = w.triagePending(pending, st.Open, now, src.LaneLiveMinutes, observed, squadrons)
	}
	if len(pending) > 0 && st.State != StatePaused {
		gap := st.MinGap()
		if st.LastWakeAt != nil && now.Sub(*st.LastWakeAt) < gap {
			nw := st.LastWakeAt.Add(gap)
			st.NextWake = &nw
		} else {
			rec := WakeRecord{V: 1, Seq: st.Seq + 1, At: now, Escalations: pending, Coalesced: len(pending)}
			for _, e := range pending {
				if notes := RelatedNotes(e, relatedNoteLimit); len(notes) > 0 {
					if rec.Related == nil {
						rec.Related = map[string][]RelatedNote{}
					}
					rec.Related[e.ID] = notes
				}
			}
			if err := appendWake(w.Dir, rec); err != nil {
				return res, err
			}
			st.Seq = rec.Seq
			la := now
			st.LastWakeAt = &la
			var trigs []string
			for _, e := range pending {
				o := st.Open[e.ID]
				o.WakeSeq = rec.Seq
				st.Open[e.ID] = o
				trigs = append(trigs, e.Trigger)
			}
			st.Wakes = append(st.Wakes, WakeStamp{Seq: rec.Seq, At: now, Triggers: trigs})
			res.Wake = &rec
		}
	}
	// Keep a day of wake history.
	kept := st.Wakes[:0]
	for _, s := range st.Wakes {
		if now.Sub(s.At) < 24*time.Hour {
			kept = append(kept, s)
		}
	}
	st.Wakes = kept

	const frequencyKey = "wake-frequency"
	if alert := WakeFrequencyObservation(st, now); alert == nil {
		delete(st.AlertedAt, frequencyKey)
	} else if _, active := st.AlertedAt[frequencyKey]; !active {
		res.Alert = &AlertResult{Title: alert.Title}
		st.AlertedAt[frequencyKey] = now
	}
	st.LastAlertErr = ""
	res.State = st.State
	st.TickMillis = time.Since(started).Milliseconds()
	return res, saveState(w.Dir, st)
}

// Run ticks every `every` until ctx ends. The first tick runs at once. A tick
// error is reported through onErr and never stops the loop, except a
// newer-schema state file, which ends it (this build must not write it).
func (w *Watch) Run(ctx context.Context, every time.Duration, onTick func(TickResult), onErr func(error)) error {
	if every <= 0 {
		every = TickEvery
	}
	tk := time.NewTicker(every)
	defer tk.Stop()
	for {
		res, err := w.Tick()
		if err != nil {
			if errors.Is(err, ErrNewerSchema) {
				return err
			}
			if onErr != nil {
				onErr(err)
			}
		} else if onTick != nil {
			onTick(res)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tk.C:
		}
	}
}

// Undelivered returns the wakes the delivery cursor has not passed.
func (w *Watch) Undelivered() ([]WakeRecord, error) {
	st, _, err := LoadState(w.Dir, false)
	if err != nil {
		return nil, err
	}
	return ReadWakes(w.Dir, st.DeliveredSeq)
}

// Deliver hands each undelivered wake to fn in order and advances the cursor
// after each success, so a restart replays only what fn did not accept.
func (w *Watch) Deliver(fn func(WakeRecord) error) (int, error) {
	n, last := 0, 0
	for {
		ws, err := w.Undelivered()
		if err != nil || len(ws) == 0 {
			return n, err
		}
		if ws[0].Seq <= last {
			return n, fmt.Errorf("delivery cursor did not advance past wake %d", last)
		}
		last = ws[0].Seq
		if err := fn(ws[0]); err != nil {
			return n, err
		}
		if err := w.MarkDelivered(ws[0].Seq); err != nil {
			return n, err
		}
		n++
	}
}

// MarkDelivered moves the delivery cursor forward (never back).
func (w *Watch) MarkDelivered(seq int) error {
	return w.update(func(st *StateFile, _ time.Time) error {
		if seq > st.DeliveredSeq {
			st.DeliveredSeq = seq
		}
		return nil
	})
}

// Ack records that wake seq was accepted by the Admiral's chat. Unlike
// MarkDelivered it refuses a cursor that would go back, or pass the newest
// wake, so a stale or wrong caller cannot lose or invent a delivery. Acking
// the current cursor again is a no-op. It returns the cursor after the call.
func (w *Watch) Ack(seq int) (int, error) {
	var cur int
	err := w.update(func(st *StateFile, _ time.Time) error {
		cur = st.DeliveredSeq
		if seq < st.DeliveredSeq {
			return fmt.Errorf("wake %d is behind the delivery cursor (%d); the cursor never goes back", seq, st.DeliveredSeq)
		}
		if seq > st.Seq {
			return fmt.Errorf("wake %d does not exist yet (newest is %d)", seq, st.Seq)
		}
		st.DeliveredSeq = seq
		cur = seq
		return nil
	})
	return cur, err
}

// DeliverSwitch is what the app reads to decide whether to deliver: the
// watch state, the owner's switch, and the cursor against the newest wake.
type DeliverSwitch struct {
	On           bool   `json:"on"`
	State        string `json:"state"`
	Seq          int    `json:"seq"`
	DeliveredSeq int    `json:"delivered_seq"`
}

// DeliverState reads the switch without writing.
func (w *Watch) DeliverState() (DeliverSwitch, error) {
	st, _, err := LoadState(w.Dir, false)
	if err != nil {
		return DeliverSwitch{}, err
	}
	return DeliverSwitch{On: !st.DeliverOff, State: st.State, Seq: st.Seq, DeliveredSeq: st.DeliveredSeq}, nil
}

// SetDeliver turns app delivery of wakes on or off.
func (w *Watch) SetDeliver(on bool) error {
	return w.update(func(st *StateFile, _ time.Time) error { st.DeliverOff = !on; return nil })
}

// update is a locked read-modify-write of the state file for the verbs.
func (w *Watch) update(edit func(*StateFile, time.Time) error) error {
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		return err
	}
	return store.WithLock(w.lockPath(), func() error {
		st, _, err := LoadState(w.Dir, true)
		if err != nil {
			return err
		}
		if err := edit(&st, w.now().UTC()); err != nil {
			return err
		}
		return saveState(w.Dir, st)
	})
}

// Pause stops wakes. Escalations keep being tracked, so resuming wakes for
// whatever is still firing.
func (w *Watch) Pause() error {
	return w.update(func(st *StateFile, _ time.Time) error { st.State = StatePaused; return nil })
}

// Resume restarts wakes.
func (w *Watch) Resume() error {
	return w.update(func(st *StateFile, _ time.Time) error { st.State = StateWatching; return nil })
}

// MaxMute bounds a mute so it cannot silently become permanent.
const MaxMute = 30 * 24 * time.Hour

// Mute silences one trigger for d.
func (w *Watch) Mute(trigger string, d time.Duration) (time.Time, error) {
	if !ValidTrigger(trigger) {
		return time.Time{}, fmt.Errorf("unknown trigger %q (T1 to T13, %s, %s or %s)", trigger, rules.TriggerRegressedAfterPass, rules.TriggerDoneWithoutReceipt, rules.TriggerIdleLaneReadyWork)
	}
	if d <= 0 || d > MaxMute {
		return time.Time{}, fmt.Errorf("--for must be between 1s and %s", MaxMute)
	}
	var until time.Time
	err := w.update(func(st *StateFile, now time.Time) error {
		until = now.Add(d)
		st.Mutes[trigger] = until
		return nil
	})
	return until, err
}

// WakesText renders wakes for the terminal.
func WakesText(ws []WakeRecord) string {
	if len(ws) == 0 {
		return "no wakes\n"
	}
	var b strings.Builder
	for _, w := range ws {
		fmt.Fprintf(&b, "wake %d at %s: %d escalation(s)\n", w.Seq, w.At.Local().Format(time.RFC3339), len(w.Escalations))
		for _, e := range w.Escalations {
			fmt.Fprintf(&b, "  %s L%d %s %s: %s\n", e.Trigger, e.Level, orDash(e.Project), e.Subject, e.Evidence)
			for _, n := range w.Related[e.ID] {
				fmt.Fprintf(&b, "    related note %s (%s): %s\n", n.ID, n.CreatedAt.Format("2006-01-02"), n.Text)
			}
		}
	}
	return b.String()
}

// TickText renders one tick for the terminal.
func TickText(r TickResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: tick at %s, state %s, %d firing\n", Label, r.At.Local().Format(time.RFC3339), r.State, r.Firing)
	if r.SkipReason != "" {
		fmt.Fprintf(&b, "  %s\n", r.SkipReason)
	}
	if r.Quarantined {
		b.WriteString("  state file was unreadable and was moved to state.json.corrupt\n")
	}
	if r.Wake != nil {
		fmt.Fprintf(&b, "  wake %d with %d escalation(s)\n", r.Wake.Seq, r.Wake.Coalesced)
	}
	if r.Alert != nil {
		fmt.Fprintf(&b, "  frequency alert: %s\n", r.Alert.Title)
	}
	return b.String()
}
