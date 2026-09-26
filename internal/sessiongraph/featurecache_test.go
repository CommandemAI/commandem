package sessiongraph

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFeatureCacheInvalidatesOnTranscriptChangeAndParserRevision(t *testing.T) {
	dir := t.TempDir()
	transcript := filepath.Join(dir, "s.jsonl")
	cachePath := filepath.Join(dir, "cache.json")
	if err := os.WriteFile(transcript, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := LoadFeatureCache(cachePath)
	c.Put(transcript, "parser-v1", "/project", SessionData{ID: "s", Title: "one"})
	if _, _, ok := c.Get(transcript, "parser-v1"); !ok {
		t.Fatal("fresh entry missed")
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadFeatureCache(cachePath)
	if data, cwd, ok := reloaded.Get(transcript, "parser-v1"); !ok || data.Title != "one" || cwd != "/project" {
		t.Fatalf("reload = %+v %q %v", data, cwd, ok)
	}
	if _, _, ok := reloaded.Get(transcript, "parser-v2"); ok {
		t.Fatal("parser revision reused stale features")
	}
	if err := os.WriteFile(transcript, []byte("changed-size"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := reloaded.Get(transcript, "parser-v1"); ok {
		t.Fatal("changed transcript reused stale features")
	}
}
