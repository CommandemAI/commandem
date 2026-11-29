package applife

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDisruption(t *testing.T) {
	dir := t.TempDir()
	write := func(body string, mod time.Time) string {
		p := filepath.Join(dir, "state.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
		return p
	}
	start := time.Date(2026, 11, 29, 16, 0, 0, 0, time.UTC)
	quit := time.Date(2026, 11, 29, 18, 41, 55, 0, time.UTC)
	if got := Disruption(write(`{"started_at":"2026-11-29T16:00:00.000Z","graceful_termination":false}`, quit)); !got.Equal(start) {
		t.Fatalf("running app: got %v, want its start %v", got, start)
	}
	if got := Disruption(write(`{"started_at":"2026-11-29T16:00:00.000Z","graceful_termination":true}`, quit)); !got.Equal(quit) {
		t.Fatalf("quit app: got %v, want the quit time %v", got, quit)
	}
	if !Disruption(filepath.Join(dir, "missing.json")).IsZero() || !Disruption(write(`not json`, quit)).IsZero() {
		t.Fatal("missing or corrupt record must read as no known disruption")
	}
}
