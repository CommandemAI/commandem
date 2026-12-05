// Package attnfeedback keeps the owner's verdicts on the attention flag, a
// local labeled corpus, and replays it through the attention rules.
//
// Two verdicts exist. "false_flag" (Not for me): a turn was flagged as asking
// the owner and the owner says it did not. "missed_ask" (Should have flagged
// me): a turn was not flagged and the owner says it asked. Recording a verdict
// never changes policy: the rules in internal/rules stay deterministic Go that
// no feedback and no model output feeds. The corpus exists so a rule change
// can be graded against what the owner said (see Evaluate and Floor).
//
// Examples are appended to one local JSONL file in the support directory and
// never leave the Mac. Text is secret-redacted before it is written and is
// not stored at all for incognito or strict chats.
package attnfeedback

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// Schema is the line schema. Fields only ever get added.
	Schema = 1
	// FileName lives in the support directory.
	FileName = "attention_feedback.jsonl"

	LabelFalseFlag = "false_flag"
	LabelMissedAsk = "missed_ask"

	PrivacyStandard  = "standard"
	PrivacyIncognito = "incognito"
	PrivacyStrict    = "strict"

	// MaxTextRunes bounds the stored message text: the tail, where the ask is.
	MaxTextRunes = 2000

	// Floor is the minimum replay accuracy a rule change must keep.
	Floor = 0.90
	// AdvisoryBelow: with fewer replayable examples than this the floor is a
	// smoke check, not a statistic (one example moves accuracy by 1/n).
	AdvisoryBelow = 30
)

// Example is one line of the corpus.
type Example struct {
	V              int       `json:"v"`
	At             time.Time `json:"at"`
	TurnID         string    `json:"turn_id"`
	Agent          string    `json:"agent,omitempty"`
	Project        string    `json:"project,omitempty"`
	Rule           string    `json:"rule,omitempty"`
	SourceItemKind string    `json:"source_item_kind,omitempty"`
	Label          string    `json:"label"`
	Text           string    `json:"text,omitempty"`
	TextStored     bool      `json:"text_stored"`
	EndedEarly     bool      `json:"ended_early,omitempty"`
}

// Path is the corpus file under the support directory ("" if unresolved).
func Path() string {
	d := support.Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, FileName)
}

// Record validates, redacts and appends one example to path. privacy is the
// chat's privacy mode; anything but standard stores no text. When the rule is
// empty and text is present it is derived by replaying the text through the
// live rules (so the shell never names a rule).
func Record(path string, ex Example, privacy string, now time.Time) (Example, error) {
	if path == "" {
		return ex, errors.New("cannot resolve the support directory")
	}
	if ex.Label != LabelFalseFlag && ex.Label != LabelMissedAsk {
		return ex, fmt.Errorf("label must be %s or %s", LabelFalseFlag, LabelMissedAsk)
	}
	if strings.TrimSpace(ex.TurnID) == "" {
		return ex, errors.New("a turn id is required")
	}
	if ex.SourceItemKind != "" {
		switch ex.SourceItemKind + "/" + ex.Rule {
		case "stalled/last_ask", "owner_feedback/manual_raise", "unanchored/no_pill", "unknown/unobserved":
		default:
			return ex, errors.New("invalid Needs-you pill provenance")
		}
	}
	raw := ex.Text
	if strings.TrimSpace(ex.Rule) == "" && strings.TrimSpace(raw) != "" {
		if asks, rule := rules.ReplayAsk(raw, ex.EndedEarly); asks {
			ex.Rule = rule
		}
	}
	ex.V = Schema
	ex.At = now.UTC()
	ex.Text, ex.TextStored = "", false
	if privacy == "" || privacy == PrivacyStandard {
		if t := strings.TrimSpace(raw); t != "" {
			red, _ := secrets.Redact(tailRunes(t, MaxTextRunes))
			ex.Text, ex.TextStored = red, true
		}
	}
	b, err := json.Marshal(ex)
	if err != nil {
		return ex, err
	}
	if err := store.AppendLine(path, b, 0o600); err != nil {
		return ex, err
	}
	return ex, nil
}

func tailRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}

// Load reads every readable example; a malformed line is skipped, never
// repaired. A missing file is an empty corpus.
func Load(path string) ([]Example, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Example
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ex Example
		if json.Unmarshal([]byte(line), &ex) != nil || ex.TurnID == "" {
			continue
		}
		if ex.Label != LabelFalseFlag && ex.Label != LabelMissedAsk {
			continue
		}
		out = append(out, ex)
	}
	return out, sc.Err()
}

