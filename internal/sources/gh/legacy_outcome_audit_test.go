package gh

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

func TestAuditLegacyCoveredAbsenceIsRechecked(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	isolateSupportDir(t)
	dir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "queried")
	writeCache(ghCache{FetchedAt: time.Now(), CurrentUser: "fixture-user", CoveredDirs: []string{dir}, Results: map[string]project.GHStatus{}})
	script := "if [ \"$1\" = api ]; then echo fixture-user; else printf invoked > '" + marker + "'; echo '[]'; fi\n"
	setPATH(t, newFakeGH(t, script))
	result := Snapshot(context.Background(), []string{dir})
	if _, ok := result[dir]; !ok {
		t.Error("legacy ambiguous absence was reused as a current outcome")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("legacy outcome was not actually rechecked")
	}
}
