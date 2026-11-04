package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/quick"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
)

type quickOut struct {
	Quick quick.Quick `json:"quick"`
}

func decodeQuick(t *testing.T, out string) quick.Quick {
	t.Helper()
	var d quickOut
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	return d.Quick
}

// fakeInventory swaps the transcript reader for a fixed set of sessions and
// counts calls.
func fakeInventory(t *testing.T, sessions []sessiongraph.ConvSession) *int {
	t.Helper()
	calls := 0
	old := quickGatherInventory
	quickGatherInventory = func(string, int, int) []sessiongraph.ConvSession {
		calls++
		return sessions
	}
	t.Cleanup(func() { quickGatherInventory = old })
	return &calls
}

func convSession(id, source, profile string, texts ...string) sessiongraph.ConvSession {
	s := sessiongraph.ConvSession{ID: id, Source: source, Profile: profile, LastActivity: time.Now()}
	for i, tx := range texts {
		s.Turns = append(s.Turns, sessiongraph.ConvTurn{Role: "user", Text: tx, TS: time.Now().Add(-time.Duration(i) * time.Minute)})
	}
	return s
}

func TestQuickLiveWritesCacheFiltersNoiseAndReportsTiming(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qlive")
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "",
		"refactor the tokenizer to stream tokens",
		"⟳ commandem automatic v1: operator_note\n\ncheck the queue now please",
		"[operator] land the branch",
		"The model was temporarily unavailable. Please continue the previously accepted request from where you left off.",
		"why was the model temporarily unavailable yesterday and what retried it",
	)})

	code, out := execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	q := decodeQuick(t, out)
	if q.Cache != "live" || q.SourceMS == nil || q.Pinned == nil {
		t.Fatalf("cache=%q source_ms=%v pinned=%v", q.Cache, q.SourceMS, q.Pinned)
	}
	texts := ""
	for _, it := range q.Frequent.Items {
		texts += it.Text + "\n"
		if !strings.HasPrefix(it.ID, "freq:") {
			t.Errorf("item missing id: %+v", it)
		}
	}
	for _, bad := range []string{"automatic", "[operator]", "Please continue the previously"} {
		if strings.Contains(texts, bad) {
			t.Errorf("noise %q survived in Frequent:\n%s", bad, texts)
		}
	}
	for _, good := range []string{"refactor the tokenizer", "why was the model temporarily unavailable"} {
		if !strings.Contains(texts, good) {
			t.Errorf("real prompt %q was dropped:\n%s", good, texts)
		}
	}
	// "pinned" must be emitted first in the raw JSON object.
	if i, j := strings.Index(out, `"pinned"`), strings.Index(out, `"frequent"`); i < 0 || j < 0 || i > j {
		t.Errorf("pinned must precede frequent in output")
	}
	entries, _ := os.ReadDir(filepath.Join(support.Dir(), "quick_cache"))
	if len(entries) != 1 {
		t.Fatalf("expected one cache file, got %v", entries)
	}
	if fi, _ := entries[0].Info(); fi.Mode().Perm() != 0o600 {
		t.Errorf("cache mode %v", fi.Mode().Perm())
	}
}

func TestQuickCachedNeverReadsTranscripts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := registerQuickProject(t, "qcached")
	calls := fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", "cached prompt from the live run")})

	if code, out := execVerb(t, "quick", cfg.Name, "--json"); code != 0 {
		t.Fatalf("seed run: %d %s", code, out)
	}
	if *calls != 1 {
		t.Fatalf("seed run scanned %d times", *calls)
	}

	// From here on any transcript read is a bug: fail the test if reached, and
	// make the on-disk transcript tree unreadable as a second control.
	quickGatherInventory = func(string, int, int) []sessiongraph.ConvSession {
		t.Fatal("--cached touched the transcript reader")
		return nil
	}
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(filepath.Join(claudeDir, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(claudeDir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(claudeDir, 0o755) })

	start := time.Now()
	code, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatalf("--cached exit %d: %s", code, out)
	}
	q := decodeQuick(t, out)
	if q.Cache != "cached" || !q.Stale || q.CachedAt == "" {
		t.Fatalf("cache=%q stale=%v cached_at=%q", q.Cache, q.Stale, q.CachedAt)
	}
	if len(q.Frequent.Items) != 1 || q.Frequent.Items[0].Text != "cached prompt from the live run" {
		t.Fatalf("frequent not served from cache: %+v", q.Frequent)
	}
	if q.SourceMS == nil || q.SourceMS.Frequent != 0 || q.SourceMS.Context != 0 {
		t.Errorf("source_ms must show no scan work: %+v", q.SourceMS)
	}
	if elapsed > 2*time.Second {
		t.Errorf("--cached took %v", elapsed)
	}
}

