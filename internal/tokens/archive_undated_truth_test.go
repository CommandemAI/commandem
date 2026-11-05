package tokens

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchiveDisclosesUndatedTokensOmittedFromDaily(t *testing.T) {
	f := newArchiveFixture(t)
	writeFile(t, filepath.Join(f.claudeHome, "projects", "-alpha", "s.jsonl"),
		claudeLine("", f.alpha, "undated", "r1", "claude-sonnet-5", 10, 1, 0, 0)+
			claudeLine("2026-11-05T12:00:00Z", f.alpha, "dated", "r2", "claude-sonnet-5", 6, 1, 0, 0))
	all := BuildArchive(f.options("Alpha", time.Time{}))
	var daily int64
	for _, d := range all.Daily {
		daily += d.Tokens
	}
	if all.Total.Tokens != 18 || daily != 7 {
		t.Fatalf("treatment missing: total=%d daily=%d", all.Total.Tokens, daily)
	}
	notes := strings.Join(all.Notes, "\n")
	if !strings.Contains(notes, "1 undated event") || !strings.Contains(notes, "11 tokens") || !strings.Contains(notes, "daily") {
		t.Fatalf("undated chart omission is not disclosed: %s", notes)
	}
	// A real dated window excludes the undated event from both populations.
	since := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	window := BuildArchive(f.options("Alpha", since))
	if window.Total.Tokens != 7 || window.Dedupe.UndatedExcluded != 1 {
		t.Fatalf("window control: %+v", window)
	}
	if strings.Contains(strings.Join(window.Notes, "\n"), "undated event included") {
		t.Fatal("window falsely claims included undated usage")
	}
}
