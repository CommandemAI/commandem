package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAuditAtomicWritersOwnDistinctTemporaryFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "state.json")
	const writers = 32
	start := make(chan struct{})
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs <- WriteAtomic(path, []byte(fmt.Sprintf("%02d:", i)+strings.Repeat("x", 8192)), 0600)
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent atomic write failed: %v", err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 8195 || string(got[3:]) != strings.Repeat("x", 8192) {
		t.Fatalf("torn final state length=%d", len(got))
	}
	remaining, _ := filepath.Glob(path + ".tmp*")
	if len(remaining) != 0 {
		t.Fatalf("owned temporary files leaked: %v", remaining)
	}
}
