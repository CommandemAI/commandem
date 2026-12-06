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
	// A bare 429/RESOURCE_EXHAUSTED also occurs for model-specific limits.
	// Match the account refusal itself, with the native prefixes added by
	// the CLI and the stream adapter. Text in an unrelated error is not proof.
	agyAccountRefusal = regexp.MustCompile(`(?i)^(?:antigravity:\s*(?:exit status \d+:\s*)?)?(?:Antigravity ended with ERROR:\s*)?(?:(?:RESOURCE_EXHAUSTED(?: \(code 429\))?|HTTP 429|Error):\s*)?(?:individual quota reached|(?:your )?usage limit reached)(?:[.,]|$)`)
	agyResetsIn       = regexp.MustCompile(`(?i)resets?\s+in\s+((?:\d+(?:\.\d+)?[hms])+)`)
	agyAvailAfter     = regexp.MustCompile(`(?i)available\s+after\s+([A-Za-z]{3,9})\s+(\d{1,2})(?:,?\s+(\d{4}))?\s+at\s+(\d{1,2}):(\d{2})\s*(AM|PM)`)
)

// ParseAntigravityLimit reports whether text is a quota or usage-limit error
// and, if so, when it lifts (zero time when the text gives no reset).
func ParseAntigravityLimit(text string, now time.Time) (limited bool, resets time.Time) {
	if !agyAccountRefusal.MatchString(strings.TrimSpace(text)) {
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
	quota := classifyAntigravityQuota(account, errText, now)
	if quota == nil {
		return false
	}
	return recordAntigravityLimit(quota, now)
}

func classifyAntigravityQuota(account, detail string, now time.Time) *QuotaExhaustedError {
	limited, resets := ParseAntigravityLimit(detail, now)
	if !limited {
		return nil
	}
	if strings.TrimSpace(account) == "" {
		account = "default"
	}
	quota := &QuotaExhaustedError{Provider: "antigravity", Account: account, Detail: detail, Window: "unknown"}
	if !resets.IsZero() {
		quota.ResetAt = resets.UTC().Format(time.RFC3339)
	}
	return quota
}

func recordAntigravityLimit(quota *QuotaExhaustedError, now time.Time) bool {
	rec := AntigravityLimit{Account: quota.Account, LimitedAt: now.UTC().Format(time.RFC3339), ResetsAt: quota.ResetAt, Source: trimLimitLine(quota.Detail)}
	if rec.ResetsAt == "" {
		rec.ResetsAt = AntigravityResetUnknown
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
		if l.Account != rec.Account {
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

// A failed native result can be returned as a process error or emitted as a
// terminal error on a clean exit. Classify either final diagnostic once.
func runAntigravityTurnCmd(ctx context.Context, opts ChatOpts, agent TurnAgent, cmd *exec.Cmd, resumeID string, emit func(ChatEvent)) (string, error) {
	if agent.Name() != "antigravity" {
		return runResumePerTurnCmd(ctx, agent, cmd, resumeID, emit)
	}
	started := time.Now()
	var terminal *ChatEvent
	sid, err := runResumePerTurnCmd(ctx, agent, cmd, resumeID, func(event ChatEvent) {
		if event.Event == "error" {
			terminal = &event
			return
		}
		emit(event)
	})
	detail := finalProviderDiagnostic(err)
	if terminal != nil {
		detail = terminal.Message
	}
	now := time.Now()
	if quota := classifyAntigravityQuota(opts.Account, detail, now); quota != nil && ctx.Err() == nil {
		recordAntigravityLimit(quota, now)
		if err != nil {
			quota.Detail = err.Error()
		}
		return sid, nativeProviderFailure(quota, detail)
	}
	var nativeFailure *providerFinalFailure
	if ctx.Err() == nil && (terminal != nil || errors.As(err, &nativeFailure)) {
		if quota := antigravityCLILogQuota(cmd, opts.Account, started, now); quota != nil {
			recordAntigravityLimit(quota, now)
			return sid, nativeProviderFailure(quota, quota.Detail)
		}
	}
	if terminal != nil {
		emit(*terminal)
	}
	return sid, err
}
