package admiral

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Wake outcomes (roadmap 1305.12, Raise the grade): whoever handles a Lookout
// wake marks it acted on or dismissed, so the Lookout's false-positive rate is
// computed from records instead of proxied from wake counts. Append-only; the
// latest outcome for a wake wins, so a correction is a new line.
const (
	wakeOutcomesFileName = "wake_outcomes.jsonl"

	OutcomeActed     = "acted"
	OutcomeDismissed = "dismissed"
)

// WakeOutcome is one line of wake_outcomes.jsonl (v 1, additive).
type WakeOutcome struct {
	V       int       `json:"v"`
	Seq     int       `json:"seq"`
	Outcome string    `json:"outcome"` // acted | dismissed
	By      string    `json:"by"`      // lane key, session or "owner"
	At      time.Time `json:"at"`
}

// RecordWakeOutcome appends one outcome for an existing wake. newestSeq is
// the watch's newest wake number; a wake that does not exist yet is refused.
func RecordWakeOutcome(dir string, o WakeOutcome, newestSeq int, now time.Time) error {
	if o.Outcome != OutcomeActed && o.Outcome != OutcomeDismissed {
		return fmt.Errorf("outcome must be %s or %s, got %q", OutcomeActed, OutcomeDismissed, o.Outcome)
	}
	if o.Seq <= 0 || o.Seq > newestSeq {
		return fmt.Errorf("wake %d does not exist (newest is %d)", o.Seq, newestSeq)
	}
	o.V, o.At = 1, now.UTC()
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return store.AppendLine(filepath.Join(dir, wakeOutcomesFileName), b, 0o600)
}

// ReadWakeOutcomes returns every readable outcome line in file order. A torn
// or unparsable line is skipped.
func ReadWakeOutcomes(dir string) ([]WakeOutcome, error) {
	f, err := os.Open(filepath.Join(dir, wakeOutcomesFileName))
	if os.IsNotExist(err) {
		return []WakeOutcome{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []WakeOutcome{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var o WakeOutcome
		if json.Unmarshal(sc.Bytes(), &o) == nil && o.Seq > 0 {
			out = append(out, o)
		}
	}
	return out, sc.Err()
}

// FalsePositiveRate counts, over wakes with a recorded outcome (latest per
// wake), how many were dismissed and how many were resolved at all.
func FalsePositiveRate(outcomes []WakeOutcome) (dismissed, resolved int) {
	latest := map[int]string{}
	for _, o := range outcomes {
		latest[o.Seq] = o.Outcome
	}
	for _, outcome := range latest {
		resolved++
		if outcome == OutcomeDismissed {
			dismissed++
		}
	}
	return dismissed, resolved
}