func TestQuickCachedEmptyStillShowsPins(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qempty")
	fakeInventory(t, nil)
	if code, out := execVerb(t, "quick", cfg.Name, "--pin", "check"); code != 0 {
		t.Fatalf("pin: %d %s", code, out)
	}
	quickGatherInventory = func(string, int, int) []sessiongraph.ConvSession {
		t.Fatal("--cached touched the transcript reader")
		return nil
	}
	code, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	q := decodeQuick(t, out)
	if q.Cache != "empty" {
		t.Fatalf("cache = %q", q.Cache)
	}
	if q.Pinned == nil || len(q.Pinned.Items) != 1 || q.Pinned.Items[0].ID != "check" || !q.Pinned.Items[0].Available {
		t.Fatalf("pins missing with empty cache: %+v", q.Pinned)
	}
	if q.Frequent.Status != quick.StatusUnavailable {
		t.Errorf("frequent = %+v", q.Frequent)
	}
}

func TestQuickPinUnpinFlow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qpin")
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", "run the focused tests for the parser")})

	if code, out := execVerb(t, "quick", cfg.Name, "--pin", "script:greet", "--json"); code != 0 || !strings.Contains(out, `"pinned": "script:greet"`) {
		t.Fatalf("pin script: %d %s", code, out)
	}
	_, live := execVerb(t, "quick", cfg.Name, "--json")
	freqID := quick.FrequentID("run the focused tests for the parser")
	if code, out := execVerb(t, "quick", cfg.Name, "--pin", freqID); code != 0 {
		t.Fatalf("pin frequent: %d %s", code, out)
	}
	if code, out := execVerb(t, "quick", cfg.Name, "--pin", "nope:nothing"); code == 0 {
		t.Fatalf("unknown id must fail: %s", out)
	}
	_ = live

	code, out := execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatal(out)
	}
	q := decodeQuick(t, out)
	if len(q.Pinned.Items) != 2 || q.Pinned.Items[0].ID != "script:greet" || q.Pinned.Items[1].ID != freqID {
		t.Fatalf("pinned: %+v", q.Pinned)
	}
	if q.Pinned.Items[1].Text != "run the focused tests for the parser" {
		t.Errorf("frequent pin must carry text: %+v", q.Pinned.Items[1])
	}
	flagged := 0
	for _, it := range q.Scripts.Items {
		if it.ID == "script:greet" && it.Pinned {
			flagged++
		}
	}
	for _, it := range q.Frequent.Items {
		if it.ID == freqID && it.Pinned {
			flagged++
		}
	}
	if flagged != 2 {
		t.Errorf("items in their own sections must be flagged pinned: %d", flagged)
	}

	// Target gone: remove the script from the manifest; the pin stays, unavailable.
	manifest := filepath.Join(cfg.WorkingDir, "commandem.toml")
	b, _ := os.ReadFile(manifest)
	os.WriteFile(manifest, []byte(strings.Replace(string(b), `name = "greet"`, `name = "greet2"`, 1)), 0o644)
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--json")
	q = decodeQuick(t, out)
	if len(q.Pinned.Items) != 2 || q.Pinned.Items[0].Available || q.Pinned.Items[0].Reason == "" {
		t.Fatalf("gone target should be unavailable, not vanish: %+v", q.Pinned.Items)
	}

	if code, out := execVerb(t, "quick", cfg.Name, "--unpin", "script:greet", "--json"); code != 0 || !strings.Contains(out, `"unpinned": "script:greet"`) {
		t.Fatalf("unpin: %d %s", code, out)
	}
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--json")
	if q = decodeQuick(t, out); len(q.Pinned.Items) != 1 {
		t.Fatalf("after unpin: %+v", q.Pinned)
	}
}

