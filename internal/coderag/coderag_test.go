package coderag

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestSearchTermOverlapRanks builds a tiny git repo and confirms the
// term-overlap fallback (nil embed) ranks the topically-relevant file first.
func TestSearchTermOverlapRanks(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)

	write(t, dir, "lock.go", "package agents\n// Acquire serializes concurrent agent runs with a mutex lock\nfunc Acquire() {}\n")
	write(t, dir, "parser.go", "package parse\n// recursive descent parser building grammar tokens from source\nfunc Parse() {}\n")
	gitAdd(t, dir)

	results, st, err := Search(context.Background(), "proj", dir, "concurrent mutex lock for agent runs", 5, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Semantic {
		t.Error("nil embed must use the term-overlap fallback, not semantic")
	}
	if st.Files != 2 {
		t.Errorf("indexed %d files, want 2", st.Files)
	}
	if len(results) == 0 {
		t.Fatal("no results")
	}
	if results[0].File != "lock.go" {
		t.Errorf("top result = %s, want lock.go (the lock-relevant file)", results[0].File)
	}
}

func TestSearchSkipsNonGit(t *testing.T) {
	// A non-git dir: git ls-files errors -> Search surfaces it.
	if _, _, err := Search(context.Background(), "p", t.TempDir(), "anything", 5, nil, false); err == nil {
		t.Error("expected an error for a non-git directory")
	}
}

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func gitAdd(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "add", "-A")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSearchSemanticAndCache exercises the embedding path (skipped by the
// term-overlap test): a fake EmbedFn makes the lock-topic query nearest the
// lock chunk, st.Semantic flips true, and the per-chunk vectors are cached so a
// second query re-embeds only the query (not the chunks).
func TestSearchSemanticAndCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // isolate the on-disk vector cache
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	space := namespaceTestSpace(t, "synthetic-existing-cache-test")
	dir := t.TempDir()
	gitInit(t, dir)
	write(t, dir, "lock.go", "package a\n// mutex lock serializes concurrent runs\n")
	write(t, dir, "parser.go", "package b\n// grammar tokens recursive descent\n")
	gitAdd(t, dir)

	// A toy embedding: vector = [has-lock-word, has-parse-word]. Cosine then
	// ranks by topical match.
	embedCalls := 0
	embed := func(_ context.Context, text string) ([]float32, error) {
		embedCalls++
		lock := float32(0)
		parse := float32(0)
		if contains(text, "lock") || contains(text, "mutex") || contains(text, "concurrent") {
			lock = 1
		}
		if contains(text, "pars") || contains(text, "grammar") || contains(text, "token") {
			parse = 1
		}
		return []float32{lock, parse}, nil
	}

	results, st, err := SearchWithSpace(context.Background(), "proj", dir, "mutex lock concurrent", 5, embed, space, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Semantic {
		t.Fatal("embed provided -> st.Semantic should be true")
	}
	if len(results) == 0 || results[0].File != "lock.go" {
		t.Fatalf("semantic top = %+v, want lock.go first", results)
	}
	firstCalls := embedCalls

	// Second query: chunk vectors are cached on disk, so only the new query is
	// embedded (not the two chunks again).
	if _, _, err := SearchWithSpace(context.Background(), "proj", dir, "another lock question", 5, embed, space, false); err != nil {
		t.Fatal(err)
	}
	if delta := embedCalls - firstCalls; delta != 1 {
		t.Errorf("second query embedded %d times, want 1 (cache should serve the chunks)", delta)
	}

	// --reindex drops the cache: chunks get re-embedded.
	if _, _, err := SearchWithSpace(context.Background(), "proj", dir, "reindex lock", 5, embed, space, true); err != nil {
		t.Fatal(err)
	}
	if embedCalls <= firstCalls+1 {
		t.Error("--reindex should re-embed the chunks (cache dropped)")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
