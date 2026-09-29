package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sampleStatsCache = `{
  "version": 2,
  "lastComputedDate": "2026-02-21",
  "dailyActivity": [
    {"date":"2026-02-10","messageCount":10,"sessionCount":1,"toolCallCount":2},
    {"date":"2026-02-11","messageCount":20,"sessionCount":2,"toolCallCount":4},
    {"date":"2026-02-12","messageCount":30,"sessionCount":1,"toolCallCount":6},
    {"date":"2026-02-13","messageCount":40,"sessionCount":3,"toolCallCount":8},
    {"date":"2026-02-14","messageCount":50,"sessionCount":1,"toolCallCount":10},
    {"date":"2026-02-15","messageCount":60,"sessionCount":2,"toolCallCount":12},
    {"date":"2026-02-16","messageCount":70,"sessionCount":1,"toolCallCount":14},
    {"date":"2026-02-17","messageCount":80,"sessionCount":4,"toolCallCount":16}
  ],
  "modelUsage": {
    "claude-opus-4-6": {"inputTokens":100,"outputTokens":900,"cacheReadInputTokens":5000},
    "claude-sonnet-4-5": {"inputTokens":200,"outputTokens":300,"cacheReadInputTokens":1000}
  },
  "totalSessions": 53,
  "totalMessages": 123112,
  "firstSessionDate": "2026-01-03T17:19:14.153Z",
  "hourCounts": {"9":3,"14":9,"21":5}
}`

func writeStatsCache(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	dir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stats-cache.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadStatsCache(t *testing.T) {
	writeStatsCache(t, sampleStatsCache)
	sc, err := LoadStatsCache()
	if err != nil {
		t.Fatalf("LoadStatsCache: %v", err)
	}
	if sc == nil {
		t.Fatal("expected a cache, got nil")
	}
	if sc.TotalSessions != 53 || sc.TotalMessages != 123112 {
		t.Errorf("totals = %d sess / %d msgs", sc.TotalSessions, sc.TotalMessages)
	}
	if len(sc.DailyActivity) != 8 || len(sc.ModelUsage) != 2 {
		t.Errorf("parsed %d days, %d models", len(sc.DailyActivity), len(sc.ModelUsage))
	}
}

func TestLoadStatsCacheAtUsesSelectedProfile(t *testing.T) {
	defaultRoot, namedRoot := t.TempDir(), t.TempDir()
	for root, sessions := range map[string]int{defaultRoot: 3, namedRoot: 9} {
		body := fmt.Sprintf(`{"version":2,"totalSessions":%d}`, sessions)
		if err := os.WriteFile(filepath.Join(root, "stats-cache.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	def, err := LoadStatsCacheAt(defaultRoot)
	if err != nil {
		t.Fatal(err)
	}
	named, err := LoadStatsCacheAt(namedRoot)
	if err != nil {
		t.Fatal(err)
	}
	if def.TotalSessions != 3 || named.TotalSessions != 9 {
		t.Fatalf("profile activity crossed: default=%+v named=%+v", def, named)
	}
}

func TestLoadStatsCacheUsesEnvironmentProfileRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	if err := os.WriteFile(filepath.Join(root, "stats-cache.json"),
		[]byte(`{"version":2,"totalSessions":12}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, err := LoadStatsCache()
	if err != nil {
		t.Fatal(err)
	}
	if sc == nil || sc.TotalSessions != 12 {
		t.Fatalf("environment Profile cache = %+v, want 12 sessions", sc)
	}
}

func TestLoadStatsCacheMissingAndCorrupt(t *testing.T) {
	// Missing file -> (nil, nil): claude never ran here, not an error.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if sc, err := LoadStatsCache(); err != nil || sc != nil {
		t.Errorf("missing cache: got (%v, %v), want (nil, nil)", sc, err)
	}
	// Corrupt -> error (so the caller can surface it, not silently empty).
	writeStatsCache(t, "{not json")
	if _, err := LoadStatsCache(); err == nil {
		t.Error("corrupt cache: expected an error")
	}
}

func TestStatsCacheRecentAndWindow(t *testing.T) {
	writeStatsCache(t, sampleStatsCache)
	sc, _ := LoadStatsCache()

	// Recent(7) returns the 7 most recent days, ascending.
	r := sc.Recent(7)
	if len(r) != 7 {
		t.Fatalf("Recent(7) = %d days", len(r))
	}
	if r[0].Date != "2026-02-11" || r[6].Date != "2026-02-17" {
		t.Errorf("Recent window = %s..%s", r[0].Date, r[6].Date)
	}

	// Recent(7) totals = days 11..17 (msgs 20+30+40+50+60+70+80 = 350);
	// prior = the single day 10 (10 msgs).
	week, prior := sc.WindowVsPrior(7)
	if week.Messages != 350 || week.Days != 7 {
		t.Errorf("week = %+v, want 350 msgs / 7 days", week)
	}
	if prior.Messages != 10 || prior.Days != 1 {
		t.Errorf("prior = %+v, want 10 msgs / 1 day", prior)
	}
}

func TestStatsCachePatterns(t *testing.T) {
	writeStatsCache(t, sampleStatsCache)
	sc, _ := LoadStatsCache()

	// Busiest hour: 14:00 has the max count (9).
	if h, c, ok := sc.BusiestHour(); !ok || h != 14 || c != 9 {
		t.Errorf("BusiestHour = (%d,%d,%v), want (14,9,true)", h, c, ok)
	}

	// Busiest weekday by sessions. 2026-02-17 is a Tuesday with 4 sessions
	// (the single highest day), so Tuesday must win.
	if wd, _, ok := sc.BusiestWeekday(); !ok || wd != time.Tuesday {
		t.Errorf("BusiestWeekday = (%v,%v), want Tuesday", wd, ok)
	}

	// Top model by output tokens: opus-4-6 (900) before sonnet (300).
	top := sc.TopModelsByOutput()
	if len(top) != 2 || top[0].Model != "claude-opus-4-6" || top[1].Model != "claude-sonnet-4-5" {
		t.Errorf("TopModelsByOutput order = %+v", top)
	}
}