func TestQuickPinWritesRefusedForAgentAndPlugin(t *testing.T) {
	for _, args := range [][]string{
		{"quick", "p", "--pin", "check"}, {"quick", "p", "--unpin", "check"},
		{"quick", "p", "--pin=check"},
	} {
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		if refused, _ := agentSelfGate(args); !refused {
			t.Errorf("agentSelfGate must refuse %v", args)
		}
		t.Setenv("COMMANDEM_AGENT_RUN", "")
		t.Setenv("COMMANDEM_PLUGIN", "1")
		if refused, _ := pluginFleetGate(args); !refused {
			t.Errorf("pluginFleetGate must refuse %v", args)
		}
		t.Setenv("COMMANDEM_PLUGIN", "")
	}
	// Reads stay allowed.
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if refused, _ := agentSelfGate([]string{"quick", "p", "--cached", "--json"}); refused {
		t.Error("--cached is a read")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if refused, _ := pluginFleetGate([]string{"quick", "p", "--cached", "--json"}); refused {
		t.Error("--cached is a read for plugins")
	}
}

func TestQuickPinInsideAgentRunRefusedByVerbItself(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qagent")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _ := execVerb(t, "quick", cfg.Name, "--pin", "check"); code == 0 {
		t.Fatal("pin must be refused in an unattended run even without the dispatch gate")
	}
	if _, err := os.Stat(filepath.Join(support.Dir(), "quick_pins.json")); err == nil {
		t.Fatal("pins file written despite refusal")
	}
}

func TestQuickFlagsMutuallyExclusive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qexcl")
	for _, args := range [][]string{
		{"quick", cfg.Name, "--cached", "--pin", "check"},
		{"quick", cfg.Name, "--pin", "check", "--unpin", "check"},
		{"quick", cfg.Name, "--cached", "--render", "review-diff"},
	} {
		if code, _ := execVerb(t, args...); code != 2 {
			t.Errorf("%v exit %d, want 2", args, code)
		}
	}
}

func TestQuickAgentProfileBoostIsRankingOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qboost")
	fakeInventory(t, []sessiongraph.ConvSession{
		convSession("c1", "claude", "", "claude flavored prompt about the scheduler"),
		convSession("x1", "codex", "work", "codex flavored prompt about the scheduler"),
	})
	_, out := execVerb(t, "quick", cfg.Name, "--agent", "codex", "--profile", "work", "--json")
	q := decodeQuick(t, out)
	if len(q.Frequent.Items) != 2 {
		t.Fatalf("boost must not filter: %+v", q.Frequent.Items)
	}
	boosted := 0
	for _, it := range q.Frequent.Items {
		if strings.Contains(it.Reason, "ranking only") {
			boosted++
			if it.Agent != "codex" {
				t.Errorf("wrong item boosted: %+v", it)
			}
		}
	}
	if boosted != 1 {
		t.Errorf("exactly the codex item should carry the boost note: %+v", q.Frequent.Items)
	}
	// Cache is keyed by agent+profile: the unboosted key has no cache yet.
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--json")
	if q = decodeQuick(t, out); q.Cache != "empty" {
		t.Errorf("default key must not read the codex/work cache: %q", q.Cache)
	}
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--agent", "codex", "--profile", "work", "--json")
	if q = decodeQuick(t, out); q.Cache != "cached" {
		t.Errorf("codex/work key should hit: %q", q.Cache)
	}
}

func TestQuickRestrictedProjectDoesNotPersistPrompts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qrestricted")
	// Add [privacy] to the in-repo manifest AND the registry copy.
	for _, p := range []string{filepath.Join(cfg.WorkingDir, "commandem.toml"), filepath.Join(registry.Dir(), registry.Slug("qrestricted")+".toml")} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p, append(b, []byte("\n[privacy]\nclassification = \"restricted\"\n")...), 0o644)
	}
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", "draft the settlement memo for the client")})

	code, out := execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatal(out)
	}
	if q := decodeQuick(t, out); len(q.Frequent.Items) != 1 {
		t.Fatalf("live listing is unchanged: %+v", q.Frequent)
	}
	entries, _ := os.ReadDir(filepath.Join(support.Dir(), "quick_cache"))
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(support.Dir(), "quick_cache", e.Name()))
		if strings.Contains(string(b), "settlement memo") {
			t.Fatal("restricted project prompt text was persisted to the cache")
		}
	}
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--json")
	q := decodeQuick(t, out)
	if q.Frequent.Status != quick.StatusUnavailable || !strings.Contains(q.Frequent.Reason, "restricted") {
		t.Errorf("cached frequent = %+v", q.Frequent)
	}
	if code, _ := execVerb(t, "quick", cfg.Name, "--pin", quick.FrequentID("draft the settlement memo for the client")); code == 0 {
		t.Error("pinning a Frequent prompt (stores text) must be refused for restricted projects")
	}
}

