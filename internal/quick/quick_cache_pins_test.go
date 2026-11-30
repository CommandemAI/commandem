package quick

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Noise corpus: every "noise" row is an automated message that must be
// filtered; every "keep" row is a LOOKALIKE real prompt that must survive.
func TestIsNoiseCorpus(t *testing.T) {
	noise := []string{
		"⟳ commandem automatic v1: operator_note\n\nplease check the queue",
		"⟳ commandem automatic v1: resume",
		"  ⟳ Commandem automatic v2: whatever",
		"[operator] pull main before landing",
		"[Operator] stop the soak",
		"[note from @admiral] (From another agent lane, not the owner.)\n\ncheck the queue",
		"The model was temporarily unavailable. Please continue the previously accepted request from where you left off.",
		"the model was temporarily unavailable. please continue the previously accepted request from where you left off.",
	}
	keep := []string{
		"why was the model temporarily unavailable yesterday?",
		"operator precedence in the parser looks wrong, fix it",
		"add an [operator] field to the config struct",
		"[note] remember to bump the version",
		"the commandem automatic retry logic: is it bounded?",
		"Please continue the refactor of the tokenizer",
		"what does the ⟳ glyph mean in the status bar?",
		"The model router should be temporarily disabled for local runs",
		"fix the operator note rendering in chat",
	}
	for _, s := range noise {
		if !IsNoise(s) {
			t.Errorf("IsNoise(%q) = false, want true", s)
		}
	}
	for _, s := range keep {
		if IsNoise(s) {
			t.Errorf("IsNoise(%q) = true, want false (real prompt)", s)
		}
	}
}

func TestIDsStable(t *testing.T) {
	a := FrequentID("  Fix the   Bug. ")
	b := FrequentID("fix the bug")
	if a != b || !strings.HasPrefix(a, "freq:") || len(a) != len("freq:")+12 {
		t.Fatalf("ids: %q %q", a, b)
	}
	if FrequentID("fix the other bug") == a {
		t.Fatal("different text must differ")
	}
	if SavedID("review-diff") != "saved:review-diff" {
		t.Fatal(SavedID("review-diff"))
	}
}

func TestPinsRoundTripAndCeilingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "quick_pins.json")
	const h = "aaaaaaaaaaaa"
	if err := AddPin(path, "proj", h, Pin{ID: "saved:x", Section: "saved", Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := AddPin(path, "proj", h, Pin{ID: "saved:x", Section: "saved", Title: "x"}); err != nil {
		t.Fatal(err) // idempotent
	}
	if err := AddPin(path, "proj", h, Pin{ID: "freq:abc", Section: "frequent", Title: "t", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	pl, err := ListPins(path, "proj", h)
	if err != nil || len(pl.Pins) != 2 || pl.Pins[0].ID != "saved:x" {
		t.Fatalf("pins=%+v err=%v", pl, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
	if removed, err := RemovePin(path, "proj", h, "saved:x"); err != nil || !removed {
		t.Fatalf("remove: %v %v", removed, err)
	}
	if removed, _ := RemovePin(path, "proj", h, "saved:x"); removed {
		t.Fatal("second remove must report not removed")
	}

	future := `{"schema_version":99,"projects":{"proj":{"workdir_hash":"aaaaaaaaaaaa","pins":[{"id":"freq:z","section":"frequent","title":"z"}]}}}`
	os.WriteFile(path, []byte(future), 0o600)
	if pl, err := ListPins(path, "proj", h); err != nil || len(pl.Pins) != 1 {
		t.Fatalf("future read: %v %v", pl, err)
	}
	if err := AddPin(path, "proj", h, Pin{ID: "saved:y", Section: "saved"}); err == nil {
		t.Fatal("write over newer schema must be refused")
	}
	if b, _ := os.ReadFile(path); string(b) != future {
		t.Fatal("newer-schema file was modified")
	}

	os.WriteFile(path, []byte("{not json"), 0o600)
	pl, err = ListPins(path, "proj", h)
	if err != nil || len(pl.Pins) != 0 || !pl.Recovered {
		t.Fatalf("corrupt read must report Recovered: %+v %v", pl, err)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("corrupt bytes not quarantined: %v", err)
	}
	if err := AddPin(path, "proj", h, Pin{ID: "saved:y", Section: "saved"}); err != nil {
		t.Fatal(err)
	}
}

func TestPinsRejectedForReusedNameDifferentFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quick_pins.json")
	AddPin(path, "proj", "folderA", Pin{ID: "freq:a", Section: "frequent", Title: "secret A", Text: "secret A"})
	pl, _ := ListPins(path, "proj", "folderB")
	if len(pl.Pins) != 0 || !pl.Rejected {
		t.Fatalf("other folder must not see the pins: %+v", pl)
	}
	// Writing from the new folder replaces, never merges.
	AddPin(path, "proj", "folderB", Pin{ID: "saved:b", Section: "saved"})
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "secret A") {
		t.Fatal("old folder's pin text survived a write from the new folder")
	}
}

func TestPurgeFrequentPinsKeepsOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quick_pins.json")
	AddPin(path, "p", "h", Pin{ID: "freq:a", Section: "frequent", Title: "t", Text: "t"})
	AddPin(path, "p", "h", Pin{ID: "check", Section: "scripts", Title: "check"})
	if n, err := PurgeFrequentPins(path, "p"); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	pl, _ := ListPins(path, "p", "h")
	if len(pl.Pins) != 1 || pl.Pins[0].ID != "check" {
		t.Fatalf("%+v", pl)
	}
}

func TestResolvePinsUnavailableAndFrequentSelfContained(t *testing.T) {
	now := time.Now()
	pins := []Pin{
		{ID: "saved:gone", Section: "saved", Title: "gone", PinnedAt: now},
		{ID: "saved:here", Section: "saved", Title: "here", PinnedAt: now},
		{ID: "check", Section: "scripts", Title: "check", PinnedAt: now},
		{ID: "script:old", Section: "scripts", Title: "old", PinnedAt: now},
		{ID: "freq:abc", Section: "frequent", Title: "do it", Text: "do it", PinnedAt: now},
	}
	saved := SavedSection{Section: OK(), Items: []SavedItem{{ID: "saved:here", Name: "here", NeedsInput: true}}}
	scripts := ScriptsSection{Section: OK(), Items: []ScriptItem{{ID: "check", Name: "check", Kind: ScriptKindManifest, Command: "go test"}}}
	got := ResolvePins(pins, saved, scripts)
	if got.Status != StatusOK || len(got.Items) != 5 {
		t.Fatalf("%+v", got)
	}
	avail := map[string]bool{}
	for _, it := range got.Items {
		avail[it.ID] = it.Available
		if !it.Available && it.Reason == "" {
			t.Errorf("%s unavailable without reason", it.ID)
		}
	}
	want := map[string]bool{"saved:gone": false, "saved:here": true, "check": true, "script:old": false, "freq:abc": true}
	for k, v := range want {
		if avail[k] != v {
			t.Errorf("available[%s]=%v want %v", k, avail[k], v)
		}
	}
	if e := ResolvePins(nil, saved, scripts); e.Status != StatusEmpty || len(e.Items) != 0 || e.Items == nil {
		t.Fatalf("empty: %+v", e)
	}
}

func TestMarkPinned(t *testing.T) {
	f := FrequentSection{Section: OK(), Items: []FrequentItem{{ID: "freq:a"}, {ID: "freq:b"}}}
	s := SavedSection{Section: OK(), Items: []SavedItem{{ID: "saved:x"}}}
	c := ScriptsSection{Section: OK(), Items: []ScriptItem{{ID: "check"}}}
	MarkPinned(map[string]bool{"freq:b": true, "saved:x": true, "check": true}, &f, &s, &c)
	if f.Items[0].Pinned || !f.Items[1].Pinned || !s.Items[0].Pinned || !c.Items[0].Pinned {
		t.Fatalf("%+v %+v %+v", f, s, c)
	}
}

func TestBoostFrequentBoundedNotFilter(t *testing.T) {
	items := []FrequentItem{
		{ID: "1", Text: "a", Score: 1.0, Agent: "claude", Reason: "r"},
		{ID: "2", Text: "b", Score: 0.9, Agent: "codex", Profile: "work", Reason: "r"},
		{ID: "3", Text: "c", Score: 0.1, Agent: "gemini"},
	}
	out := BoostFrequent(items, "codex", "work", 6)
	if len(out) != 3 {
		t.Fatalf("boost must never filter: %d", len(out))
	}
	if out[0].ID != "2" {
		t.Fatalf("codex/work item should rank first: %+v", out)
	}
	if !strings.Contains(out[0].Reason, "ranking only") {
		t.Errorf("reason must disclose boost: %q", out[0].Reason)
	}
	// Bounded: a tiny-score match cannot leapfrog a far larger one.
	out = BoostFrequent(items, "gemini", "", 6)
	if out[0].ID != "1" {
		t.Fatalf("boost must be bounded: %+v", out)
	}
	// No agent: unchanged order, no reason edits.
	out = BoostFrequent(items, "", "", 6)
	if out[0].ID != "1" || strings.Contains(out[0].Reason, "boosted") {
		t.Fatalf("%+v", out)
	}
	// Truncates to limit.
	if got := BoostFrequent(items, "", "", 2); len(got) != 2 {
		t.Fatalf("limit: %d", len(got))
	}
}

func TestCacheRoundTripKeyingCorruptAndCeiling(t *testing.T) {
	dir := t.TempDir()
	const h = "aaaaaaaaaaaa"
	p1 := CachePath(dir, "Proj", h, "claude", "work")
	p2 := CachePath(dir, "Proj", h, "claude", "")
	p3 := CachePath(dir, "Proj/../x", h, "claude", "work")
	p4 := CachePath(dir, "Proj", "bbbbbbbbbbbb", "claude", "work")
	if p1 == p2 || p1 == p3 || p1 == p4 || filepath.Dir(p3) != filepath.Dir(p1) {
		t.Fatalf("keys: %s %s %s %s", p1, p2, p3, p4)
	}
	if c, err := ReadCache(p1, h); c != nil || err != nil {
		t.Fatalf("absent: %v %v", c, err)
	}
	q := Quick{Project: "Proj", Frequent: FrequentSection{Section: OK(), Items: []FrequentItem{{ID: "freq:a", Text: "hi"}}}}
	if err := WriteCache(p1, "Proj", h, "abc1234", q, time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p1); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	c, err := ReadCache(p1, h)
	if err != nil || c == nil || c.Quick.Frequent.Items[0].Text != "hi" || c.CachedAt.Unix() != 1000 || c.Head != "abc1234" {
		t.Fatalf("%+v %v", c, err)
	}
	if c, _ := ReadCache(p1, "bbbbbbbbbbbb"); c != nil {
		t.Fatal("a cache written for another folder must be rejected")
	}
	os.WriteFile(p1, []byte("garbage"), 0o600)
	if c, err := ReadCache(p1, h); c != nil || err != nil {
		t.Fatalf("corrupt must read as empty: %v %v", c, err)
	}
	if _, err := os.Stat(p1 + ".corrupt"); err != nil {
		t.Fatal("not quarantined")
	}
	future := `{"schema_version":99}`
	os.WriteFile(p1, []byte(future), 0o600)
	if c, err := ReadCache(p1, h); c != nil || err != nil {
		t.Fatalf("future must read as empty: %v %v", c, err)
	}
	if err := WriteCache(p1, "Proj", h, "", q, time.Now()); err == nil {
		t.Fatal("must refuse to overwrite a newer-schema cache")
	}
	if b, _ := os.ReadFile(p1); string(b) != future {
		t.Fatal("future cache clobbered")
	}
}

func TestPurgeCacheByProject(t *testing.T) {
	dir := t.TempDir()
	q := Quick{}
	WriteCache(CachePath(dir, "A", "h", "", ""), "A", "h", "", q, time.Now())
	WriteCache(CachePath(dir, "A", "h", "codex", "w"), "A", "h", "", q, time.Now())
	WriteCache(CachePath(dir, "B", "h", "", ""), "B", "h", "", q, time.Now())
	if n, err := PurgeCache(dir, "A"); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if e, _ := os.ReadDir(dir); len(e) != 1 {
		t.Fatalf("B must survive: %v", e)
	}
}

func TestWithholdSensitiveDropsPromptsAndContext(t *testing.T) {
	q := Quick{
		Frequent: FrequentSection{Section: OK(), Items: []FrequentItem{{ID: "freq:a", Text: "secret plan"}}},
		Context:  ContextSection{Section: OK(), Items: []ContextItem{{Key: "diff", Preview: "secret diff"}}},
		Saved:    SavedSection{Section: OK(), Items: []SavedItem{{ID: "saved:x"}}},
	}
	w := WithholdSensitive(q, "restricted")
	if len(w.Frequent.Items) != 0 || w.Frequent.Status != StatusUnavailable || !strings.Contains(w.Frequent.Reason, "restricted") {
		t.Fatalf("%+v", w.Frequent)
	}
	if len(w.Context.Items) != 0 || w.Context.Status != StatusUnavailable {
		t.Fatalf("%+v", w.Context)
	}
	if len(w.Saved.Items) != 1 || len(q.Frequent.Items) != 1 || len(q.Context.Items) != 1 {
		t.Fatal("saved must be kept and input must not be mutated")
	}
}
