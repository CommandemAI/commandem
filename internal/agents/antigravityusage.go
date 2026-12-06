package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/support"
)

// AntigravityUsageSource is the provenance label for quota parsed from `agy usage`.
const AntigravityUsageSource = "agy usage"

const (
	antigravityUsageCooldown    = 2 * time.Minute
	antigravityUsageBaseBackoff = 1 * time.Minute
	antigravityUsageMaxBackoff  = 30 * time.Minute
)

// AntigravityQuotaWindow is one parsed quota window from `agy usage`.
// UsedPct is a pointer so an explicit 0% is distinct from a missing field (nil).
type AntigravityQuotaWindow struct {
	UsedPct  *float64 `json:"used_pct"`
	ResetsAt string   `json:"resets_at,omitempty"`
	Source   string   `json:"source"`
	AsOf     string   `json:"as_of"`
}

// AntigravityQuotaReport holds the four quota buckets reported by `agy usage`:
// Gemini (5h and weekly) and Claude/GPT (5h and weekly).
type AntigravityQuotaReport struct {
	Gemini5h        *AntigravityQuotaWindow `json:"gemini_5h,omitempty"`
	GeminiWeekly    *AntigravityQuotaWindow `json:"gemini_weekly,omitempty"`
	ClaudeGPT5h     *AntigravityQuotaWindow `json:"claude_gpt_5h,omitempty"`
	ClaudeGPTWeekly *AntigravityQuotaWindow `json:"claude_gpt_weekly,omitempty"`
	Source          string                  `json:"source"`
	AsOf            string                  `json:"as_of"`
	Gap             string                  `json:"gap,omitempty"`
}

// HasAnyWindow reports whether at least one quota window was parsed.
func (r *AntigravityQuotaReport) HasAnyWindow() bool {
	if r == nil {
		return false
	}
	return r.Gemini5h != nil || r.GeminiWeekly != nil || r.ClaudeGPT5h != nil || r.ClaudeGPTWeekly != nil
}

// AntigravityUsageLookupEnabled reports whether opting into `agy usage` lookup
// is enabled via settings.toml (`antigravity_usage_refresh = true`). Off by default.
func AntigravityUsageLookupEnabled() bool {
	data, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		return false
	}
	var doc struct {
		AntigravityUsageRefresh bool `toml:"antigravity_usage_refresh"`
	}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return false
	}
	return doc.AntigravityUsageRefresh
}

type antigravityUsageEntry struct {
	report       *AntigravityQuotaReport
	fetchedAt    time.Time
	backoffUntil time.Time
	failures     int
}

type antigravityUsageLimiter struct {
	mu      sync.Mutex
	entries map[string]*antigravityUsageEntry
}

func newAntigravityUsageLimiter() *antigravityUsageLimiter {
	return &antigravityUsageLimiter{entries: make(map[string]*antigravityUsageEntry)}
}

var defaultAntigravityUsageLimiter = newAntigravityUsageLimiter()

func (l *antigravityUsageLimiter) read(
	ctx context.Context,
	home string,
	now time.Time,
	run func(ctx context.Context, home string) (string, error),
) (*AntigravityQuotaReport, error) {
	l.mu.Lock()
	ent, ok := l.entries[home]
	if ok {
		if now.Before(ent.backoffUntil) {
			l.mu.Unlock()
			return nil, fmt.Errorf("agy usage: backing off until %s", ent.backoffUntil.UTC().Format(time.RFC3339))
		}
		if ent.report != nil && now.Sub(ent.fetchedAt) < antigravityUsageCooldown {
			rep := ent.report
			l.mu.Unlock()
			return rep, nil
		}
	}
	l.mu.Unlock()

	out, err := run(ctx, home)
	l.mu.Lock()
	defer l.mu.Unlock()
	ent = l.entries[home]
	if ent == nil {
		ent = &antigravityUsageEntry{}
		l.entries[home] = ent
	}
	if err != nil {
		ent.failures++
		wait := antigravityUsageBaseBackoff << min(ent.failures-1, 5)
		if wait > antigravityUsageMaxBackoff {
			wait = antigravityUsageMaxBackoff
		}
		ent.backoffUntil = now.Add(wait)
		return nil, fmt.Errorf("agy usage: %w", err)
	}
	rep := ParseAntigravityUsage(out, now)
	ent.report = rep
	ent.fetchedAt = now
	ent.failures = 0
	ent.backoffUntil = time.Time{}
	return rep, nil
}