// The cache holds redacted-but-personal prompt text and the pin file is
// per-machine UI state: neither belongs in the iCloud sync allowlist.
func TestQuickStateNotSynced(t *testing.T) {
	for _, f := range syncableFiles {
		if strings.HasPrefix(f, "quick") {
			t.Fatalf("%q must not be in syncableFiles", f)
		}
	}
}

// setClassification rewrites [privacy] in both the in-repo manifest and the
// registry copy (the two places a classification can live).
func setClassification(t *testing.T, cfg *registry.ProjectConfig, name, class string) {
	t.Helper()
	for _, p := range []string{filepath.Join(cfg.WorkingDir, "commandem.toml"), filepath.Join(registry.Dir(), registry.Slug(name)+".toml")} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if i := strings.Index(s, "\n[privacy]"); i >= 0 {
			s = s[:i]
		}
		os.WriteFile(p, []byte(s+"\n[privacy]\nclassification = \""+class+"\"\n"), 0o644)
	}
}

// Reviewer finding 1+2+3: cache and pin while unclassified, then reclassify.
// Neither --cached nor the pinned section may carry prompt text or Context.
func TestQuickReclassifiedProjectWithheldOnRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qflip")
	const prompt = "draft the merger term sheet for the board"
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", prompt)})
	os.WriteFile(filepath.Join(cfg.WorkingDir, "untracked-secret-plan.txt"), []byte("x"), 0o644) // shows in git status context

	if code, out := execVerb(t, "quick", cfg.Name, "--pin", quick.FrequentID(prompt)); code != 0 {
		t.Fatalf("pin while unclassified: %d %s", code, out)
	}
	if code, out := execVerb(t, "quick", cfg.Name, "--json"); code != 0 {
		t.Fatal(out)
	}
	_, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	if !strings.Contains(out, prompt) || !strings.Contains(out, "untracked-secret-plan") {
		t.Fatalf("precondition: unclassified cache should hold prompt and context:\n%s", out)
	}

	setClassification(t, cfg, cfg.Name, "restricted")

	for _, args := range [][]string{{"--cached", "--json"}, {"--json"}} {
		_, out = execVerb(t, append([]string{"quick", cfg.Name}, args...)...)
		for _, leak := range []string{prompt, "untracked-secret-plan"} {
			if args[0] == "--cached" && strings.Contains(out, leak) {
				t.Errorf("%v leaked %q:\n%s", args, leak, out)
			}
		}
		if strings.Contains(out, prompt) && args[0] == "--json" {
			// live frequent may show the prompt (not persisted); pins must not.
			q := decodeQuick(t, out)
			for _, it := range q.Pinned.Items {
				if strings.Contains(it.Text, "merger") || strings.Contains(it.Title, "merger") {
					t.Errorf("pinned item leaks prompt text: %+v", it)
				}
			}
		}
	}
	entries, _ := os.ReadDir(filepath.Join(support.Dir(), "quick_cache"))
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(support.Dir(), "quick_cache", e.Name()))
		if strings.Contains(string(b), "merger") || strings.Contains(string(b), "untracked-secret-plan") {
			t.Errorf("cache file %s still holds sensitive content", e.Name())
		}
	}
	if b, _ := os.ReadFile(filepath.Join(support.Dir(), "quick_pins.json")); strings.Contains(string(b), "merger") {
		t.Error("pin file still holds prompt text")
	}
}

