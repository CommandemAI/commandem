package tokens

import (
	"sync"
	"testing"
	"time"
)

// Two cold scans of one store must not both parse it: the second waits on the
// cache-dir lock, then finds the sidecars the first wrote.
func TestBuildArchiveColdScansShareOneParse(t *testing.T) {
	f := newArchiveFixture(t)
	f.claude()
	f.codex()
	f.gemini()
	opt := f.options("", time.Time{})
	var wg sync.WaitGroup
	reps := make([]ArchiveReport, 2)
	for i := range reps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reps[i] = BuildArchive(opt)
		}()
	}
	wg.Wait()
	total := reps[0].Cache.FilesTotal
	if total == 0 {
		t.Fatal("fixture produced no files")
	}
	parsed := reps[0].Cache.FilesParsed + reps[1].Cache.FilesParsed
	if parsed != total {
		t.Fatalf("combined FilesParsed = %d, want %d (each file parsed once)", parsed, total)
	}
}
