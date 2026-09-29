package claude

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// StatsCache mirrors ~/.claude/stats-cache.json -- the data backing
// claude's in-app /usage view: per-day activity, per-model token usage,
// hour-of-day patterns, and lifetime totals. commandem reads it (read-only)
// so `commandem usage --analysis` can surface the same weekly breakdown.
// Unused fields are ignored; a missing file is not an error (claude never
// ran, or a different machine), a corrupt one is.
type StatsCache struct {
	Version          int                   `json:"version"`
	LastComputedDate string                `json:"lastComputedDate"`
	DailyActivity    []DailyActivity       `json:"dailyActivity"`
	ModelUsage       map[string]ModelUsage `json:"modelUsage"`
	TotalSessions    int                   `json:"totalSessions"`
	TotalMessages    int                   `json:"totalMessages"`
	FirstSessionDate string                `json:"firstSessionDate"`
	HourCounts       map[string]int        `json:"hourCounts"`
}

// DailyActivity is one day's totals as claude records them.
type DailyActivity struct {
	Date          string `json:"date"` // "2006-01-02"
	MessageCount  int    `json:"messageCount"`
	SessionCount  int    `json:"sessionCount"`
	ToolCallCount int    `json:"toolCallCount"`
}

// ModelUsage is lifetime token usage for one model id.
type ModelUsage struct {
	InputTokens              int64   `json:"inputTokens"`
	OutputTokens             int64   `json:"outputTokens"`
	CacheReadInputTokens     int64   `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int64   `json:"cacheCreationInputTokens"`
	WebSearchRequests        int64   `json:"webSearchRequests"`
	CostUSD                  float64 `json:"costUSD"`
}

// StatsCachePath is ~/.claude/stats-cache.json.
func StatsCachePath() (string, error) {
	return StatsCachePathAt("")
}

// StatsCachePathAt resolves Claude's activity cache inside one explicit
// Profile root. An empty root preserves the native default/environment
// behavior used by existing callers.
func StatsCachePathAt(configDir string) (string, error) {
	if strings.TrimSpace(configDir) != "" {
		if !filepath.IsAbs(configDir) {
			return "", errors.New("CLAUDE_CONFIG_DIR must be absolute")
		}
		return filepath.Join(filepath.Clean(configDir), "stats-cache.json"), nil
	}
	if configured := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", errors.New("CLAUDE_CONFIG_DIR must be absolute")
		}
		return filepath.Join(filepath.Clean(configured), "stats-cache.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "stats-cache.json"), nil
}

// LoadStatsCache reads + parses the cache. Returns (nil, nil) when the file
// is absent (claude never ran here) so callers can simply skip the section;
// a read or parse failure is returned so it can be surfaced, not hidden.
func LoadStatsCache() (*StatsCache, error) {
	return LoadStatsCacheAt("")
}

// LoadStatsCacheAt reads the activity cache for one Profile without mutating
// process-wide environment state.
func LoadStatsCacheAt(configDir string) (*StatsCache, error) {
	p, err := StatsCachePathAt(configDir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sc StatsCache
	if err := json.Unmarshal(raw, &sc); err != nil {
		return nil, err
	}
	return &sc, nil
}

// DailyTotals is an aggregate of a span of DailyActivity.
type DailyTotals struct {
	Messages int `json:"messages"`
	Sessions int `json:"sessions"`
	Tools    int `json:"tools"`
	Days     int `json:"days"`
}

// sortedDaysAsc returns DailyActivity sorted by date ascending (the file's
// order is not guaranteed). Entries with an unparseable date sort first but
// are kept (so a format change doesn't silently drop data).
func (s *StatsCache) sortedDaysAsc() []DailyActivity {
	out := append([]DailyActivity(nil), s.DailyActivity...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

// Recent returns the n most recent days present in the data (ascending by
// date). Anchored to the DATA, not the wall clock, because the cache only
// updates on interactive claude use and can lag -- callers should label it
// with LastComputedDate rather than imply "now".
func (s *StatsCache) Recent(n int) []DailyActivity {
	days := s.sortedDaysAsc()
	if n <= 0 || n >= len(days) {
		return days
	}
	return days[len(days)-n:]
}

// Totals sums a slice of DailyActivity.
func Totals(days []DailyActivity) DailyTotals {
	var t DailyTotals
	for _, d := range days {
		t.Messages += d.MessageCount
		t.Sessions += d.SessionCount
		t.Tools += d.ToolCallCount
		t.Days++
	}
	return t
}

// WindowVsPrior returns the totals for the most recent n days and for the n
// days immediately before them (for a week-over-week trend). The prior
// window has Days==0 when there isn't enough history.
func (s *StatsCache) WindowVsPrior(n int) (recent, prior DailyTotals) {
	days := s.sortedDaysAsc()
	if len(days) == 0 {
		return DailyTotals{}, DailyTotals{}
	}
	hi := len(days)
	lo := hi - n
	if lo < 0 {
		lo = 0
	}
	recent = Totals(days[lo:hi])
	pHi := lo
	pLo := pHi - n
	if pLo < 0 {
		pLo = 0
	}
	if pHi > pLo {
		prior = Totals(days[pLo:pHi])
	}
	return recent, prior
}

// BusiestHour returns the hour-of-day (0-23) with the most recorded
// activity and its count. ok is false when there is no hour data.
func (s *StatsCache) BusiestHour() (hour, count int, ok bool) {
	// Iterate a fixed 0..23 order so ties resolve deterministically (the
	// map order otherwise would not).
	for h := 0; h < 24; h++ {
		c, present := s.HourCounts[itoa(h)]
		if !present {
			continue
		}
		if !ok || c > count {
			hour, count, ok = h, c, true
		}
	}
	return hour, count, ok
}

// BusiestWeekday aggregates daily activity (by session count) into the
// weekday with the most sessions. ok is false when no day parses.
func (s *StatsCache) BusiestWeekday() (wd time.Weekday, sessions int, ok bool) {
	var byWD [7]int
	for _, d := range s.DailyActivity {
		t, err := time.Parse("2006-01-02", d.Date)
		if err != nil {
			continue
		}
		byWD[t.Weekday()] += d.SessionCount
	}
	for i := 0; i < 7; i++ {
		if byWD[i] == 0 {
			continue
		}
		if !ok || byWD[i] > sessions {
			wd, sessions, ok = time.Weekday(i), byWD[i], true
		}
	}
	return wd, sessions, ok
}

// ModelStat pairs a model id with its lifetime usage, for ranked display.
type ModelStat struct {
	Model string     `json:"model"`
	Usage ModelUsage `json:"usage"`
}

// TopModelsByOutput returns the models ranked by lifetime output tokens
// (the work produced), descending. Deterministic: ties break by model id.
func (s *StatsCache) TopModelsByOutput() []ModelStat {
	out := make([]ModelStat, 0, len(s.ModelUsage))
	for m, u := range s.ModelUsage {
		out = append(out, ModelStat{Model: m, Usage: u})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Usage.OutputTokens != out[j].Usage.OutputTokens {
			return out[i].Usage.OutputTokens > out[j].Usage.OutputTokens
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// itoa is a tiny strconv.Itoa to avoid importing strconv for one call.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [3]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