// Finding 1: the in-repo manifest alone (what `privacy show` reads) counts.
func TestQuickClassificationFromInRepoManifestOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qmanifest")
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", "negotiate the acquisition price with the seller")})
	execVerb(t, "quick", cfg.Name, "--json")
	m := filepath.Join(cfg.WorkingDir, "commandem.toml")
	b, _ := os.ReadFile(m)
	os.WriteFile(m, append(b, []byte("\n[privacy]\nclassification = \"confidential\"\n")...), 0o644)
	_, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	if strings.Contains(out, "acquisition price") {
		t.Fatalf("manifest-only reclassification leaked:\n%s", out)
	}
}

// Finding 4: a reused project name must not inherit another folder's rows.
func TestQuickReusedNameDifferentFolderRejected(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qreuse")
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", "prompt belonging to the first folder")})
	execVerb(t, "quick", cfg.Name, "--pin", quick.FrequentID("prompt belonging to the first folder"))
	execVerb(t, "quick", cfg.Name, "--json")
	// Same name, different folder (re-register over it).
	other := registerQuickProject(t, "qreuse")
	if other.WorkingDir == cfg.WorkingDir {
		t.Fatal("fixture should use a new folder")
	}
	_, out := execVerb(t, "quick", "qreuse", "--cached", "--json")
	if strings.Contains(out, "first folder") {
		t.Fatalf("new folder inherited the old folder's rows:\n%s", out)
	}
	q := decodeQuick(t, out)
	if q.Cache != "empty" || !q.Pinned.Rejected || q.Pinned.Reason == "" {
		t.Fatalf("cache=%q pinned=%+v", q.Cache, q.Pinned)
	}
}

// Finding 5: cached payloads carry age and a HEAD comparison.
func TestQuickCachedReportsAgeAndHeadChange(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qfresh")
	fakeInventory(t, nil)
	execVerb(t, "quick", cfg.Name, "--json")
	_, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	q := decodeQuick(t, out)
	if q.AgeSeconds == nil || q.CachedHead == "" || q.Head != q.CachedHead || q.HeadChanged == nil || *q.HeadChanged {
		t.Fatalf("fresh: %+v", q)
	}
	run := func(args ...string) {
		if o, err := exec.Command("git", append([]string{"-C", cfg.WorkingDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, o)
		}
	}
	os.WriteFile(filepath.Join(cfg.WorkingDir, "new.go"), []byte("package main\n"), 0o644)
	run("add", "-A")
	run("commit", "-q", "-m", "second")
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--json")
	q = decodeQuick(t, out)
	if q.HeadChanged == nil || !*q.HeadChanged || q.Head == q.CachedHead {
		t.Fatalf("after commit: %+v", q)
	}
}

// Finding 6: a corrupt pin file is reported, not silently emptied.
func TestQuickCorruptPinsReported(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qcorrupt")
	fakeInventory(t, nil)
	execVerb(t, "quick", cfg.Name, "--pin", "check")
	pins := filepath.Join(support.Dir(), "quick_pins.json")
	os.WriteFile(pins, []byte("{broken"), 0o600)
	_, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	q := decodeQuick(t, out)
	if !q.Pinned.Recovered || !strings.Contains(q.Pinned.Reason, "corrupt") {
		t.Fatalf("corruption must be reported: %+v", q.Pinned)
	}
	if _, err := os.Stat(pins + ".corrupt"); err != nil {
		t.Fatal("corrupt bytes must be kept")
	}
}

// Finding 4: rename and remove purge the old name's prompt-bearing files.
func TestQuickRemovePurgesCacheAndPins(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qgone")
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", "remember this prompt text please")})
	execVerb(t, "quick", cfg.Name, "--pin", quick.FrequentID("remember this prompt text please"))
	execVerb(t, "quick", cfg.Name, "--json")
	if code, out := execVerb(t, "remove", cfg.Name); code != 0 {
		t.Fatalf("remove: %d %s", code, out)
	}
	entries, _ := os.ReadDir(filepath.Join(support.Dir(), "quick_cache"))
	if len(entries) != 0 {
		t.Errorf("cache survived remove: %v", entries)
	}
	if b, _ := os.ReadFile(filepath.Join(support.Dir(), "quick_pins.json")); strings.Contains(string(b), "remember this") {
		t.Error("pin text survived remove")
	}
}

// Fail closed: a manifest that exists but cannot be decoded must not read as
// non-sensitive, even if it says restricted.
func TestQuickUnreadableManifestFailsClosed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qbadtoml")
	const prompt = "outline the settlement strategy for counsel"
	fakeInventory(t, []sessiongraph.ConvSession{convSession("s1", "claude", "", prompt)})
	m := filepath.Join(cfg.WorkingDir, "commandem.toml")
	b, _ := os.ReadFile(m)
	os.WriteFile(m, append(b, []byte("\n[privacy]\nclassification = \"restricted\"\nbroken = = oops\n")...), 0o644)

	if code, out := execVerb(t, "quick", cfg.Name, "--json"); code != 0 {
		t.Fatal(out)
	}
	entries, _ := os.ReadDir(filepath.Join(support.Dir(), "quick_cache"))
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(support.Dir(), "quick_cache", e.Name()))
		if strings.Contains(string(b), "settlement strategy") || strings.Contains(string(b), "untracked") {
			t.Fatalf("undecodable manifest: prompt/context was persisted in %s", e.Name())
		}
	}
	_, out := execVerb(t, "quick", cfg.Name, "--cached", "--json")
	if strings.Contains(out, "settlement strategy") {
		t.Fatalf("leaked:\n%s", out)
	}
	if code, _ := execVerb(t, "quick", cfg.Name, "--pin", quick.FrequentID(prompt)); code == 0 {
		t.Error("frequent pin must be refused when the manifest is unreadable")
	}
}

