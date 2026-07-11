package main

import (
	"strings"
	"testing"

	"github.com/example-org/private-repo/internal/memory"
)

func TestBuildMemorySeed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// No memory yet -> empty seed (so a no-signal run leaves the prompt alone).
	if seed, n := buildMemorySeed("fix the flaky retry", 5); seed != "" || n != 0 {
		t.Errorf("empty store: seed=%q n=%d, want empty/0", seed, n)
	}

	if _, err := memory.Add(memory.Entry{
		Project: "beacon", Kind: memory.KindFix,
		Text: "the flaky retry race was a missing mutex on the stdin queue",
	}); err != nil {
		t.Fatal(err)
	}

	seed, n := buildMemorySeed("fix the flaky retry race", 5)
	if n != 1 {
		t.Fatalf("seed count = %d, want 1", n)
	}
	// The seed must carry the sibling project's lesson + name (the moat).
	if !strings.Contains(seed, "beacon") || !strings.Contains(seed, "missing mutex") {
		t.Errorf("seed missing the cross-project lesson:\n%s", seed)
	}
	// And frame it as advisory, not gospel.
	if !strings.Contains(strings.ToLower(seed), "other projects") {
		t.Errorf("seed should label the lessons as from other projects:\n%s", seed)
	}
}
