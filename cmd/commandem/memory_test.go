package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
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

func TestMemoryImportPrivacyFilterDropsIgnoredPathsAndCredentials(t *testing.T) {
	credential := "sk-" + "ant-" + "abcdefghijklmnopqrstuv"
	turns := []sessiongraph.ConvTurn{
		{Role: "user", Text: "keep this reusable provider lesson"},
		{Role: "user", Text: "read secrets.env before continuing"},
		{Role: "assistant", Text: "token=" + credential},
	}
	got := filterPrivateTurns(turns, []string{"secrets.env"})
	if len(got) != 1 || got[0].Text != turns[0].Text {
		t.Fatalf("private turn filter = %+v, want only safe turn", got)
	}
}

func TestParseImportEntriesRejectsCredentialBearingLesson(t *testing.T) {
	credential := "sk-" + "ant-" + "abcdefghijklmnopqrstuv"
	raw := `[
{"kind":"fix","text":"Keep this reusable fix","tags":["safe"]},
{"kind":"mistake","text":"The token was ` + credential + `","tags":["secret"]}
]`
	got := parseImportEntries(raw)
	if len(got) != 1 || got[0].Text != "Keep this reusable fix" {
		t.Fatalf("parsed imports = %+v, want only safe lesson", got)
	}
}

func TestMemoryImportKeyDeduplicatesAcrossProviderProfiles(t *testing.T) {
	first := memoryImportKey("Project", "Use one provider-neutral inventory")
	second := memoryImportKey("project", "  use  one provider-neutral inventory  ")
	if first != second {
		t.Fatalf("equivalent lesson keys differ: %q != %q", first, second)
	}
}