// A project with no in-repo manifest at all falls back to the registry copy.
func TestQuickMissingManifestFallsBackToRegistry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qnomanifest")
	os.Remove(filepath.Join(cfg.WorkingDir, "commandem.toml"))
	if _, sensitive := quickSensitive(cfg); sensitive {
		t.Fatal("missing manifest + unclassified registry copy must not be sensitive")
	}
	cfg.Privacy.Classification = "restricted"
	if _, sensitive := quickSensitive(cfg); !sensitive {
		t.Fatal("registry copy classification must still apply without a manifest")
	}
}

func TestQuickRenameMigratesPins(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qold")
	fakeInventory(t, nil)
	execVerb(t, "quick", cfg.Name, "--pin", "check")
	if code, out := execVerb(t, "rename", "qold", "qnew"); code != 0 {
		t.Fatalf("rename: %d %s", code, out)
	}
	_, out := execVerb(t, "quick", "qnew", "--cached", "--json")
	q := decodeQuick(t, out)
	if len(q.Pinned.Items) != 1 || q.Pinned.Items[0].ID != "check" {
		t.Fatalf("pins not migrated: %+v", q.Pinned)
	}
}

// A pin from the app carries the same --agent/--profile as the listing that
// showed the row. The id must resolve from THAT cache key without a
// transcript scan (a scan is the slow path the cache exists to avoid, and it
// can miss a boosted item).
func TestQuickPinResolvesFromAgentProfileCacheWithoutScan(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "qpinkey")
	fakeInventory(t, []sessiongraph.ConvSession{convSession("x1", "codex", "work", "codex only prompt about the scheduler")})
	if code, out := execVerb(t, "quick", cfg.Name, "--agent", "codex", "--profile", "work", "--json"); code != 0 {
		t.Fatalf("live listing: %d %s", code, out)
	}
	// From here on any transcript scan returns nothing and is counted.
	scans := fakeInventory(t, nil)
	id := quick.FrequentID("codex only prompt about the scheduler")
	code, out := execVerb(t, "quick", cfg.Name, "--pin", id, "--agent", "codex", "--profile", "work", "--json")
	if code != 0 {
		t.Fatalf("pin with agent/profile must resolve from the keyed cache: %d %s", code, out)
	}
	if *scans != 0 {
		t.Errorf("pin scanned transcripts %d time(s); it must use the keyed cache", *scans)
	}
	_, out = execVerb(t, "quick", cfg.Name, "--cached", "--agent", "codex", "--profile", "work", "--json")
	q := decodeQuick(t, out)
	if len(q.Pinned.Items) != 1 || q.Pinned.Items[0].Text != "codex only prompt about the scheduler" {
		t.Errorf("pin should carry its text: %+v", q.Pinned.Items)
	}
}
