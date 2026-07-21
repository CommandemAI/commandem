package lastaction

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type fakeProvider struct {
	reply string
	err   error
}

func (f fakeProvider) Name() string                  { return "fake" }
func (f fakeProvider) Available() bool               { return true }
func (f fakeProvider) CostPerMillionTokens() float64 { return 0 }
func (f fakeProvider) Query(string, int) (string, error) {
	return f.reply, f.err
}

func TestSummarizeParsing(t *testing.T) {
	cases := []struct {
		reply string
		want  string
	}{
		{"rotated the session key", "rotated the session key"},
		{"  rotated the key.  ", "rotated the key"},          // trailing punct + trim
		{"\"added a pricing hero\"", "added a pricing hero"}, // stripped quotes
		{"added a hero\nand more chatter", "added a hero"},   // first line only
		{"", ""}, // empty -> reject
		{"this is a very long rambling answer that clearly overshot the six word budget by a lot indeed", ""}, // too long -> reject
	}
	for _, c := range cases {
		got := summarize(fakeProvider{reply: c.reply}, "committed something")
		if got != c.want {
			t.Errorf("summarize(%q) = %q, want %q", c.reply, got, c.want)
		}
	}
}

// Summary reads a cached entry and, with background OFF, never enqueues/spawns.
func TestSummaryCacheHitNoBackground(t *testing.T) {
	dir := t.TempDir()
	support := filepath.Join(dir, "support")
	t.Setenv("COMMANDEM_HOME", support)
	// Reset package state for the isolated support dir.
	mu.Lock()
	loaded, background, cache, queue = false, false, nil, map[string]struct{}{}
	mu.Unlock()

	action := "committed rotate the key"
	// Seed the cache file directly.
	_ = os.MkdirAll(support, 0o755)
	seed := map[string]string{actionKey(action): "rotated the key"}
	data, _ := json.Marshal(seed)
	if err := os.WriteFile(cachePath(), data, 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if got := Summary(action); got != "rotated the key" {
		t.Errorf("cache hit: Summary = %q, want %q", got, "rotated the key")
	}
	// A miss with background OFF returns "" and does NOT enqueue.
	if got := Summary("committed something else"); got != "" {
		t.Errorf("miss (bg off): Summary = %q, want empty", got)
	}
	mu.Lock()
	n := len(queue)
	mu.Unlock()
	if n != 0 {
		t.Errorf("background off must not enqueue; queue has %d", n)
	}
}