// ReadAntigravityUsage shells out to `agy usage` under the given profile home
// (never the cloudcode-pa API and never extracting credentials), subject to
// per-account rate limiting and exponential backoff on failure.
func ReadAntigravityUsage(ctx context.Context, home string, now time.Time) (*AntigravityQuotaReport, error) {
	return defaultAntigravityUsageLimiter.read(ctx, home, now, func(ctx context.Context, home string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := antigravitybin.CommandAt(ctx, home, "usage")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", err
		}
		return string(out), nil
	})
}

var (
	agyUsagePctRe       = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	agyUsageResetsInRe  = regexp.MustCompile(`(?i)resets?\s+in\s+((?:\d+(?:\.\d+)?[dhms])+)`)
	agyUsageResetsAtRe  = regexp.MustCompile(`(?i)resets?\s+(?:at\s+|on\s+)?([A-Za-z]{3,9}\s+\d{1,2}(?:,?\s+\d{4})?\s+at\s+\d{1,2}:\d{2}\s*(?:AM|PM))`)
	agyUsageResetsISORe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
)

// ParseAntigravityUsage parses the captured stdout of `agy usage` (JSON or
// human-readable lines) into an AntigravityQuotaReport with source and as_of
// stamped on the report and every parsed window.
func ParseAntigravityUsage(raw string, now time.Time) *AntigravityQuotaReport {
	asOf := now.UTC().Format(time.RFC3339)
	rep := &AntigravityQuotaReport{
		Source: AntigravityUsageSource,
		AsOf:   asOf,
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		rep.Gap = "agy usage returned empty output"
		return rep
	}
	if strings.HasPrefix(trimmed, "{") {
		if parseAntigravityUsageJSON(trimmed, asOf, rep) {
			return rep
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		lower := strings.ToLower(l)
		isGemini := strings.Contains(lower, "gemini")
		isClaudeGPT := strings.Contains(lower, "claude") || strings.Contains(lower, "gpt")
		if !isGemini && !isClaudeGPT {
			continue
		}
		is5h := strings.Contains(lower, "5h") || strings.Contains(lower, "5-hour") || strings.Contains(lower, "5 hour")
		isWeekly := strings.Contains(lower, "weekly") || strings.Contains(lower, "7d") || strings.Contains(lower, "7-day") || strings.Contains(lower, "week")
		if !is5h && !isWeekly {
			continue
		}
		m := agyUsagePctRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		pct, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			continue
		}
		win := &AntigravityQuotaWindow{
			UsedPct:  &pct,
			ResetsAt: parseAgyUsageReset(l, now),
			Source:   AntigravityUsageSource,
			AsOf:     asOf,
		}
		switch {
		case isGemini && is5h:
			rep.Gemini5h = win
		case isGemini && isWeekly:
			rep.GeminiWeekly = win
		case isClaudeGPT && is5h:
			rep.ClaudeGPT5h = win
		case isClaudeGPT && isWeekly:
			rep.ClaudeGPTWeekly = win
		}
	}
	return rep
}

func parseAntigravityUsageJSON(raw, asOf string, rep *AntigravityQuotaReport) bool {
	type jsonWin struct {
		UsedPct  *float64 `json:"used_pct"`
		ResetsAt string   `json:"resets_at"`
	}
	var doc struct {
		Gemini5h        *jsonWin `json:"gemini_5h"`
		GeminiWeekly    *jsonWin `json:"gemini_weekly"`
		ClaudeGPT5h     *jsonWin `json:"claude_gpt_5h"`
		ClaudeGPTWeekly *jsonWin `json:"claude_gpt_weekly"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false
	}
	conv := func(w *jsonWin) *AntigravityQuotaWindow {
		if w == nil || w.UsedPct == nil {
			return nil
		}
		v := *w.UsedPct
		return &AntigravityQuotaWindow{
			UsedPct:  &v,
			ResetsAt: strings.TrimSpace(w.ResetsAt),
			Source:   AntigravityUsageSource,
			AsOf:     asOf,
		}
	}
	rep.Gemini5h = conv(doc.Gemini5h)
	rep.GeminiWeekly = conv(doc.GeminiWeekly)
	rep.ClaudeGPT5h = conv(doc.ClaudeGPT5h)
	rep.ClaudeGPTWeekly = conv(doc.ClaudeGPTWeekly)
	return rep.HasAnyWindow()
}

func parseAgyUsageReset(line string, now time.Time) string {
	if m := agyUsageResetsISORe.FindStringSubmatch(line); m != nil {
		if t, err := time.Parse(time.RFC3339, m[1]); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	if m := agyUsageResetsInRe.FindStringSubmatch(line); m != nil {
		if d, err := time.ParseDuration(strings.ToLower(m[1])); err == nil && d > 0 {
			return now.Add(d).UTC().Format(time.RFC3339)
		}
	}
	if m := agyUsageResetsAtRe.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}
