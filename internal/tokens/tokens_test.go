package tokens

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestModelFamily(t *testing.T) {
	cases := map[string]string{
		"claude-opus-4-8":   "Opus",
		"claude-opus-4-7":   "Opus",
		"claude-sonnet-4-6": "Sonnet",
		"claude-haiku-4-5":  "Haiku",
		"claude-fable-5":    "Other",
		"<synthetic>":       "Other",
		"":                  "Other",
	}
	for in, want := range cases {
		if got := ModelFamily(in); got != want {
			t.Errorf("ModelFamily(%q) = %q, want %q", in, got, want)
		}
	}
}

// Cost must be cache-aware and per-model: a cache read is far cheaper than
// fresh input, and Opus is priced well above Sonnet.
func TestCostCacheAware(t *testing.T) {
	// 1M cache-read tokens on Opus: 1M * 0.5/1M = $0.50 (0.1x the $5 input).
	if got := Cost(Usage{CacheRead: 1_000_000}, "Opus"); got != 0.5 {
		t.Errorf("Opus cache-read cost = %v, want 0.5", got)
	}
	// 1M fresh input on Opus is $5; on Sonnet $3 -- Opus ~1.7x.
	opus := Cost(Usage{Input: 1_000_000}, "Opus")
	sonnet := Cost(Usage{Input: 1_000_000}, "Sonnet")
	if opus != 5 || sonnet != 3 {
		t.Errorf("input cost opus=%v sonnet=%v, want 5 and 3", opus, sonnet)
	}
	// A cache read must be an order of magnitude cheaper than the same tokens
	// as fresh input -- the whole point of cache-aware pricing.
	fresh := Cost(Usage{Input: 1_000_000}, "Sonnet")
	cached := Cost(Usage{CacheRead: 1_000_000}, "Sonnet")
	if !(cached*5 < fresh) {
		t.Errorf("cache read (%v) must be far below fresh input (%v)", cached, fresh)
	}
}

func TestCacheHitRate(t *testing.T) {
	r := Row{Usage: Usage{Input: 100, CacheRead: 900, Output: 500}}
	// 900 / (100 + 0 + 900) = 0.9; output excluded.
	if got := r.CacheHitRate(); got != 0.9 {
		t.Errorf("CacheHitRate = %v, want 0.9", got)
	}
	if got := (Row{}).CacheHitRate(); got != 0 {
		t.Errorf("empty CacheHitRate = %v, want 0", got)
	}
}

