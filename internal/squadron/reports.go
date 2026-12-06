package squadron

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Squadron reports (Mission m-fbb93b26). The lead lane hears about a member
// that finished, went stale, never beat, or about the squadron closing, in ONE
// batched receipt per flush, and the Lookout wakes once per receipt. Beats
// never report. State lives in two additive fields on the record: Reported
// (keys already sent, so nothing repeats) and ReportBatches (receipts sent).

// ReportWindow is how long the oldest unreported event waits before a flush
// sends it, so events that land close together share one receipt.
const ReportWindow = 30 * time.Second

const (
	maxReportedKeys    = 200
	maxReportBatches   = 8
	neverBeatThrFactor = 2 // matches the Lookout's stale factor (rules.AdmiralStaleFactor)
)

// Report item kinds.
const (
	ReportDone      = "done"
	ReportStale     = "stale"
	ReportNeverBeat = "never_beat"
	ReportClosed    = "closed"
)

// ReportItem is one event the lead should hear about.
type ReportItem struct {
	Key    string    `json:"key"`
	Kind   string    `json:"kind"`
	Member string    `json:"member,omitempty"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
}

// ReportBatch is one delivered receipt, kept so the Lookout can wake once for it.
type ReportBatch struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Keys  []string  `json:"keys"`
	Lines []string  `json:"lines"`
}

// NeverBeat reports a live member that joined and never beat. A record from
// before FirstBeatAt existed counts as beaten when its heartbeat moved.
func (m Member) NeverBeat() bool {
	return m.Live() && m.FirstBeatAt == nil && !m.HeartbeatAt.After(m.JoinedAt)
}

// PendingReports lists the events not yet reported to the lead, oldest first.
// The lead's own state is never reported to itself.
func PendingReports(s *Squadron, v View, now time.Time) []ReportItem {
	lead := v.CurrentCoordinator
	if lead == "" {
		lead = v.Coordinator
	}
	thr := max(StaleThreshold(v.StaleMinutes), 20*time.Minute)
	sent := map[string]bool{}
	for _, k := range s.Reported {
		sent[k] = true
	}
	var out []ReportItem
	add := func(it ReportItem) {
		if !sent[it.Key] {
			out = append(out, it)
		}
	}
	for _, mv := range v.Members {
		if mv.ID == lead || mv.Dismissed || mv.Status == StatusWaitingBuildSlot {
			continue
		}
		switch {
		case mv.Status == StatusDone:
			at := mv.HeartbeatAt
			if mv.LeftAt != nil {
				at = *mv.LeftAt
			}
			add(ReportItem{Key: fmt.Sprintf("done:%s:%d", mv.ID, at.Unix()), Kind: ReportDone, Member: mv.ID, At: at,
				Text: mv.ID + " is done" + taskSuffix(mv.Member)})
		case mv.Live() && mv.Status != StatusStopped && mv.NeverBeat():
			if neverBeat := max(neverBeatThrFactor*StaleThreshold(v.StaleMinutes), thr); now.Sub(mv.JoinedAt) > neverBeat {
				at := mv.JoinedAt.Add(neverBeat)
				add(ReportItem{Key: fmt.Sprintf("never_beat:%s:%d", mv.ID, mv.JoinedAt.Unix()), Kind: ReportNeverBeat, Member: mv.ID, At: at,
					Text: fmt.Sprintf("%s joined %s ago and never beat%s", mv.ID, roundDur(now.Sub(mv.JoinedAt)), taskSuffix(mv.Member))})
			}
		case mv.Live() && mv.Status != StatusStopped && now.Sub(mv.HeartbeatAt) >= thr && (mv.Staleness == StalenessStale || mv.Staleness == StalenessDead):
			add(ReportItem{Key: fmt.Sprintf("stale:%s:%d", mv.ID, mv.HeartbeatAt.Unix()), Kind: ReportStale, Member: mv.ID, At: mv.HeartbeatAt.Add(thr),
				Text: fmt.Sprintf("%s is %s, silent %s%s", mv.ID, mv.Staleness, roundDur(time.Duration(mv.SilentSeconds)*time.Second), taskSuffix(mv.Member))})
		}
	}
	if s.ClosedAt != nil {
		var neverBeat []string
		for _, mv := range v.Members {
			if mv.ID == lead || mv.Dismissed || mv.StoppedAt == nil || !mv.StoppedAt.Equal(*s.ClosedAt) {
				continue
			}
			if mv.FirstBeatAt == nil && !mv.HeartbeatAt.After(mv.JoinedAt) {
				neverBeat = append(neverBeat, mv.ID)
			}
		}
		sort.Strings(neverBeat)
		stopped := v.Summary.Stopped + v.Summary.Dead - len(neverBeat)
		summary := fmt.Sprintf("squadron closed: %d member(s), %d done, %d stale, %d stopped", v.Summary.Members, v.Summary.Done, v.Summary.Stale, stopped)
		if len(neverBeat) > 0 {
			summary += fmt.Sprintf(", %d never beat (%s)", len(neverBeat), strings.Join(neverBeat, ", "))
		}
		add(ReportItem{Key: "closed", Kind: ReportClosed, At: *s.ClosedAt, Text: summary})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.Before(out[j].At)
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func taskSuffix(m Member) string {
	if m.Task == "" {
		return ""
	}
	return " (" + m.Task + ")"
}

func roundDur(d time.Duration) string {
	if d < time.Minute {
		return d.Round(time.Second).String()
	}
	return d.Round(time.Minute).String()
}

// ReportDue reports whether a flush should send now: a close always flushes,
// otherwise the oldest event must have waited out the window.
func ReportDue(items []ReportItem, now time.Time) bool {
	for _, it := range items {
		if it.Kind == ReportClosed || now.Sub(it.At) >= ReportWindow {
			return true
		}
	}
	return false
}

// RecordReport marks items reported and stores the batch. Call it under the
// store lock, send the receipt, and call UnrecordReport if the send fails.
func (s *Squadron) RecordReport(items []ReportItem, now time.Time) ReportBatch {
	b := ReportBatch{ID: fmt.Sprintf("rb-%x", now.UnixNano()), At: now.UTC()}
	for _, it := range items {
		b.Keys = append(b.Keys, it.Key)
		b.Lines = append(b.Lines, it.Text)
	}
	s.Reported = append(s.Reported, b.Keys...)
	if over := len(s.Reported) - maxReportedKeys; over > 0 {
		s.Reported = append([]string(nil), s.Reported[over:]...)
	}
	s.ReportBatches = append(s.ReportBatches, b)
	if over := len(s.ReportBatches) - maxReportBatches; over > 0 {
		s.ReportBatches = append([]ReportBatch(nil), s.ReportBatches[over:]...)
	}
	return b
}

// UnrecordReport reopens a batch whose delivery failed.
func (s *Squadron) UnrecordReport(id string) {
	var keys map[string]bool
	kept := s.ReportBatches[:0]
	for _, b := range s.ReportBatches {
		if b.ID == id {
			keys = map[string]bool{}
			for _, k := range b.Keys {
				keys[k] = true
			}
			continue
		}
		kept = append(kept, b)
	}
	s.ReportBatches = kept
	if keys == nil {
		return
	}
	rest := s.Reported[:0]
	for _, k := range s.Reported {
		if !keys[k] {
			rest = append(rest, k)
		}
	}
	s.Reported = rest
}

// RenderReport is the one receipt text for a batch.
func RenderReport(s *Squadron, items []ReportItem) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Squadron %s (%s): %d update(s)\n", s.Title, s.ID, len(items))
	for _, it := range items {
		b.WriteString("- " + it.Text + "\n")
	}
	return b.String()
}
