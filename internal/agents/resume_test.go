package agents

import (
	"testing"

	"github.com/example-org/private-repo/internal/sources/claude"
)

// TestPickResumableSkipsHugeSessions is the regression test for the phantom
// "an agent is already running": @latest used to resume the newest on-disk
// session unconditionally, and a 68MB / 12k-turn transcript wedged the
// single-flight lock for minutes while claude reloaded it. pickResumable now
// skips anything over maxResumableBytes and walks to the next smaller session.
func TestPickResumableSkipsHugeSessions(t *testing.T) {
	sessions := []claude.Session{ // newest-first
		{ID: "newest-huge", Path: "huge"},
		{ID: "mid-ok", Path: "ok"},
		{ID: "old-ok", Path: "old"},
	}
	sizes := map[string]int64{
		"huge": 68 << 20, // 68MB -> skipped
		"ok":   100 << 10,
		"old":  5 << 20,
	}
	sizeOf := func(p string) int64 { return sizes[p] }

	if got := pickResumable(sessions, sizeOf); got != "mid-ok" {
		t.Errorf("huge newest should be skipped: got %q, want mid-ok", got)
	}
	// All over the cap -> "" so the caller opens a fresh session (never hangs).
	if got := pickResumable(sessions, func(string) int64 { return 99 << 20 }); got != "" {
		t.Errorf("all-too-large should yield empty, got %q", got)
	}
	// Newest already within the cap -> resumed directly.
	if got := pickResumable(sessions, func(string) int64 { return 1 << 10 }); got != "newest-huge" {
		t.Errorf("small newest should resume directly, got %q", got)
	}
	// Exactly at the cap is allowed (boundary).
	atCap := func(p string) int64 {
		if p == "huge" {
			return maxResumableBytes
		}
		return 1 << 10
	}
	if got := pickResumable(sessions, atCap); got != "newest-huge" {
		t.Errorf("at-cap should be allowed, got %q", got)
	}
	// Empty list -> "".
	if got := pickResumable(nil, sizeOf); got != "" {
		t.Errorf("empty list -> empty, got %q", got)
	}
}