// TestBuild seeds a fake ~/.claude transcript for one project and checks the
// by-project / by-session / by-model / total folds, including that a single
// session spanning two models attributes cost to each correctly.
func TestBuild(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	workingDir := "/tmp/demo-proj"
	dir := filepath.Join(home, ".claude", "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// One session, two assistant turns: an Opus turn and a Sonnet turn.
	transcript := `{"type":"user","message":{"role":"user","content":"hi"},"timestamp":"2026-07-20T10:00:00Z"}
{"type":"assistant","message":{"role":"assistant","model":"claude-opus-4-8","content":[{"type":"text","text":"a"}],"usage":{"input_tokens":1000,"output_tokens":200,"cache_read_input_tokens":5000}},"timestamp":"2026-07-20T10:00:01Z"}
{"type":"assistant","message":{"role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"b"}],"usage":{"input_tokens":500,"output_tokens":100}},"timestamp":"2026-07-20T10:00:02Z"}`
	if err := os.WriteFile(filepath.Join(dir, "sess-1.jsonl"), []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}

	rep := Build([]Project{{Name: "demo", WorkingDir: workingDir}}, time.Time{})

	if len(rep.ByProject) != 1 || rep.ByProject[0].Project != "demo" {
		t.Fatalf("ByProject = %+v, want one 'demo' row", rep.ByProject)
	}
	if rep.Total.Turns != 2 {
		t.Errorf("Total.Turns = %d, want 2", rep.Total.Turns)
	}
	if rep.Total.Sessions != 1 {
		t.Errorf("Total.Sessions = %d, want 1", rep.Total.Sessions)
	}
	// Total input = 1000 + 500 = 1500; cache_read = 5000; output = 300.
	if rep.Total.Usage.Input != 1500 || rep.Total.Usage.CacheRead != 5000 || rep.Total.Usage.Output != 300 {
		t.Errorf("Total.Usage = %+v", rep.Total.Usage)
	}
	// By-model must split the two families.
	if len(rep.ByModel) != 2 {
		t.Fatalf("ByModel = %+v, want Opus + Sonnet", rep.ByModel)
	}
	var opus, sonnet *Row
	for i := range rep.ByModel {
		switch rep.ByModel[i].Model {
		case "Opus":
			opus = &rep.ByModel[i]
		case "Sonnet":
			sonnet = &rep.ByModel[i]
		}
	}
	if opus == nil || sonnet == nil {
		t.Fatalf("missing a model row: %+v", rep.ByModel)
	}
	// Opus cost: (1000*5 + 5000*0.5 + 200*25)/1e6 = (5000+2500+5000)/1e6.
	wantOpus := (1000*5.0 + 5000*0.5 + 200*25.0) / 1e6
	if opus.CostUSD != wantOpus {
		t.Errorf("Opus cost = %v, want %v", opus.CostUSD, wantOpus)
	}
	// The session row's dominant model is Opus (it moved the most bytes).
	if len(rep.BySession) != 1 || rep.BySession[0].Model != "Opus" {
		t.Errorf("BySession dominant model = %+v, want Opus", rep.BySession)
	}
	// Total cost = sum of both model costs (no double-count).
	if rep.Total.CostUSD != opus.CostUSD+sonnet.CostUSD {
		t.Errorf("Total cost %v != opus+sonnet %v", rep.Total.CostUSD, opus.CostUSD+sonnet.CostUSD)
	}
}

// A `since` in the future filters everything out (no billable turns in-window).
func TestBuildSinceFilter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	workingDir := "/tmp/demo2"
	dir := filepath.Join(home, ".claude", "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcript := `{"type":"assistant","message":{"role":"assistant","model":"claude-opus-4-8","usage":{"input_tokens":100,"output_tokens":10}},"timestamp":"2026-07-20T10:00:01Z"}`
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	rep := Build([]Project{{Name: "demo2", WorkingDir: workingDir}}, future)
	if rep.Total.Turns != 0 || len(rep.BySession) != 0 {
		t.Errorf("future since must yield no turns, got %+v", rep.Total)
	}
}

// Opus 5.5 is priced below the Opus family row (Opus 5's $5/$25), so an exact
// model override must win, including for a dated snapshot id, and must not
// leak onto other Opus versions.
func TestCostForModelOpus55Override(t *testing.T) {
	in := Usage{Input: 1_000_000}
	if got := CostForModel(in, "claude-opus-5-5"); got != 4 {
		t.Errorf("opus 5.5 input = %v, want 4", got)
	}
	if got := CostForModel(Usage{Output: 1_000_000}, "claude-opus-5-5-20260922"); got != 20 {
		t.Errorf("dated opus 5.5 output = %v, want 20", got)
	}
	if got := CostForModel(Usage{CacheRead: 1_000_000}, "claude-opus-5-5"); got != 0.2 {
		t.Errorf("opus 5.5 cache read = %v, want 0.2", got)
	}
	if got := CostForModel(in, "claude-opus-5"); got != 5 {
		t.Errorf("opus 5 must keep the family rate, got %v", got)
	}
	if got := CostForModel(in, "claude-sonnet-5"); got != 3 {
		t.Errorf("sonnet must be unaffected, got %v", got)
	}
}

// A streamed Claude message is written as several JSONL lines that share
// message.id + requestId and repeat the SAME usage object (only output_tokens
// grows). Summing every line billed the cache-read context once per content
// block. The legacy report must count each message once, at its final usage.
//
// Fixture (real pattern, shortened): message A is 4 lines, 2 / 7 / 11052 / 0
// repeated three times then 2 / 441 / 11052 / 0; message B is one line.
//
//	per-line sum  = 4*(2+11052) + (7+7+7+441) + (1+5000+50) = 44,216+462+5,051 = 49,729
//	de-duplicated = (2+11052+441) + (1+5000+50)            = 11,495+5,051    = 16,546
func TestBuildCountsAStreamedMessageOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	workingDir := "/tmp/stream-proj"
	dir := filepath.Join(home, ".claude", "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := func(id, req string, out int, ts string) string {
		return `{"type":"assistant","requestId":"` + req + `","message":{"id":"` + id + `","role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":2,"output_tokens":` +
			strconv.Itoa(out) + `,"cache_read_input_tokens":11052}},"timestamp":"` + ts + `"}`
	}
	transcript := line("msg_A", "req_A", 7, "2026-07-20T10:00:01Z") + "\n" +
		line("msg_A", "req_A", 7, "2026-07-20T10:00:01Z") + "\n" +
		line("msg_A", "req_A", 7, "2026-07-20T10:00:02Z") + "\n" +
		line("msg_A", "req_A", 441, "2026-07-20T10:00:03Z") + "\n" +
		`{"type":"assistant","requestId":"req_B","message":{"id":"msg_B","role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"y"}],"usage":{"input_tokens":1,"output_tokens":50,"cache_creation_input_tokens":5000}},"timestamp":"2026-07-20T10:01:00Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sess-s.jsonl"), []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Build([]Project{{Name: "proj", WorkingDir: workingDir, Provider: "claude", Profile: "default", Home: filepath.Join(home, ".claude")}}, time.Time{})
	if got, want := rep.Total.Usage.Total(), int64(16546); got != want {
		t.Errorf("total tokens = %d, want %d (per-line sum would be 49729)", got, want)
	}
	if got, want := rep.Total.Turns, 2; got != want {
		t.Errorf("turns = %d, want %d distinct messages", got, want)
	}
	if got, want := rep.Total.Usage.Output, int64(491); got != want {
		t.Errorf("output = %d, want %d", got, want)
	}
}
