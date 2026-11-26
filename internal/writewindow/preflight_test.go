package writewindow

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

func TestCheckRefusesAnInFlightLeaseUpdate(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.Open("fixture", "ready for writes"); err != nil {
		t.Fatal(err)
	}
	file, err := s.path("fixture")
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := store.Lock(file)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	result := make(chan error, 1)
	go func() {
		_, err := s.Check("fixture")
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "being updated") {
			t.Fatalf("contention should refuse before reading, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("preflight blocked on a window update")
	}
}
