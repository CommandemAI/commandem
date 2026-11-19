package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

func isolateCache(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

func TestReadFileConditions(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		hit  bool
	}{
		{"fresh", fmt.Sprintf(`{"projects":[{"name":"sample"}],"timestamp":%q}`, time.Now().UTC().Format(time.RFC3339Nano)), true},
		{"expired", fmt.Sprintf(`{"projects":[],"timestamp":%q}`, time.Now().Add(-24*time.Hour).UTC().Format(time.RFC3339Nano)), false},
		{"missing timestamp", `{"projects":[]}`, false},
		{"empty file", "", false},
		{"truncated JSON", `{"projects":[`, false},
		{"wrong projects type", `{"projects":42}`, false},
		{"invalid timestamp", `{"timestamp":"yesterday"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateCache(t)
			if err := os.WriteFile(Path(), []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			got := Read(time.Hour)
			if (got != nil) != tc.hit {
				t.Fatalf("Read = %+v; want hit %v", got, tc.hit)
			}
			if tc.hit && (len(got.Projects) != 1 || got.Projects[0].Name != "sample") {
				t.Fatalf("unexpected snapshot: %+v", got)
			}
			if _, err := os.Stat(Path()); err != nil {
				t.Fatalf("Read should preserve the cache file: %v", err)
			}
		})
	}
}

func TestInvalidateAndRewrite(t *testing.T) {
	isolateCache(t)
	Invalidate() // Missing cache is harmless.
	if err := Write(&Entry{Projects: []project.Project{{Name: "old"}}}); err != nil {
		t.Fatal(err)
	}
	Invalidate()
	if _, err := os.Stat(Path()); !os.IsNotExist(err) {
		t.Fatalf("cache still exists after invalidation: %v", err)
	}
	if got := Read(time.Hour); got != nil {
		t.Fatalf("invalidated cache returned %+v", got)
	}
	Invalidate() // Repeated invalidation is harmless.
	e := &Entry{Projects: []project.Project{{Name: "new"}}, Timestamp: time.Now().Add(-24 * time.Hour)}
	before := time.Now()
	if err := Write(e); err != nil {
		t.Fatal(err)
	}
	if e.Timestamp.Before(before) || e.Timestamp.After(time.Now()) {
		t.Fatalf("Write did not refresh timestamp: %v", e.Timestamp)
	}
	if got := Read(time.Hour); got == nil || len(got.Projects) != 1 || got.Projects[0].Name != "new" || !got.Timestamp.Equal(e.Timestamp) {
		t.Fatalf("rewrite returned %+v", got)
	}
}

func TestCacheFilesystemFailures(t *testing.T) {
	isolateCache(t)
	// A nonempty directory is unreadable as a snapshot and cannot be removed
	// by Invalidate or replaced by Write, without depending on permission bits.
	if err := os.Mkdir(Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(Path(), "keep")
	if err := os.WriteFile(child, []byte("preserved"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Read(time.Hour); got != nil {
		t.Fatalf("directory returned %+v", got)
	}
	Invalidate()
	if err := Write(&Entry{}); err == nil {
		t.Fatal("Write should report an error replacing a nonempty directory")
	}
	if data, err := os.ReadFile(child); err != nil || string(data) != "preserved" {
		t.Fatalf("failed cache operations changed existing data: %q, %v", data, err)
	}
}

func TestCacheUnavailableSupportDirectory(t *testing.T) {
	isolateCache(t)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	if p := Path(); p != "" {
		t.Fatalf("unavailable home resolved to %q", p)
	}
	e := &Entry{}
	if err := Write(e); err != nil {
		t.Fatalf("unavailable support directory should skip Write: %v", err)
	}
	if !e.Timestamp.IsZero() {
		t.Fatal("skipped Write changed timestamp")
	}
	Invalidate()
	if got := Read(time.Hour); got != nil {
		t.Fatalf("unavailable support directory returned %+v", got)
	}
}

func TestConcurrentCacheReadersAndWriter(t *testing.T) {
	isolateCache(t)
	const count = 64
	snapshot := func(generation int) *Entry {
		e := &Entry{Projects: make([]project.Project, count)}
		for i := range e.Projects {
			e.Projects[i] = project.Project{Name: fmt.Sprintf("generation-%d", generation), WorkingDir: fmt.Sprintf("project-%d", i)}
		}
		return e
	}
	if err := Write(snapshot(0)); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for reader := 0; reader < 4; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for iteration := 0; iteration < 100; iteration++ {
				got := Read(time.Hour)
				if got == nil || len(got.Projects) != count || got.Timestamp.IsZero() {
					t.Errorf("concurrent read returned an incomplete snapshot: %+v", got)
					return
				}
				name := got.Projects[0].Name
				for i, p := range got.Projects {
					if p.Name != name || p.WorkingDir != fmt.Sprintf("project-%d", i) {
						t.Errorf("concurrent read mixed snapshot generations at project %d", i)
						return
					}
				}
			}
		}()
	}
	close(start)
	for generation := 1; generation <= 20; generation++ {
		if err := Write(snapshot(generation)); err != nil {
			t.Errorf("concurrent Write: %v", err)
			break
		}
	}
	wg.Wait()
	data, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	var final Entry
	if err := json.Unmarshal(data, &final); err != nil {
		t.Fatalf("final file is corrupt: %v", err)
	}
	if len(final.Projects) != count || final.Projects[0].Name != "generation-20" {
		t.Fatalf("final generation was not persisted: %+v", final)
	}
}
