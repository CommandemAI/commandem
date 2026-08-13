package worktree

import (
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/gitenvtest"
)

// TestMain scrubs git's hook-exported repo pins (GIT_DIR et al.) so this
// package's git fixtures can never operate on the real repository when the
// suite runs under a git hook. See internal/gitenvtest for the full story.
func TestMain(m *testing.M) {
	gitenvtest.Scrub()
	os.Exit(m.Run())
}