// WeekCount is the number of distinct turns of one label in a week for a rule.
type WeekCount struct {
	Week  string `json:"week"` // Monday of the week, UTC, YYYY-MM-DD
	Rule  string `json:"rule"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// WeekStart is the Monday (UTC) of t's week.
func WeekStart(t time.Time) time.Time {
	t = t.UTC()
	d := t.Truncate(24 * time.Hour)
	off := (int(d.Weekday()) + 6) % 7
	return d.AddDate(0, 0, -off)
}

// Weekly counts distinct (turn, label) verdicts per week and rule over the
// last `weeks` weeks including this one, for one label ("" = both). Rows are
// ordered newest week first, then rule.
func Weekly(examples []Example, now time.Time, weeks int, label string) []WeekCount {
	if weeks < 1 {
		weeks = 1
	}
	oldest := WeekStart(now).AddDate(0, 0, -7*(weeks-1))
	type key struct{ week, rule, label string }
	seen := map[string]bool{}
	counts := map[key]int{}
	for _, ex := range examples {
		if label != "" && ex.Label != label {
			continue
		}
		if ex.At.Before(oldest) || ex.At.After(now) {
			continue
		}
		id := ex.Label + "\x00" + ex.TurnID
		if seen[id] {
			continue
		}
		seen[id] = true
		rule := ex.Rule
		if rule == "" {
			rule = "unknown"
		}
		counts[key{WeekStart(ex.At).Format("2006-01-02"), rule, ex.Label}]++
	}
	out := make([]WeekCount, 0, len(counts))
	for k, n := range counts {
		out = append(out, WeekCount{Week: k.week, Rule: k.rule, Label: k.label, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Week != out[j].Week {
			return out[i].Week > out[j].Week
		}
		if out[i].Rule != out[j].Rule {
			return out[i].Rule < out[j].Rule
		}
		return out[i].Label < out[j].Label
	})
	return out
}

// Miss is one example the live rules classify against the owner's label.
type Miss struct {
	TurnID string `json:"turn_id"`
	Label  string `json:"label"`
	Rule   string `json:"rule,omitempty"`
}

// Result is a replay of a corpus through the live rules.
type Result struct {
	Replayed int     `json:"replayed"` // examples with stored text
	Skipped  int     `json:"skipped"`  // no text (private chat) or bad label
	Correct  int     `json:"correct"`
	Accuracy float64 `json:"accuracy"` // Correct / Replayed; 1 when nothing replays
	Floor    float64 `json:"floor"`
	Advisory bool    `json:"advisory"` // too few examples for the floor to mean much
	Misses   []Miss  `json:"misses,omitempty"`
}

// Pass reports whether accuracy meets the floor.
func (r Result) Pass() bool { return r.Accuracy >= r.Floor }

// Evaluate replays every example that kept its text through rules.ReplayAsk.
// A false_flag is correct when the live rules no longer flag the text; a
// missed_ask is correct when they do. Accuracy is Correct / Replayed.
func Evaluate(examples []Example) Result {
	r := Result{Floor: Floor}
	for _, ex := range examples {
		if !ex.TextStored || strings.TrimSpace(ex.Text) == "" ||
			(ex.Label != LabelFalseFlag && ex.Label != LabelMissedAsk) {
			r.Skipped++
			continue
		}
		r.Replayed++
		asks, rule := rules.ReplayAsk(ex.Text, ex.EndedEarly)
		if asks == (ex.Label == LabelMissedAsk) {
			r.Correct++
			continue
		}
		r.Misses = append(r.Misses, Miss{TurnID: ex.TurnID, Label: ex.Label, Rule: rule})
	}
	r.Accuracy = 1
	if r.Replayed > 0 {
		r.Accuracy = float64(r.Correct) / float64(r.Replayed)
	}
	r.Advisory = r.Replayed < AdvisoryBelow
	return r
}

// MaxAcknowledged bounds how many turn ids Acknowledged returns (newest first).
const MaxAcknowledged = 2000

// Acknowledged returns the turn ids whose latest verdict is false_flag, newest
// first and capped at MaxAcknowledged: the turns the owner told us were not
// for them. A later missed_ask for the same turn wins. The shell reads this
// once at launch so a "Not for me" survives a relaunch; it is a display
// acknowledgement only and never feeds attention policy.
func Acknowledged(examples []Example) []string {
	latest := map[string]Example{}
	for _, ex := range examples {
		if prev, ok := latest[ex.TurnID]; !ok || !ex.At.Before(prev.At) {
			latest[ex.TurnID] = ex
		}
	}
	rows := make([]Example, 0, len(latest))
	for _, ex := range latest {
		if ex.Label == LabelFalseFlag {
			rows = append(rows, ex)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].At.Equal(rows[j].At) {
			return rows[i].At.After(rows[j].At)
		}
		return rows[i].TurnID < rows[j].TurnID
	})
	if len(rows) > MaxAcknowledged {
		rows = rows[:MaxAcknowledged]
	}
	out := make([]string, 0, len(rows))
	for _, ex := range rows {
		out = append(out, ex.TurnID)
	}
	return out
}
