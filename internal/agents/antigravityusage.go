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

// Antigravity model family labels reported by `agy usage`.
const (
	AntigravityFamilyGemini    = "Gemini Models"
	AntigravityFamilyClaudeGPT = "Claude and GPT models"
)

const (
	antigravityUsageCooldown    = 2 * time.Minute
	antigravityUsageBaseBackoff = 1 * time.Minute
	antigravityUsageMaxBackoff  = 30 * time.Minute
)

// AntigravityQuotaWindow is one parsed quota window from `agy usage`.
// UsedPct is a pointer so an explicit 0% is distinct from missing (nil) or
// NotApplicable (epoch-0 reset: UsedPct=nil, ResetsAt="--").
type AntigravityQuotaWindow struct {
	UsedPct       *float64 `json:"used_pct"`
	ResetsAt      string   `json:"resets_at,omitempty"`
	NotApplicable bool     `json:"not_applicable,omitempty"`
	// RemainingPct and Disabled are additive: the percentage `agy usage`
	// itself printed (it reports what remains), and a window the account
	// has switched off.
	RemainingPct *float64 `json:"remaining_pct,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
	Source       string   `json:"source"`
	AsOf         string   `json:"as_of"`
}

// AntigravityQuotaBucket models one family bucket ("Gemini Models" or
// "Claude and GPT models") with its weekly and 5h windows.
type AntigravityQuotaBucket struct {
	Family   string                  `json:"family"`
	Weekly   *AntigravityQuotaWindow `json:"weekly,omitempty"`
	FiveHour *AntigravityQuotaWindow `json:"five_hour,omitempty"`
}

// AntigravityQuotaReport holds both Antigravity buckets (4 numbers + 4 resets).
type AntigravityQuotaReport struct {
	Gemini    AntigravityQuotaBucket `json:"gemini"`
	ClaudeGPT AntigravityQuotaBucket `json:"claude_gpt"`
	Source    string                 `json:"source"`
	AsOf      string                 `json:"as_of"`
	Gap       string                 `json:"gap,omitempty"`
}

// HasAnyWindow reports whether at least one quota window was parsed.
func (r *AntigravityQuotaReport) HasAnyWindow() bool {
	if r == nil {
		return false
	}
	return r.Gemini.Weekly != nil || r.Gemini.FiveHour != nil ||
		r.ClaudeGPT.Weekly != nil || r.ClaudeGPT.FiveHour != nil
}

// AntigravityUsageLookupEnabled reports whether `usage --fleet` may run
// `agy usage` (a local table read that spends no tokens). On by default, because
// without it an account that hit one model group's limit reads as dead while
// the other group still has headroom; `antigravity_usage_refresh = false` in
// settings.toml turns it off.
func AntigravityUsageLookupEnabled() bool {
	data, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		return true
	}
	var doc struct {
		AntigravityUsageRefresh *bool `toml:"antigravity_usage_refresh"`
	}
	if err := toml.Unmarshal(data, &doc); err != nil || doc.AntigravityUsageRefresh == nil {
		return true
	}
	return *doc.AntigravityUsageRefresh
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
	agyUsageResetsYMDRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}(?::\d{2})?(?:\s+[A-Za-z+-0-9:]+)?)`)
	agyUsageResetsAtRe  = regexp.MustCompile(`(?i)resets?\s+(?:at\s+|on\s+)?([A-Za-z]{3,9}\s+\d{1,2}(?:,?\s+\d{4})?\s+at\s+\d{1,2}:\d{2}\s*(?:AM|PM))`)
	agyUsageResetsISORe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
)

