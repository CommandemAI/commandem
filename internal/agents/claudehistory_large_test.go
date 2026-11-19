//go:build darwin || linux

package agents

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Display cost depends on the PAGE, not the file: the first page, the next
// ("load earlier") page and the legacy tail replay of a 200 MB transcript come
// back quickly and allocate far less than the file. The tail holds 240
// conversation rows behind 200 MB of non-display lines.
func TestHistoryPageCostIndependentOfFileSize(t *testing.T) {
	if testing.Short() {
		t.Skip("writes a 200 MB fixture")
	}
	home := t.TempDir()
	work := "/fixture/huge-history"
	id := "huge-history-session"
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	filler, _ := json.Marshal(map[string]any{"type": "progress", "data": strings.Repeat("x", 64<<10)})
	for written := 0; written < 200<<20; written += len(filler) + 1 {
		w.Write(filler)
		w.WriteByte('\n')
	}
	for i := 0; i < 240; i++ {
		row, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": fmt.Sprintf("turn-%03d", i)}})
		w.Write(row)
		w.WriteByte('\n')
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if st, _ := os.Stat(path); st.Size() < 200<<20 {
		t.Fatalf("fixture too small: %d", st.Size())
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	page, err := ClaudeHistoryPageForDisplay(home, work, id, "default", "", 0)
	first := time.Since(start)
	if err != nil || len(page.Rows) != 40 || !page.HasMore || page.NextCursor == "" {
		t.Fatalf("first page: rows=%d more=%v err=%v", len(page.Rows), page.HasMore, err)
	}
	start = time.Now()
	older, err := ClaudeHistoryPageForDisplay(home, work, id, "default", page.NextCursor, 0)
	second := time.Since(start)
	if err != nil || len(older.Rows) == 0 {
		t.Fatalf("load earlier: rows=%d err=%v", len(older.Rows), err)
	}
	start = time.Now()
	legacy := replayHistory(home, work, id)
	legacyDur := time.Since(start)
	runtime.ReadMemStats(&after)
	alloc := after.TotalAlloc - before.TotalAlloc
	t.Logf("file=200MB first=%v earlier=%v legacy=%v rows=%d/%d/%d totalAlloc=%dMB",
		first, second, legacyDur, len(page.Rows), len(older.Rows), len(legacy), alloc>>20)
	if first > 3*time.Second || second > 3*time.Second || legacyDur > 3*time.Second {
		t.Errorf("page cost scaled with file size: %v %v %v", first, second, legacyDur)
	}
	if alloc > 64<<20 {
		t.Errorf("allocated %d MB for three small pages of a 200 MB file", alloc>>20)
	}
}
