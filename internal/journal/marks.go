package journal

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

type RunMark struct {
	Project            string     `json:"project"`
	RunID              string     `json:"run_id"`
	SeenAt             *time.Time `json:"seen_at,omitempty"`
	DismissedAt        *time.Time `json:"dismissed_at,omitempty"`
	Reason             string     `json:"reason,omitempty"`
	Confirmed          bool       `json:"confirmed"`
	Label              string     `json:"label"`
	SeenConfirmed      bool       `json:"seen_confirmed"`
	DismissedConfirmed bool       `json:"dismissed_confirmed"`
}
type FailureRef struct {
	Project, RunID string
	EndedAt        time.Time
}
type RunMarkKey struct{ Project, RunID string }

func (j *Journal) RunMarks() (map[string]RunMark, time.Time, ScanStats, error) {
	marks, b, st, err := j.runMarks(nil)
	out := map[string]RunMark{}
	ambiguous := map[string]bool{}
	var malformed projectionErrors
	for _, m := range marks {
		if old, ok := out[m.RunID]; ok && old.Project != m.Project {
			delete(out, m.RunID)
			ambiguous[m.RunID] = true
			malformed.add(Ref{}, "run id is ambiguous across projects")
			continue
		}
		if !ambiguous[m.RunID] {
			out[m.RunID] = m
		}
	}
	return out, b, st, errors.Join(err, malformed.err())
}

// RunMarksForFailures validates exact project/run/end BEFORE typed idempotency.
// A prior or wrong-project act remains recorded history but cannot fold a failure.
func (j *Journal) RunMarksForFailures(failures []FailureRef) (map[RunMarkKey]RunMark, time.Time, ScanStats, error) {
	contexts := map[RunMarkKey]time.Time{}
	for _, f := range failures {
		if f.Project != "" && f.RunID != "" && !f.EndedAt.IsZero() {
			contexts[RunMarkKey{f.Project, f.RunID}] = f.EndedAt
		}
	}
	return j.runMarks(contexts)
}
func (j *Journal) runMarks(contexts map[RunMarkKey]time.Time) (map[RunMarkKey]RunMark, time.Time, ScanStats, error) {
	r, sourceErr := j.collectReadSnapshot(scanOptions{Types: map[string]bool{OwnerSeen: true, OwnerDismissed: true}, RawCandidates: true})
	out := map[RunMarkKey]RunMark{}
	var malformed projectionErrors
	eligible := r.Rows[:0]
	for _, row := range r.Rows {
		e := row.Event
		if e.V != Version || (e.Type != OwnerSeen && e.Type != OwnerDismissed) {
			continue
		}
		if e.Subject.Project == "" || e.Subject.Run == "" || e.TS.IsZero() {
			malformed.add(row.Ref, "run mark metadata is incomplete")
			continue
		}
		if _, err := markReason(e.Payload); err != nil {
			malformed.add(row.Ref, "run mark payload is not a bounded content-free reason")
			continue
		}
		if contexts != nil {
			ended, ok := contexts[RunMarkKey{e.Subject.Project, e.Subject.Run}]
			if !ok || ended.IsZero() || e.TS.Before(ended) {
				continue
			}
		}
		eligible = append(eligible, row)
	}
	winners, duplicates := typedWinners(eligible, Confirmed)
	r.Stats.Duplicates = duplicates
	r.Stats.Events = len(winners)
	for _, row := range winners {
		e := row.Event
		key := RunMarkKey{e.Subject.Project, e.Subject.Run}
		m := out[key]
		m.Project = key.Project
		m.RunID = key.RunID
		reason, _ := markReason(e.Payload)
		at := e.TS
		if e.Type == OwnerSeen && (m.SeenAt == nil || Confirmed(e) && !m.SeenConfirmed) {
			m.SeenAt = &at
			m.SeenConfirmed = Confirmed(e)
			if m.DismissedAt == nil {
				m.Reason = reason
			}
		}
		if e.Type == OwnerDismissed && (m.DismissedAt == nil || Confirmed(e) && !m.DismissedConfirmed) {
			m.DismissedAt = &at
			m.DismissedConfirmed = Confirmed(e)
			m.Reason = reason
		}
		m.Confirmed = m.SeenConfirmed || m.DismissedConfirmed
		m.Label = runMarkLabel(m)
		out[key] = m
	}
	return out, r.Birth.EnabledAt, r.Stats, errors.Join(sourceErr, malformed.err())
}
func markReason(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if len(raw) > 4096 {
		return "", fmt.Errorf("mark payload exceeds bound")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil || len(fields) > 1 {
		return "", fmt.Errorf("invalid mark payload")
	}
	var reason string
	for key, value := range fields {
		if key != "reason" || json.Unmarshal(value, &reason) != nil {
			return "", fmt.Errorf("unsupported mark content")
		}
	}
	if utf8.RuneCountInString(reason) > 200 {
		return "", fmt.Errorf("mark reason exceeds bound")
	}
	reason, _ = secrets.Redact(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return "", fmt.Errorf("redacted mark reason exceeds bound")
	}
	return reason, nil
}
func runMarkLabel(m RunMark) string {
	if !m.Confirmed {
		if m.DismissedAt != nil && m.SeenAt != nil {
			return "seen and dismissed (not confirmed)"
		}
		if m.DismissedAt != nil {
			return "dismissed (not confirmed)"
		}
		return "seen (not confirmed)"
	}
	labels := []string{}
	if m.SeenAt != nil {
		label := "seen"
		if !m.SeenConfirmed {
			label += " (not confirmed)"
		}
		labels = append(labels, label)
	}
	if m.DismissedAt != nil {
		label := "dismissed"
		if !m.DismissedConfirmed {
			label += " (not confirmed)"
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, "; ")
}

type projectionErrors struct {
	count   int
	samples []string
}

const maxProjectionErrorSamples = 4

func (p *projectionErrors) add(ref Ref, reason string) {
	p.count++
	if len(p.samples) < maxProjectionErrorSamples {
		p.samples = append(p.samples, fmt.Sprintf("%s:%d: %s", ref.Segment, ref.Offset, reason))
	}
}
func (p *projectionErrors) err() error {
	if p.count == 0 {
		return nil
	}
	return fmt.Errorf("journal projection: %d malformed record(s); first %d: %s", p.count, len(p.samples), strings.Join(p.samples, "; "))
}