// ParseAntigravityUsage parses the captured stdout of `agy usage` into two
// buckets ("Gemini Models" and "Claude and GPT models"), each with weekly and
// 5h windows plus reset, source, and as_of. Unix epoch-0 resets (1969-12-31 /
// 1970-01-01) mark the window NotApplicable ("--", UsedPct=nil).
func ParseAntigravityUsage(raw string, now time.Time) *AntigravityQuotaReport {
	asOf := now.UTC().Format(time.RFC3339)
	rep := &AntigravityQuotaReport{
		Gemini:    AntigravityQuotaBucket{Family: AntigravityFamilyGemini},
		ClaudeGPT: AntigravityQuotaBucket{Family: AntigravityFamilyClaudeGPT},
		Source:    AntigravityUsageSource,
		AsOf:      asOf,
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

	currentFamily := ""
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		lower := strings.ToLower(l)
		lineGemini := strings.Contains(lower, "gemini")
		lineClaudeGPT := strings.Contains(lower, "claude") || strings.Contains(lower, "gpt")
		is5h := strings.Contains(lower, "5h") || strings.Contains(lower, "5-hour") || strings.Contains(lower, "5 hour") || strings.Contains(lower, "five hour")
		isWeekly := strings.Contains(lower, "weekly") || strings.Contains(lower, "7d") || strings.Contains(lower, "7-day") || strings.Contains(lower, "week")

		// Section header line (names a family without a window metric).
		if !is5h && !isWeekly {
			if lineGemini {
				currentFamily = AntigravityFamilyGemini
			} else if lineClaudeGPT {
				currentFamily = AntigravityFamilyClaudeGPT
			}
			continue
		}

		family := currentFamily
		if lineGemini {
			family = AntigravityFamilyGemini
		} else if lineClaudeGPT {
			family = AntigravityFamilyClaudeGPT
		}
		if family == "" {
			continue
		}

		// "Remaining" is the real `agy usage` table, which prints what is
		// left; the older prose forms print what is used.
		remaining := strings.Contains(lower, "remaining")
		if remaining && strings.Contains(lower, "disabled") && agyUsagePctRe.FindStringSubmatch(l) == nil {
			win := &AntigravityQuotaWindow{Disabled: true, Source: AntigravityUsageSource, AsOf: asOf}
			setAntigravityWindow(rep, family, isWeekly, win)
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
		var remainingPct *float64
		if remaining {
			left := pct
			remainingPct = &left
			pct = 100 - pct
		}
		resetStr, isEpochZero := parseAgyUsageReset(l, now)
		var win *AntigravityQuotaWindow
		if isEpochZero {
			win = &AntigravityQuotaWindow{
				UsedPct:       nil,
				ResetsAt:      "--",
				NotApplicable: true,
				Source:        AntigravityUsageSource,
				AsOf:          asOf,
			}
		} else {
			win = &AntigravityQuotaWindow{
				UsedPct:      &pct,
				RemainingPct: remainingPct,
				ResetsAt:     resetStr,
				Source:       AntigravityUsageSource,
				AsOf:         asOf,
			}
		}
		setAntigravityWindow(rep, family, isWeekly, win)
	}
	return rep
}

func setAntigravityWindow(rep *AntigravityQuotaReport, family string, weekly bool, win *AntigravityQuotaWindow) {
	b := &rep.Gemini
	if family == AntigravityFamilyClaudeGPT {
		b = &rep.ClaudeGPT
	}
	if weekly {
		b.Weekly = win
	} else {
		b.FiveHour = win
	}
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
		r := strings.TrimSpace(w.ResetsAt)
		if isEpochZeroString(r) {
			return &AntigravityQuotaWindow{
				UsedPct:       nil,
				ResetsAt:      "--",
				NotApplicable: true,
				Source:        AntigravityUsageSource,
				AsOf:          asOf,
			}
		}
		v := *w.UsedPct
		return &AntigravityQuotaWindow{
			UsedPct:  &v,
			ResetsAt: r,
			Source:   AntigravityUsageSource,
			AsOf:     asOf,
		}
	}
	rep.Gemini.FiveHour = conv(doc.Gemini5h)
	rep.Gemini.Weekly = conv(doc.GeminiWeekly)
	rep.ClaudeGPT.FiveHour = conv(doc.ClaudeGPT5h)
	rep.ClaudeGPT.Weekly = conv(doc.ClaudeGPTWeekly)
	return rep.HasAnyWindow()
}

func isEpochZeroString(s string) bool {
	s = strings.TrimSpace(s)
	return s == "0" || strings.HasPrefix(s, "1969-") || strings.HasPrefix(s, "1970-01-01")
}

func parseAgyUsageReset(line string, now time.Time) (reset string, epochZero bool) {
	if m := agyUsageResetsISORe.FindStringSubmatch(line); m != nil {
		if isEpochZeroString(m[1]) {
			return "--", true
		}
		if t, err := time.Parse(time.RFC3339, m[1]); err == nil {
			if t.Unix() <= 0 {
				return "--", true
			}
			return t.UTC().Format(time.RFC3339), false
		}
	}
	if m := agyUsageResetsYMDRe.FindStringSubmatch(line); m != nil {
		cand := strings.TrimSpace(m[1])
		if isEpochZeroString(cand) {
			return "--", true
		}
		return cand, false
	}
	if m := agyUsageResetsInRe.FindStringSubmatch(line); m != nil {
		if d, err := time.ParseDuration(strings.ToLower(m[1])); err == nil && d > 0 {
			return now.Add(d).UTC().Format(time.RFC3339), false
		}
	}
	if m := agyUsageResetsAtRe.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1]), false
	}
	return "", false
}
