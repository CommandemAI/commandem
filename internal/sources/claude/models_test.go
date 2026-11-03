package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func writeModelCatalogFile(t *testing.T, name, body string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	dir := filepath.Join(home, "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

const fixtureCatalogBody = `{"version":2,"fetchedAt":1791941286198,"catalog":{"surface":"cc","config":{"id":"cc","models":[
	{"id":"claude-opus-5-5","short_name":"Opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"},{"id":"xhigh"},{"id":"max"}]}},
	{"id":"claude-fable-5-1","short_name":"Fable","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"},{"id":"xhigh"},{"id":"max"}]}},
	{"id":"claude-sonnet-5-5","short_name":"Sonnet","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"},{"id":"xhigh"},{"id":"max"}]}},
	{"id":"claude-haiku-5-5","short_name":"Haiku","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"},{"id":"xhigh"},{"id":"max"}]}},
	{"id":"claude-haiku-4-5-20251001","short_name":"Haiku","section":"overflow","thinking":{"type":"none"}},
	{"id":"claude-sonnet-5","short_name":"Sonnet","section":"overflow","thinking":{"type":"none"}}
]}}}`

func TestModelsReadsMainSectionOrderedWithEffortTiers(t *testing.T) {
	writeModelCatalogFile(t, "abc-cc.json", fixtureCatalogBody)
	cat, err := Models()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"opus", "fable", "sonnet", "haiku"}
	if len(cat.Models) != len(want) {
		t.Fatalf("models = %v, want %v", cat.Models, want)
	}
	for i := range want {
		if cat.Models[i] != want[i] {
			t.Fatalf("models = %v, want %v (catalog display order, overflow excluded)", cat.Models, want)
		}
	}
	gotOpus := cat.Efforts["opus"]
	wantOpus := []string{"low", "medium", "high", "xhigh", "max"}
	if len(gotOpus) != len(wantOpus) {
		t.Fatalf("opus efforts = %v, want %v", gotOpus, wantOpus)
	}
	for i := range wantOpus {
		if gotOpus[i] != wantOpus[i] {
			t.Fatalf("opus efforts = %v, want %v", gotOpus, wantOpus)
		}
	}
	if cat.FetchedAt != 1791941286198 {
		t.Fatalf("fetchedAt = %d, want passthrough", cat.FetchedAt)
	}
}

func TestModelsIgnoresPublishedSignedManifest(t *testing.T) {
	home := writeModelCatalogFile(t, "abc-cc.json", fixtureCatalogBody)
	signed := `{"version":2,"fetchedAt":9999999999999,"etag":"x","source":"hosted","documentBytes":"eyJub3QiOiJhLWNjLWNhdGFsb2cifQ=="}`
	if err := os.WriteFile(filepath.Join(home, "cache", "model-catalog", "published-deadbeef.json"), []byte(signed), 0o644); err != nil {
		t.Fatal(err)
	}
	floor := `{"version":1,"sources":{}}`
	if err := os.WriteFile(filepath.Join(home, "cache", "model-catalog", "published-floor.json"), []byte(floor), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := Models()
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Models) != 4 {
		t.Fatalf("models = %v, want the 4-model cc catalog untouched by the published-* files", cat.Models)
	}
}

func TestModelsNewestFetchedAtWinsAcrossMultipleCatalogFiles(t *testing.T) {
	home := writeModelCatalogFile(t, "old-cc.json",
		`{"fetchedAt":100,"catalog":{"surface":"cc","config":{"models":[{"short_name":"Opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"high"}]}}]}}}`)
	newer := `{"fetchedAt":200,"catalog":{"surface":"cc","config":{"models":[{"short_name":"Fable","section":"main","thinking":{"type":"effort","effort_options":[{"id":"max"}]}}]}}}`
	if err := os.WriteFile(filepath.Join(home, "cache", "model-catalog", "new-cc.json"), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := Models()
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Models) != 1 || cat.Models[0] != "fable" {
		t.Fatalf("models = %v, want the newest-fetched catalog (fable) to win", cat.Models)
	}
}

func TestModelsMissingCacheIsEmptyNotError(t *testing.T) {
	writeModelCatalogFile(t, "", "")
	cat, err := Models()
	if err != nil {
		t.Fatalf("missing cache must be a normal empty state, got %v", err)
	}
	if len(cat.Models) != 0 {
		t.Fatalf("models = %v, want empty", cat.Models)
	}
}

func TestModelsMalformedCatalogFileIsSkippedNotFatal(t *testing.T) {
	// A single corrupt file must not break the whole catalog read (and
	// must never break /api/chat/options, which chat.go depends on to
	// render the composer); a good file alongside it still wins.
	home := writeModelCatalogFile(t, "good-cc.json", fixtureCatalogBody)
	if err := os.WriteFile(filepath.Join(home, "cache", "model-catalog", "bad-cc.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := Models()
	if err != nil {
		t.Fatalf("a malformed sibling file must not fail the read, got %v", err)
	}
	if len(cat.Models) != 4 {
		t.Fatalf("models = %v, want the good catalog file's 4 models", cat.Models)
	}
}

func TestModelCatalogCommonEffortsUsesFirstNonEmptyModel(t *testing.T) {
	writeModelCatalogFile(t, "abc-cc.json", fixtureCatalogBody)
	cat, err := Models()
	if err != nil {
		t.Fatal(err)
	}
	common := cat.CommonEfforts()
	want := []string{"low", "medium", "high", "xhigh", "max"}
	if len(common) != len(want) {
		t.Fatalf("common efforts = %v, want %v", common, want)
	}
}

func TestParseModelCatalogFileKeepsExactIDs(t *testing.T) {
	raw := `{"fetchedAt":1,"catalog":{"surface":"cc","config":{"models":[
	{"id":"claude-fable-5-1","name":"Fable 5.1","short_name":"Fable","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"max"}]}},
	{"id":"claude-fable-5","name":"Fable 5","short_name":"Fable","section":"overflow"}]}}}`
	cat, _, err := parseModelCatalogFile([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Models) != 1 || cat.Models[0] != "fable" || len(cat.Entries) != 2 {
		t.Fatalf("models %v entries %v", cat.Models, cat.Entries)
	}
	if e := cat.Entries[0]; e.ID != "claude-fable-5-1" || e.Alias != "fable" || e.Section != "main" || len(e.Efforts) != 2 {
		t.Fatalf("entry %+v", e)
	}
	if cat.Entries[1].Section != "overflow" {
		t.Fatalf("overflow entry lost: %+v", cat.Entries[1])
	}
}
