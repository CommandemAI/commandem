package agents

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// pickResumable has no size test: a huge newest session is still picked.
// Only a session another process is writing right now is walked past.
func TestPickResumableIgnoresSize(t *testing.T) {
	sessions := []claude.Session{{ID: "newest-huge", Path: "/nonexistent/huge"}, {ID: "old", Path: "/nonexistent/old"}}
	if got := pickResumableAt(sessions, time.Now()); got != "newest-huge" {
		t.Errorf("got %q, want newest-huge", got)
	}
	if got := pickResumable(nil); got != "" {
		t.Errorf("empty list -> empty, got %q", got)
	}
}
