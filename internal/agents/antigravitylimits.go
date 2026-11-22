package agents

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// antigravityLimitsFile holds one small record per Antigravity account whose
// last turn ended on a quota or usage-limit error. Antigravity reports no
// percentage, but its error states when the limit lifts; keeping that line is
// the only way `usage --fleet` can say "out until". Only the provider's limit
// line is stored, never the prompt or any transcript content.
const antigravityLimitsFile = "antigravity_limits.json"

const antigravityLimitsSchema = 1

// AntigravityResetUnknown marks a limit whose error text gave no reset time.
const AntigravityResetUnknown = "unknown"

// AntigravityLimit is one account's recorded limit.
type AntigravityLimit struct {
	Account string `json:"account"`
	// LimitedAt and ResetsAt are RFC 3339 UTC; ResetsAt may be "unknown".
	LimitedAt string `json:"limited_at"`
	ResetsAt  string `json:"resets_at"`
	Source    string `json:"source_text_trimmed"`
}

type antigravityLimitsDoc struct {
	Schema int                `json:"schema"`
	Limits []AntigravityLimit `json:"limits"`
}

var (
	agyResetsIn   = regexp.MustCompile(`(?i)resets?\s+in\s+((?:\d+(?:\.\d+)?[hms])+)`)
	agyAvailAfter = regexp.MustCompile(`(?i)available\s+after\s+([A-Za-z]{3,9})\s+(\d{1,2})(?:,?\s+(\d{4}))?\s+at\s+(\d{1,2}):(\d{2})\s*(AM|PM)`)
)

// ParseAntigravityLimit reports whether text is a quota or usage-limit error
// and, if so, when it lifts (zero time when the text gives no reset).
func ParseAntigravityLimit(text string, now time.Time) (limited bool, resets time.Time) {
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "quota") && !strings.Contains(lower, "usage limit") && !strings.Contains(lower, "available after") {
		return false, time.Time{}
	}
	if m := agyResetsIn.FindStringSubmatch(text); m != nil {
		if d, err := time.ParseDuration(strings.ToLower(m[1])); err == nil && d > 0 {
			return true, now.Add(d)
		}
	}
	if m := agyAvailAfter.FindStringSubmatch(text); m != nil {
		year := now.Year()
		if m[3] != "" {
			year, _ = strconv.Atoi(m[3])
		}
		mon := m[1]
		if len(mon) > 3 {
			mon = mon[:3]
		}
		raw := mon + " " + m[2] + " " + strconv.Itoa(year) + " " + m[4] + ":" + m[5] + " " + strings.ToUpper(m[6])
		if t, err := time.ParseInLocation("Jan 2 2006 3:04 PM", raw, now.Location()); err == nil {
			if m[3] == "" && t.Before(now.Add(-time.Hour)) {
				t = t.AddDate(1, 0, 0)
			}
			return true, t
		}
	}
	return true, time.Time{}
}

// RecordAntigravityLimit parses a failed turn's error text and, when it is a
// quota or usage-limit error, replaces that account's record. It reports
// whether a record was written. An empty account means the default account.
func RecordAntigravityLimit(account, errText string, now time.Time) bool {
	limited, resets := ParseAntigravityLimit(errText, now)
	if !limited {
		return false
	}
	if strings.TrimSpace(account) == "" {
		account = "default"
	}
	rec := AntigravityLimit{Account: account, LimitedAt: now.UTC().Format(time.RFC3339), ResetsAt: AntigravityResetUnknown, Source: trimLimitLine(errText)}
	if !resets.IsZero() {
		rec.ResetsAt = resets.UTC().Format(time.RFC3339)
	}
	path := support.Path(antigravityLimitsFile)
	doc, err := readAntigravityLimits(path)
	if errors.Is(err, errAgyLimitsNewer) {
		return false
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.Rename(path, path+".corrupt")
		doc = antigravityLimitsDoc{}
	}
	kept := doc.Limits[:0:0]
	for _, l := range doc.Limits {
		if l.Account != account {
			kept = append(kept, l)
		}
	}
	doc = antigravityLimitsDoc{Schema: antigravityLimitsSchema, Limits: append(kept, rec)}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false
	}
	return store.WriteAtomic(path, b, 0o600) == nil
}

var errAgyLimitsNewer = errors.New("antigravity limits file has a newer schema")

func readAntigravityLimits(path string) (antigravityLimitsDoc, error) {
	var doc antigravityLimitsDoc
	b, err := os.ReadFile(path)
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return antigravityLimitsDoc{}, err
	}
	if doc.Schema > antigravityLimitsSchema {
		return antigravityLimitsDoc{}, errAgyLimitsNewer
	}
	return doc, nil
}

// AntigravityLimits returns the recorded limits by account. A missing,
// corrupt or newer-schema file reads as empty.
func AntigravityLimits() map[string]AntigravityLimit {
	out := map[string]AntigravityLimit{}
	doc, err := readAntigravityLimits(support.Path(antigravityLimitsFile))
	if err != nil {
		return out
	}
	for _, l := range doc.Limits {
		out[l.Account] = l
	}
	return out
}

// trimLimitLine keeps the provider's own limit sentence: the text after
// "ERROR:" when present, whitespace collapsed, capped at 300 bytes.
func trimLimitLine(s string) string {
	if i := strings.Index(s, "ERROR:"); i >= 0 {
		s = s[i+len("ERROR:"):]
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// runAntigravityTurnCmd is runResumePerTurnCmd plus the limit record: a failed
// Antigravity turn whose error is a quota or usage-limit line is recorded for
// the turn's account. Other agents pass through untouched.
func runAntigravityTurnCmd(ctx context.Context, opts ChatOpts, agent TurnAgent, cmd *exec.Cmd, resumeID string, emit func(ChatEvent)) (string, error) {
	sid, err := runResumePerTurnCmd(ctx, agent, cmd, resumeID, emit)
	if err != nil && agent.Name() == "antigravity" {
		RecordAntigravityLimit(opts.Account, err.Error(), time.Now())
	}
	return sid, err
}
