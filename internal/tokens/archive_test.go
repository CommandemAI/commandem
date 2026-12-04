package tokens

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// archiveFixture is a hermetic home: three registered projects, a linked
// workbench that exists on disk, a pruned workbench that does not, and one
// transcript set per agent whose totals are computed BY HAND in the tests.
type archiveFixture struct {
	t                         *testing.T
	root                      string
	alpha, beta, lane, pruned string
	claudeHome, codexHome     string
	geminiHome                string
	projects                  []ArchiveProject
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newArchiveFixture(t *testing.T) *archiveFixture {
	t.Helper()
	root := t.TempDir()
	f := &archiveFixture{t: t, root: root}
	f.alpha = filepath.Join(root, "Code", "Alpha")
	f.beta = filepath.Join(root, "Code", "Beta")
	f.lane = filepath.Join(root, "Code", "worktrees", "alpha-lane")
	f.pruned = filepath.Join(root, "Code", "worktrees", "alpha-gone") // never created
	for _, d := range []string{filepath.Join(f.alpha, ".git"), filepath.Join(f.beta, ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A real linked worktree layout: .git FILE -> <common>/worktrees/<name>,
	// whose commondir file points back at the shared directory.
	wtGit := filepath.Join(f.alpha, ".git", "worktrees", "alpha-lane")
	writeFile(t, filepath.Join(wtGit, "commondir"), "../..\n")
	writeFile(t, filepath.Join(f.lane, ".git"), "gitdir: "+wtGit+"\n")
	f.projects = []ArchiveProject{
		{Name: "Alpha", WorkingDir: f.alpha},
		{Name: "Beta", WorkingDir: f.beta},
		{Name: "Alpha-lane", WorkingDir: f.lane, Tags: []string{"agent-worktree"}},
	}
	f.claudeHome = filepath.Join(root, "claude")
	f.codexHome = filepath.Join(root, "codex")
	f.geminiHome = filepath.Join(root, "gemhome")
	return f
}

func claudeLine(ts, cwd, msg, req, model string, in, out, cc, cr int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"cwd":%q,"requestId":%q,"sessionId":"s1","message":{"id":%q,"model":%q,"usage":{"input_tokens":%d,"output_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d}}}`+"\n",
		ts, cwd, req, msg, model, in, out, cc, cr)
}

func (f *archiveFixture) claude() {
	t := f.t
	main := filepath.Join(f.claudeHome, "projects", "-alpha", "sess1.jsonl")
	body := ""
	// m1 streams as three lines with a growing usage object (10+20+100+1000 = 1130 final).
	body += claudeLine("2026-11-01T10:00:00.000Z", f.alpha, "m1", "r1", "claude-sonnet-5", 10, 1, 100, 1000)
	body += claudeLine("2026-11-01T10:00:01.000Z", f.alpha, "m1", "r1", "claude-sonnet-5", 10, 5, 100, 1000)
	body += claudeLine("2026-11-01T10:00:02.000Z", f.alpha, "m1", "r1", "claude-sonnet-5", 10, 20, 100, 1000)
	// m2 = 5+5+0+500 = 510.
	body += claudeLine("2026-11-02T10:00:00.000Z", f.alpha, "m2", "r2", "claude-sonnet-5", 5, 5, 0, 500)
	// Before the window: must not count, whatever the file's mtime says.
	body += claudeLine("2026-10-01T10:00:00.000Z", f.alpha, "m0", "r0", "claude-sonnet-5", 1000, 1000, 0, 0)
	// A pruned workbench cwd (attributes to Alpha by the naming rule) = 20.
	body += claudeLine("2026-11-02T11:00:00.000Z", f.pruned, "mp", "rp", "claude-sonnet-5", 10, 10, 0, 0)
	writeFile(t, main, body)
	// Subagent transcript in the linked workbench: m3 = 5, plus a replay of m2.
	sub := filepath.Join(f.claudeHome, "projects", "-alpha", "sess1", "subagents", "agent-1.jsonl")
	writeFile(t, sub,
		claudeLine("2026-11-02T12:00:00.000Z", f.lane, "m3", "r3", "claude-sonnet-5", 2, 3, 0, 0)+
			claudeLine("2026-11-02T10:00:00.000Z", f.lane, "m2", "r2", "claude-sonnet-5", 5, 5, 0, 500))
	// Another registered project (100) and a directory no project owns (50).
	writeFile(t, filepath.Join(f.claudeHome, "projects", "-beta", "b.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", f.beta, "mb", "rb", "claude-sonnet-5", 50, 50, 0, 0))
	writeFile(t, filepath.Join(f.claudeHome, "projects", "-nowhere", "n.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", "/nowhere/at/all", "mn", "rn", "claude-sonnet-5", 25, 25, 0, 0))
}

func codexMeta(id, cwd, extra string) string {
	return fmt.Sprintf(`{"timestamp":"2026-10-30T00:00:00.000Z","ordinal":0,"type":"session_meta","payload":{"id":%q,"cwd":%q%s}}`+"\n", id, cwd, extra)
}

func tc(ts string, ord int, ti, tc_, to, li, lc, lo int) string {
	return fmt.Sprintf(`{"timestamp":%q,"ordinal":%d,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"cache_write_input_tokens":0,"output_tokens":%d,"reasoning_output_tokens":0,"total_tokens":%d},"last_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"cache_write_input_tokens":0,"output_tokens":%d,"reasoning_output_tokens":0,"total_tokens":%d}}}}`+"\n",
		ts, ord, ti, tc_, to, ti+to, li, lc, lo, li+lo)
}

func (f *archiveFixture) codex() {
	t := f.t
	dir := filepath.Join(f.codexHome, "sessions", "2026", "11", "01")
	// A: straddles the window start. Pre-window total 1100; final total 2200.
	a := codexMeta("A", f.alpha, "")
	a += tc("2026-10-31T23:00:00.000Z", 3, 1000, 800, 100, 1000, 800, 100)
	a += tc("2026-11-01T01:00:00.000Z", 4, 1600, 1200, 150, 600, 400, 50) // +650
	a += tc("2026-11-01T01:00:01.000Z", 5, 1600, 1200, 150, 600, 400, 50) // repeat: +0
	a += tc("2026-11-02T01:00:00.000Z", 6, 2000, 1500, 200, 400, 300, 50) // +450
	writeFile(t, filepath.Join(dir, "rollout-A.jsonl"), a)
	// B: the first event carries an inherited baseline (total != last): only the 110 is new.
	b := codexMeta("B", f.alpha, "")
	b += tc("2026-11-02T02:00:00.000Z", 3, 5000, 0, 500, 100, 0, 10)
	writeFile(t, filepath.Join(dir, "rollout-B.jsonl"), b)
	// C: the cumulative counter goes backwards (a restart): 110 then 35.
	c := codexMeta("C", f.alpha, "")
	c += tc("2026-11-02T03:00:00.000Z", 3, 100, 0, 10, 100, 0, 10)
	c += tc("2026-11-02T03:00:05.000Z", 4, 30, 0, 5, 30, 0, 5)
	writeFile(t, filepath.Join(dir, "rollout-C.jsonl"), c)
	// D: a fork replaying its parent's history (ordinal < start 10) then 200 of its own.
	d := codexMeta("D", f.alpha, `,"forked_from_id":"A","subagent_history_start_ordinal":10`)
	d += tc("2026-11-02T04:00:00.000Z", 2, 800, 0, 100, 800, 0, 100)
	d += tc("2026-11-02T04:00:10.000Z", 12, 1000, 0, 100, 200, 0, 0)
	writeFile(t, filepath.Join(dir, "rollout-D.jsonl"), d)
}

func (f *archiveFixture) gemini() {
	sum := sha256.Sum256([]byte(f.alpha))
	chats := filepath.Join(f.geminiHome, ".gemini", "tmp", hex.EncodeToString(sum[:]), "chats")
	g := func(id string, in, out, cached, th int) string {
		return fmt.Sprintf(`{"id":%q,"timestamp":"2026-11-02T05:00:00.000Z","type":"gemini","model":"gemini-2.5-pro","tokens":{"input":%d,"output":%d,"cached":%d,"thoughts":%d,"tool":0,"total":%d}}`, id, in, out, cached, th, in+out+th)
	}
	body := `{"sessionId":"x","projectHash":"h","kind":"main"}` + "\n" +
		`{"$set":{"messages":[` + g("g1", 100, 10, 40, 5) + `]}}` + "\n" +
		`{"$set":{"messages":[` + g("g1", 100, 10, 40, 5) + `,` + g("g2", 20, 5, 0, 0) + `]}}` + "\n"
	writeFile(f.t, filepath.Join(chats, "session-1.jsonl"), body)
}

func (f *archiveFixture) options(scope string, since time.Time) ArchiveOptions {
	return ArchiveOptions{
		Projects: f.projects, Scope: scope, Since: since, CacheDir: filepath.Join(f.root, "cache"),
		Roots: []ArchiveRoot{
			{Provider: "claude", Profile: "default", Home: f.claudeHome},
			{Provider: "codex", Profile: "default", Home: f.codexHome},
			{Provider: "gemini", Profile: "default", Home: f.geminiHome},
		},
		NotRead: []ArchiveNotRead{{Name: "aider"}},
	}
}

var fixtureSince = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

func agentTokens(r ArchiveReport, provider, stream string) int64 {
	var n int64
	for _, a := range r.ByAgent {
		if a.Provider == provider && (stream == "" || a.Stream == stream) {
			n += a.Tokens
		}
	}
	return n
}

// TestArchiveKnownAnswer pins every number to a hand computation (see the
// builders above). It is the known-answer control for the whole pipeline.
func TestArchiveKnownAnswer(t *testing.T) {
	f := newArchiveFixture(t)
	f.claude()
	f.codex()
	f.gemini()
	r := BuildArchive(f.options("Alpha", fixtureSince))

	// Claude main: m1 1130 + m2 510 + pruned-workbench 20 = 1660; the subagent
	// adds m3 = 5 (its replay of m2 is the same message, counted once).
	if got := agentTokens(r, "claude", "main"); got != 1660 {
		t.Errorf("claude main = %d, want 1660", got)
	}
	if got := agentTokens(r, "claude", "subagent"); got != 5 {
		t.Errorf("claude subagent = %d, want 5", got)
	}
	// Codex: A 1100 (2200 final - 1100 before the window), B 110, C 145, D 200.
	if got := agentTokens(r, "codex", ""); got != 1100+110+145+200 {
		t.Errorf("codex = %d, want %d", got, 1100+110+145+200)
	}
	// Gemini: g1 115 + g2 25.
	if got := agentTokens(r, "gemini", ""); got != 140 {
		t.Errorf("gemini = %d, want 140", got)
	}
	if want := int64(1660 + 5 + 1555 + 140); r.Total.Tokens != want {
		t.Errorf("total = %d, want %d", r.Total.Tokens, want)
	}
	// Other projects and the unowned directory are reported, not folded in.
	if r.OtherProjects == nil || r.OtherProjects.Tokens != 100 {
		t.Errorf("other_projects = %+v, want 100", r.OtherProjects)
	}
	if r.Unattributed.Tokens != 50 || len(r.Unattributed.ByReason) != 1 || r.Unattributed.ByReason[0].Reason != ReasonOutside {
		t.Errorf("unattributed = %+v, want 50 tokens (%s)", r.Unattributed, ReasonOutside)
	}

	// Each double-counting effect, sized by hand.
	d := r.Dedupe
	if d.Claude.StreamedLinesMerged != 2 || d.Claude.StreamedOvercountTokens != (1111+1115+1130)-1130 {
		t.Errorf("claude streamed = %+v, want 2 lines / %d tokens", d.Claude, 2226)
	}
	if d.Claude.CrossFileDuplicates != 1 || d.Claude.CrossFileOvercount != 510 {
		t.Errorf("claude cross-file = %+v, want 1 dup / 510 tokens", d.Claude)
	}
	if d.Codex.InheritedBaselineTokens != 5400-10 || d.Codex.InheritedEventsSkipped != 1 || d.Codex.CounterResets != 1 || d.Codex.ZeroDeltaRepeatEvents != 1 {
		t.Errorf("codex effects = %+v", d.Codex)
	}
	if d.Codex.ForkedTranscripts != 1 {
		t.Errorf("forked transcripts = %d, want 1", d.Codex.ForkedTranscripts)
	}
	if d.Gemini.SnapshotRepeatsMerged != 1 || d.Gemini.SnapshotOvercount != 115 {
		t.Errorf("gemini snapshot repeats = %+v", d.Gemini)
	}

	// Cost: Claude is estimated, Codex and Gemini are unknown (null), never 0.
	for _, a := range r.ByAgent {
		switch a.Provider {
		case "claude":
			if a.EstCostUSD == nil || a.CostEvidence != "estimated" {
				t.Errorf("claude cost = %v/%s", a.EstCostUSD, a.CostEvidence)
			}
		default:
			if a.EstCostUSD != nil || a.CostEvidence != "unknown" {
				t.Errorf("%s cost must be unknown, got %v/%s", a.Provider, a.EstCostUSD, a.CostEvidence)
			}
		}
	}
	// Coverage: a known agent without a reader is not_read, and makes the
	// report partial instead of silently clean.
	var notRead bool
	for _, c := range r.Coverage {
		if c.Provider == "aider" && c.Evidence == "not_read" {
			notRead = true
		}
	}
	if !notRead || r.Evidence != "partial" {
		t.Errorf("coverage = %+v evidence = %s, want aider not_read and partial", r.Coverage, r.Evidence)
	}
	// Claude's cache-read share: (1000 + 500) of 1665 tokens.
	for _, a := range r.ByAgent {
		if a.Provider == "claude" && a.Stream == "main" && a.CacheRead != 1500 {
			t.Errorf("claude main cache_read = %d, want 1500", a.CacheRead)
		}
	}
}

// TestArchiveWindowIsEventTimeNotFileMtime proves a transcript written long
// after its events (fresh mtime, old events) contributes only its in-window
// events, and that a file last written before the window is not even opened.
func TestArchiveWindowIsEventTimeNotFileMtime(t *testing.T) {
	f := newArchiveFixture(t)
	f.codex() // every file has a fresh mtime; A holds 1100 pre-window tokens
	r := BuildArchive(f.options("Alpha", fixtureSince))
	all := BuildArchive(f.options("Alpha", time.Time{}))
	if pre := agentTokens(all, "codex", "") - agentTokens(r, "codex", ""); pre != 1100 {
		t.Errorf("pre-window part = %d, want 1100 (A's first event)", pre)
	}
	// Age every file past the window: nothing is opened, nothing is counted.
	old := fixtureSince.Add(-48 * time.Hour)
	_ = filepath.Walk(f.codexHome, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			_ = os.Chtimes(p, old, old)
		}
		return nil
	})
	r2 := BuildArchive(f.options("Alpha", fixtureSince))
	if r2.Total.Tokens != 0 || r2.Cache.FilesSkipped != 4 {
		t.Errorf("aged files: total %d skipped %d, want 0 and 4", r2.Total.Tokens, r2.Cache.FilesSkipped)
	}
}

// TestArchiveCacheAndPending proves the incremental cache: a warm read parses
// nothing, a changed file is re-parsed, and --cache-only never opens a
// transcript (a changed file is reported pending, not guessed).
func TestArchiveCacheAndPending(t *testing.T) {
	f := newArchiveFixture(t)
	f.claude()
	f.codex()
	cold := BuildArchive(f.options("Alpha", fixtureSince))
	if !cold.Cache.Cold || cold.Cache.FilesParsed == 0 {
		t.Fatalf("first run must parse: %+v", cold.Cache)
	}
	warm := BuildArchive(f.options("Alpha", fixtureSince))
	if warm.Cache.Cold || warm.Cache.FilesParsed != 0 || warm.Cache.FilesFromCache != cold.Cache.FilesParsed {
		t.Errorf("warm run re-parsed: %+v", warm.Cache)
	}
	if warm.Total.Tokens != cold.Total.Tokens {
		t.Errorf("warm total %d != cold %d", warm.Total.Tokens, cold.Total.Tokens)
	}
	// Append a message to a transcript: the next full read picks it up.
	main := filepath.Join(f.claudeHome, "projects", "-alpha", "sess1.jsonl")
	fh, _ := os.OpenFile(main, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = fh.WriteString(claudeLine("2026-11-03T10:00:00.000Z", f.alpha, "m9", "r9", "claude-sonnet-5", 7, 3, 0, 0))
	fh.Close()
	co := BuildArchive(func() ArchiveOptions { o := f.options("Alpha", fixtureSince); o.CacheOnly = true; return o }())
	if co.Cache.FilesParsed != 0 || co.Cache.FilesPending != 1 || co.Evidence != "partial" {
		t.Errorf("cache-only must not read and must flag pending: %+v", co.Cache)
	}
	if co.Total.Tokens != cold.Total.Tokens {
		t.Errorf("cache-only used the stale entry: %d != %d", co.Total.Tokens, cold.Total.Tokens)
	}
	again := BuildArchive(f.options("Alpha", fixtureSince))
	if again.Total.Tokens != cold.Total.Tokens+10 || again.Cache.FilesParsed != 1 {
		t.Errorf("changed file: total %d (want %d) parsed %d (want 1)", again.Total.Tokens, cold.Total.Tokens+10, again.Cache.FilesParsed)
	}
}

// TestArchiveCorruptSidecarIsAMiss: a corrupt cache entry costs a re-parse,
// never an error or a wrong number.
func TestArchiveCorruptSidecarIsAMiss(t *testing.T) {
	f := newArchiveFixture(t)
	f.codex()
	first := BuildArchive(f.options("Alpha", fixtureSince))
	entries, _ := os.ReadDir(filepath.Join(f.root, "cache"))
	for _, e := range entries {
		_ = os.WriteFile(filepath.Join(f.root, "cache", e.Name()), []byte("not a gob"), 0o644)
	}
	second := BuildArchive(f.options("Alpha", fixtureSince))
	if second.Total.Tokens != first.Total.Tokens || second.Cache.FilesParsed == 0 {
		t.Errorf("corrupt sidecar: total %d vs %d, parsed %d", second.Total.Tokens, first.Total.Tokens, second.Cache.FilesParsed)
	}
}

func TestArchiveUnreadableRootIsUnknownNotZero(t *testing.T) {
	f := newArchiveFixture(t)
	f.claude()
	o := f.options("Alpha", fixtureSince)
	o.Roots = append(o.Roots, ArchiveRoot{Provider: "codex", Profile: "ghost", Home: filepath.Join(f.root, "no-such-home")})
	o.InventoryGaps = []ArchiveCoverage{{Provider: "gemini", Evidence: "unknown", Partial: true, Gaps: []string{"registry unreadable"}}}
	r := BuildArchive(o)
	var ghost, gem bool
	for _, c := range r.Coverage {
		if c.Provider == "codex" && c.Profile == "ghost" && c.Evidence == "none_found" {
			ghost = true
		}
		if c.Provider == "gemini" && c.Evidence == "unknown" {
			gem = true
		}
	}
	if !ghost || !gem || r.Evidence != "partial" {
		t.Errorf("coverage = %+v evidence %s", r.Coverage, r.Evidence)
	}
}

func TestAttributionRules(t *testing.T) {
	f := newArchiveFixture(t)
	projects := append([]ArchiveProject{}, f.projects...)
	// A second project whose slug is a dash-prefix extension of Alpha's makes
	// "alpha-x-foo" ambiguous between two registered bases.
	projects = append(projects, ArchiveProject{Name: "Alpha-x", WorkingDir: filepath.Join(f.root, "Code", "Alpha-x")})
	r := newAttrResolver(projects)
	cases := []struct {
		name, cwd, want, reason string
	}{
		{"primary checkout", f.alpha, "Alpha", ""},
		{"subdirectory of a project", filepath.Join(f.alpha, "internal"), "Alpha", ""},
		{"linked workbench (git common dir)", f.lane, "Alpha", ""},
		{"pruned workbench by naming rule", filepath.Join(f.root, "Code", "worktrees", "alpha-gone", "cmd"), "Alpha", ""},
		{"pruned workbench matching two bases", filepath.Join(f.root, "Code", "worktrees", "alpha-x-foo"), "", ReasonAmbiguousLane},
		{"pruned name matching no base", filepath.Join(f.root, "Code", "worktrees", "zeta-old"), "", ReasonOutside},
		{"worktrees dir elsewhere is not guessed", "/elsewhere/worktrees/alpha-gone", "", ReasonOutside},
		{"no cwd", "", "", ReasonNoCwd},
		{"temp dir", "/private/tmp", "", ReasonOutside},
	}
	for _, c := range cases {
		got := r.resolve(c.cwd)
		if got.Project != c.want || got.Reason != c.reason {
			t.Errorf("%s: resolve(%q) = %+v, want project %q reason %q", c.name, c.cwd, got, c.want, c.reason)
		}
	}
	if r.normalize("Alpha-lane") != "Alpha" {
		t.Errorf("registered lane must normalize to its base, got %q", r.normalize("Alpha-lane"))
	}
}

func attrTokens(r ArchiveReport, method string) int64 {
	for _, m := range r.AttributedBy {
		if m.Method == method {
			return m.Tokens
		}
	}
	return 0
}

// TestArchiveClaudeTranscriptDirFallback: a Claude session launched from a
// project keeps living in that project's transcript directory even after its
// events' cwd moves to /tmp. The directory attributes it; a /tmp-launched
// directory and another project's directory never leak into this project.
func TestArchiveClaudeTranscriptDirFallback(t *testing.T) {
	f := newArchiveFixture(t)
	proj := func(dir string) string { return filepath.Join(f.claudeHome, "projects", encodeDirForTest(dir)) }
	writeFile(t, filepath.Join(proj(f.alpha), "a.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", "/private/tmp", "ma", "ra", "claude-sonnet-5", 15, 15, 0, 0)) // 30 -> Alpha
	writeFile(t, filepath.Join(proj(f.pruned), "p.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", "/private/tmp", "mq", "rq", "claude-sonnet-5", 10, 10, 0, 0)) // 20 -> Alpha (pruned lane dir)
	writeFile(t, filepath.Join(proj(f.beta), "b.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", "/private/tmp", "mb", "rb", "claude-sonnet-5", 50, 50, 0, 0)) // 100 -> Beta
	writeFile(t, filepath.Join(proj("/private/tmp"), "t.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", "/private/tmp", "mt", "rt", "claude-sonnet-5", 5, 5, 0, 0)) // 10 -> nobody
	r := BuildArchive(f.options("Alpha", fixtureSince))
	if r.Total.Tokens != 50 {
		t.Errorf("alpha total = %d, want 50 (30 launched from Alpha + 20 from its pruned workbench dir)", r.Total.Tokens)
	}
	if got := attrTokens(r, MethodTranscriptDir); got != 50+100 {
		t.Errorf("transcript_dir attributed = %d, want 150", got)
	}
	if r.Unattributed.Tokens != 10 {
		t.Errorf("unattributed = %d, want 10 (the /tmp-launched directory)", r.Unattributed.Tokens)
	}
	if r.OtherProjects == nil || r.OtherProjects.Tokens != 100 {
		t.Errorf("other = %+v, want 100 (Beta's directory stays Beta's)", r.OtherProjects)
	}
}

func TestArchiveUnparsedLinesAreVisible(t *testing.T) {
	f := newArchiveFixture(t)
	writeFile(t, filepath.Join(f.claudeHome, "projects", "-alpha", "x.jsonl"),
		claudeLine("2026-11-02T10:00:00.000Z", f.alpha, "m1", "r1", "claude-sonnet-5", 4, 6, 0, 0)+
			`{"type":"assistant","message":{"usage":{"input_tokens":`+"\n")
	r := BuildArchive(f.options("Alpha", fixtureSince))
	var skipped int
	for _, c := range r.Coverage {
		if c.Provider == "claude" {
			skipped += c.LinesSkipped
			if c.LinesSkipped > 0 && !c.Partial {
				t.Errorf("skipped lines must make the source partial: %+v", c)
			}
		}
	}
	if skipped != 1 || r.Total.Tokens != 10 {
		t.Errorf("skipped %d total %d, want 1 skipped and 10 counted", skipped, r.Total.Tokens)
	}
}

func TestArchiveSameStoreIsReadOnce(t *testing.T) {
	f := newArchiveFixture(t)
	f.codex()
	one := BuildArchive(f.options("Alpha", fixtureSince))
	link := filepath.Join(f.root, "codex-link")
	if err := os.Symlink(f.codexHome, link); err != nil {
		t.Fatal(err)
	}
	o := f.options("Alpha", fixtureSince)
	o.Roots = append(o.Roots,
		ArchiveRoot{Provider: "codex", Profile: "alias", Home: f.codexHome},
		ArchiveRoot{Provider: "codex", Profile: "linked", Home: link})
	two := BuildArchive(o)
	if two.Total.Tokens != one.Total.Tokens {
		t.Errorf("same store counted again: %d != %d", two.Total.Tokens, one.Total.Tokens)
	}
	dups := 0
	for _, c := range two.Coverage {
		if c.Provider == "codex" && (c.Profile == "alias" || c.Profile == "linked") && c.Files == 0 && len(c.Gaps) > 0 {
			dups++
		}
	}
	if dups != 2 {
		t.Errorf("duplicate homes must be reported, not silently dropped: %+v", two.Coverage)
	}
}

func TestArchiveCacheIsPrivate(t *testing.T) {
	f := newArchiveFixture(t)
	f.codex()
	BuildArchive(f.options("Alpha", fixtureSince))
	cache := filepath.Join(f.root, "cache")
	if info, err := os.Stat(cache); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("cache dir mode = %v (%v), want 0700", info.Mode().Perm(), err)
	}
	entries, _ := os.ReadDir(cache)
	if len(entries) == 0 {
		t.Fatal("no sidecars")
	}
	for _, e := range entries {
		if info, _ := e.Info(); info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v, want 0600", e.Name(), info.Mode().Perm())
		}
	}
}

func encodeDirForTest(dir string) string { return claudeEncodePath(dir) }

// The additive daily / by_model / by_account cuts cover the same counted
// population as the total, with each number computed by hand from the
// fixture builders above (UTC calendar):
//
//	Nov 1: claude m1 1130 + codex A 650                          = 1780
//	Nov 2: claude (m2 510 + pruned 20 + m3 5) 535 + codex
//	       (A 450 + B 110 + C 145 + D 200) 905 + gemini 140      = 1580
func TestArchiveDailyModelAccountCuts(t *testing.T) {
	f := newArchiveFixture(t)
	f.claude()
	f.codex()
	f.gemini()
	opt := f.options("Alpha", fixtureSince)
	opt.Location = time.UTC
	r := BuildArchive(opt)

	if r.DailyTZ != "UTC" || len(r.Daily) != 2 {
		t.Fatalf("daily = %+v tz %q, want 2 days in UTC", r.Daily, r.DailyTZ)
	}
	day := func(i int, provider string) int64 {
		for _, a := range r.Daily[i].ByAgent {
			if a.Provider == provider {
				return a.Tokens
			}
		}
		return 0
	}
	if r.Daily[0].Day != "2026-11-01" || r.Daily[0].Tokens != 1780 || day(0, "claude") != 1130 || day(0, "codex") != 650 || day(0, "gemini") != 0 {
		t.Errorf("day 1 = %+v", r.Daily[0])
	}
	if r.Daily[1].Day != "2026-11-02" || r.Daily[1].Tokens != 1580 || day(1, "claude") != 535 || day(1, "codex") != 905 || day(1, "gemini") != 140 {
		t.Errorf("day 2 = %+v", r.Daily[1])
	}
	var sum int64
	for _, d := range r.Daily {
		sum += d.Tokens
	}
	if sum != r.Total.Tokens {
		t.Errorf("daily sums to %d, total is %d", sum, r.Total.Tokens)
	}

	var modelSum, accountSum int64
	for _, m := range r.ByModel {
		modelSum += m.Tokens
		if m.Provider == "claude" && (m.EstCostUSD == nil || m.CostEvidence != "estimated") {
			t.Errorf("claude model row must carry an estimate: %+v", m)
		}
		if m.Provider != "claude" && (m.EstCostUSD != nil || m.CostEvidence != "unknown") {
			t.Errorf("%s dollars are unknown, not zero: %+v", m.Provider, m)
		}
	}
	for _, a := range r.ByAccount {
		accountSum += a.Tokens
	}
	if modelSum != r.Total.Tokens || accountSum != r.Total.Tokens {
		t.Errorf("by_model %d / by_account %d must each equal total %d", modelSum, accountSum, r.Total.Tokens)
	}
	if len(r.ByAccount) != 3 || r.ByAccount[0].Provider != "claude" || r.ByAccount[0].Tokens != 1665 {
		t.Errorf("by_account = %+v, want claude@default first at 1665", r.ByAccount)
	}
}

// Local chat turns persist the tokens the model server reported on the saved
// assistant line (with the working directory). The all-agents archive reads
// them as reported usage, attributed by that directory, with no dollar figure;
// a turn whose server reported nothing adds nothing (unknown, not zero).
func TestArchiveReadsLocalChatTokens(t *testing.T) {
	f := newArchiveFixture(t)
	home := filepath.Join(f.root, "localchat")
	line := func(ts, cwd string, in, out int) string {
		return fmt.Sprintf(`{"role":"assistant","text":"x","ts":%q,"usageReported":true,"promptTokens":%d,"outputTokens":%d,"cwd":%q,"model":"qwen-local"}`+"\n", ts, in, out, cwd)
	}
	body := `{"role":"user","text":"q","ts":"2026-11-02T06:00:00Z"}` + "\n" +
		line("2026-11-02T06:00:01Z", f.alpha, 100, 20) +
		`{"role":"assistant","text":"old turn, no counts","ts":"2026-11-02T06:01:00Z"}` + "\n" +
		line("2026-11-02T06:02:00Z", f.beta, 7, 3) +
		line("2026-10-01T06:02:00Z", f.alpha, 999, 1) // before the window
	writeFile(t, filepath.Join(home, "-enc-alpha", "20261102-060000-aa.jsonl"), body)
	opt := f.options("Alpha", fixtureSince)
	opt.Roots = []ArchiveRoot{{Provider: "local", Profile: "default", Home: home}}
	r := BuildArchive(opt)
	if got := agentTokens(r, "local", ""); got != 120 {
		t.Fatalf("local tokens for Alpha = %d, want 120 (100 in + 20 out; Beta's 10 and the pre-window turn excluded)", got)
	}
	if r.OtherProjects == nil || r.OtherProjects.Tokens != 10 {
		t.Errorf("other_projects = %+v, want 10", r.OtherProjects)
	}
	for _, a := range r.ByAgent {
		if a.Provider == "local" && (a.EstCostUSD != nil || a.CostEvidence != "unknown") {
			t.Errorf("local must show no dollar figure: %+v", a)
		}
	}
}
