package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAggregateFrom(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // AggregateFrom/Window/Ranges hit the disk-cache sidecar under support.Path("cache","transcripts")
	dir := t.TempDir()

	// Session 1: 1 user + 1 assistant (with usage).
	s1 := `{"type":"user","message":{"role":"user","content":"hi"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":100,"output_tokens":40,"cache_creation_input_tokens":10,"cache_read_input_tokens":5}}}
{"type":"system","subtype":"init"}`
	// Session 2: 2 user + 1 assistant; a noise line that must be ignored.
	s2 := `{"type":"user","message":{"role":"user","content":"a"}}
not json
{"type":"user","message":{"role":"user","content":"b"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"c"}],"usage":{"input_tokens":200,"output_tokens":60}}}`
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(s1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s2.jsonl"), []byte(s2), 0o644); err != nil {
		t.Fatal(err)
	}
	// A non-jsonl file must be skipped (not counted as a session).
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := AggregateFrom(dir)
	if err != nil {
		t.Fatalf("AggregateFrom: %v", err)
	}
	if got.Sessions != 2 {
		t.Errorf("Sessions = %d, want 2", got.Sessions)
	}
	if got.UserMessages != 3 {
		t.Errorf("UserMessages = %d, want 3", got.UserMessages)
	}
	if got.AssistantMessages != 2 {
		t.Errorf("AssistantMessages = %d, want 2", got.AssistantMessages)
	}
	// input folds in cache create/read: (100+10+5) + 200 = 315
	if got.InputTokens != 315 {
		t.Errorf("InputTokens = %d, want 315", got.InputTokens)
	}
	if got.OutputTokens != 100 { // 40 + 60
		t.Errorf("OutputTokens = %d, want 100", got.OutputTokens)
	}

	// A missing dir is "no sessions", not an error.
	z, err := AggregateFrom(filepath.Join(dir, "does-not-exist"))
	if err != nil || z.Sessions != 0 {
		t.Errorf("missing dir: got %+v err %v, want zero/no error", z, err)
	}
}

func TestAggregateWithWindowAtKeepsProfileHistorySeparate(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // AggregateFrom/Window/Ranges hit the disk-cache sidecar under support.Path("cache","transcripts")
	workingDir := filepath.Join(t.TempDir(), "project")
	defaultRoot, namedRoot := t.TempDir(), t.TempDir()
	write := func(root string, output int) {
		dir := filepath.Join(root, "projects", EncodePath(workingDir))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":"ok","usage":{"input_tokens":1,"output_tokens":%d}},"timestamp":"2026-09-29T00:00:00Z"}`, output)
		if err := os.WriteFile(filepath.Join(dir, "session.jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(defaultRoot, 10)
	write(namedRoot, 90)

	defaultStats, _, err := AggregateWithWindowAt(defaultRoot, workingDir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	namedStats, _, err := AggregateWithWindowAt(namedRoot, workingDir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if defaultStats.OutputTokens != 10 || namedStats.OutputTokens != 90 {
		t.Fatalf("profile histories crossed: default=%+v named=%+v", defaultStats, namedStats)
	}
}

// TestAggregateWindowFrom: a single pass yields all-time AND a
// since-filtered window; lines without a timestamp never count toward
// the window; a session counts in-window only if it had in-window
// activity.
func TestAggregateWindowFrom(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // AggregateFrom/Window/Ranges hit the disk-cache sidecar under support.Path("cache","transcripts")
	dir := t.TempDir()
	// old.jsonl: all before the cutoff.
	old := `{"type":"user","message":{"role":"user","content":"a"},"timestamp":"2026-05-16T08:00:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"b"}],"usage":{"input_tokens":100,"output_tokens":10}},"timestamp":"2026-05-16T08:00:01Z"}`
	// recent.jsonl: one before, one after the cutoff; one no-timestamp.
	recent := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":50,"output_tokens":5}},"timestamp":"2026-05-16T11:30:00Z"}
{"type":"user","message":{"role":"user","content":"q"},"timestamp":"2026-05-16T13:00:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"y"}],"usage":{"input_tokens":200,"output_tokens":40}},"timestamp":"2026-05-16T13:00:01Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"z"}],"usage":{"input_tokens":999,"output_tokens":999}}}`
	for n, b := range map[string]string{"old": old, "recent": recent} {
		if err := os.WriteFile(filepath.Join(dir, n+".jsonl"), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	since := mustTime(t, "2026-05-16T12:00:00Z")

	all, win, err := AggregateWindowFrom(dir, since, time.Time{})
	if err != nil {
		t.Fatalf("AggregateWindowFrom: %v", err)
	}
	// All-time: 2 sessions, 2 user, 4 assistant, in 100+50+200+999, out 10+5+40+999.
	if all.Sessions != 2 || all.UserMessages != 2 || all.AssistantMessages != 4 {
		t.Errorf("all = %+v", all)
	}
	if all.InputTokens != 1349 || all.OutputTokens != 1054 {
		t.Errorf("all tokens = %d/%d want 1349/1054", all.InputTokens, all.OutputTokens)
	}
	// Window (>= 12:00): only recent.jsonl's 13:00 user + 13:00:01
	// assistant. The 11:30 line is before; the no-timestamp line is
	// excluded; old.jsonl entirely before.
	if win.Sessions != 1 || win.UserMessages != 1 || win.AssistantMessages != 1 {
		t.Errorf("window = %+v, want 1 sess / 1 user / 1 assistant", win)
	}
	if win.InputTokens != 200 || win.OutputTokens != 40 {
		t.Errorf("window tokens = %d/%d want 200/40", win.InputTokens, win.OutputTokens)
	}

	// since zero -> all-time only, window empty, no extra work.
	a2, w2, _ := AggregateWindowFrom(dir, time.Time{}, time.Time{})
	if a2 != all || (w2 != Stats{}) {
		t.Errorf("zero since: all=%+v window=%+v", a2, w2)
	}

	// Non-zero `until` (the phase-3 path: measure a window UP TO a
	// past instant). [12:00, 13:00:00]: the 13:00:00 user line is
	// included (== until, not After), the 13:00:01 assistant line is
	// excluded (After until), 11:30 excluded (before since).
	until := mustTime(t, "2026-05-16T13:00:00Z")
	_, w3, err := AggregateWindowFrom(dir, since, until)
	if err != nil {
		t.Fatalf("AggregateWindowFrom(until): %v", err)
	}
	if w3.UserMessages != 1 || w3.AssistantMessages != 0 ||
		w3.OutputTokens != 0 || w3.Sessions != 1 {
		t.Errorf("until-bounded window = %+v; want 1 user / 0 assistant / 0 out / 1 sess", w3)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

// TestEncodePath pins the working_dir -> ~/.claude/projects subdir
// rule. Derived empirically against real session dirs; a wrong rule
// means the source silently finds nothing, so this is the highest-
// value test in the package.
func TestEncodePath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/Users/x/Code/polaris",
			"-Users-x-Code-polaris"},
		{"/Users/x/Documents/Shared/Acme Research",
			"-Users-x-Documents-Shared-Acme-Research"},
		{"/Users/x/Library/Mobile Documents/com~apple~CloudDocs/Code/c",
			"-Users-x-Library-Mobile-Documents-com-apple-CloudDocs-Code-c"},
		{"/a.b/c", "-a-b-c"},       // dots are non-alnum too
		{"trailing ", "trailing-"}, // no trim
		{"a  b", "a--b"},           // no collapse
	}
	for _, tc := range tests {
		if got := EncodePath(tc.in); got != tc.want {
			t.Errorf("EncodePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSessionsAtKeepsAccountRootsSeparate(t *testing.T) {
	// SessionsAt's two explicit account roots isolate the DATA it reads, but
	// summarizeCached's sidecar WRITE still lands under the global
	// support.Path("cache","transcripts") -- isolate that too.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	workingDir := "/fake/account-project"
	write := func(root, id, text string) {
		t.Helper()
		dir := filepath.Join(root, "projects", EncodePath(workingDir))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"type":"user","message":{"role":"user","content":%q},"timestamp":"2026-09-18T12:00:00Z"}`, text)
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	first, second := t.TempDir(), t.TempDir()
	write(first, "first", "first account")
	write(second, "second", "second account")
	rows, err := SessionsAt(first, workingDir)
	if err != nil || len(rows) != 1 || rows[0].ID != "first" {
		t.Fatalf("first: %+v %v", rows, err)
	}
	rows, err = SessionsAt(second, workingDir)
	if err != nil || len(rows) != 1 || rows[0].ID != "second" {
		t.Fatalf("second: %+v %v", rows, err)
	}
	if _, ok := SessionPathAt(first, workingDir, "second"); ok {
		t.Fatal("second account transcript leaked")
	}
}

// TestSessionsFiltersEmptyAndPrune covers the abandoned-proxy-spawn
// fix: Sessions() must hide a transcript with zero user/assistant
// turns (it shows as "0001-01-01T00:00:00 · 0 msgs" in the picker),
// and PruneIfEmpty must delete only such a transcript — never one
// with real content.
func TestSessionsFiltersEmptyAndPrune(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const workingDir = "/fake/proj"
	dir := filepath.Join(home, ".claude", "projects", EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	real := `{"type":"user","message":{"role":"user","content":"hi"},"timestamp":"2026-05-16T10:00:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"yo"}]},"timestamp":"2026-05-16T10:00:01Z"}`
	// An abandoned spawn: only claude's system/init line, no turns.
	empty := `{"type":"system","subtype":"init","session_id":"empty"}`
	for name, body := range map[string]string{"real": real, "empty": empty} {
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"),
			[]byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Sessions(workingDir)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(got) != 1 || got[0].ID != "real" {
		t.Fatalf("Sessions = %+v, want exactly the 'real' session", got)
	}

	if _, ok := SessionPath(workingDir, "missing"); ok {
		t.Error("SessionPath(missing) = ok, want not ok")
	}
	if p, ok := SessionPath(workingDir, "empty"); !ok ||
		filepath.Base(p) != "empty.jsonl" {
		t.Errorf("SessionPath(empty) = %q,%v", p, ok)
	}

	if !PruneIfEmpty(workingDir, "empty") {
		t.Error("PruneIfEmpty(empty) = false, want it removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "empty.jsonl")); !os.IsNotExist(err) {
		t.Error("empty.jsonl still present after prune")
	}
	// Safety net: a real conversation is never unlinked, even if asked.
	if PruneIfEmpty(workingDir, "real") {
		t.Error("PruneIfEmpty(real) = true, real history must survive")
	}
	if _, err := os.Stat(filepath.Join(dir, "real.jsonl")); err != nil {
		t.Errorf("real.jsonl missing after prune: %v", err)
	}
}

func TestFlatten(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"plain string", "hello world", "hello world"},
		{"string trimmed + newlines", "  a\nb  ", "a b"},
		{"text blocks", []any{
			map[string]any{"type": "text", "text": "first"},
			map[string]any{"type": "text", "text": "second"},
		}, "first second"},
		{"tool_use collapses", []any{
			map[string]any{"type": "tool_use", "name": "Bash"},
		}, "[tool_use: Bash]"},
		{"mixed", []any{
			map[string]any{"type": "text", "text": "run it"},
			map[string]any{"type": "tool_use", "name": "Edit"},
			map[string]any{"type": "tool_result"},
		}, "run it [tool_use: Edit] [tool_result]"},
		{"unknown type", 42, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := flatten(tc.in); got != tc.want {
				t.Errorf("flatten() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOneLineTruncates(t *testing.T) {
	long := make([]byte, 300)
	for i := range long {
		long[i] = 'x'
	}
	got := oneLine(string(long))
	if len([]rune(got)) != 203 { // 200 chars + "..."
		t.Errorf("expected 200 chars + '...', got %d runes", len([]rune(got)))
	}
}

// TestShortenSnippetStripsHarnessTags: a session title derived from the
// first user message must not show the Claude Code harness/IDE wrapper
// blocks (e.g. <ide_opened_file>) - it should surface the actual prose,
// or fall through to "" when the message is context-only.
func TestShortenSnippetStripsHarnessTags(t *testing.T) {
	cases := []struct{ in, want string }{
		{
			"<ide_opened_file>The user opened foo.go in the IDE.</ide_opened_file>why did chat crash?",
			"why did chat crash?",
		},
		{
			"<system-reminder>be brief</system-reminder>\n\nlet's continue the audit",
			"let's continue the audit",
		},
		{ // context-only message -> empty, so the caller tries the next turn
			"<ide_opened_file>opened a file</ide_opened_file>",
			"",
		},
		{ // plain prose is untouched
			"no tags here",
			"no tags here",
		},
	}
	for _, c := range cases {
		if got := shortenSnippet(c.in); got != c.want {
			t.Errorf("shortenSnippet(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestVisibleTranscriptOmitsProtocolThinkingAndToolBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "visible.jsonl")
	body := `{"type":"user","timestamp":"2026-09-27T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"<system-reminder>hidden protocol</system-reminder>keep this request"},{"type":"tool_result","content":"hidden result"}]}}
{"type":"assistant","timestamp":"2026-09-27T10:00:01Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden thought"},{"type":"tool_use","name":"Read","input":{"path":"secret"}},{"type":"text","text":"keep this answer"},{"type":"image","source":"hidden image"}]}}
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	turns, err := VisibleTranscript(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].Text != "keep this request" || turns[1].Text != "keep this answer" {
		t.Fatalf("visible turns = %+v", turns)
	}
	joined := turns[0].Text + turns[1].Text
	for _, hidden := range []string{"hidden protocol", "hidden result", "hidden thought", "secret", "hidden image"} {
		if strings.Contains(joined, hidden) {
			t.Fatalf("ineligible block %q reached visible transcript: %q", hidden, joined)
		}
	}
}

// TestAggregateRangesFrom pins the phase-3 multi-range membership in
// one pass: index alignment, BOTH-ends-inclusive bounds, overlapping
// ranges double-counting independently, an open-ended (zero Until)
// range, a disjoint range matching nothing, and a zero-width point
// range. Only assistant output tokens count; user / no-timestamp /
// non-jsonl lines are ignored.
func TestAggregateRangesFrom(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // AggregateFrom/Window/Ranges hit the disk-cache sidecar under support.Path("cache","transcripts")
	dir := t.TempDir()
	s1 := `{"type":"assistant","message":{"role":"assistant","usage":{"output_tokens":10}},"timestamp":"2026-05-16T10:00:00Z"}
{"type":"assistant","message":{"role":"assistant","usage":{"output_tokens":20}},"timestamp":"2026-05-16T11:00:00Z"}
{"type":"user","message":{"role":"user","content":"q"},"timestamp":"2026-05-16T12:00:00Z"}`
	s2 := `{"type":"assistant","message":{"role":"assistant","usage":{"output_tokens":30}},"timestamp":"2026-05-16T12:00:00Z"}
not json
{"type":"assistant","message":{"role":"assistant","usage":{"output_tokens":40}},"timestamp":"2026-05-16T13:00:00Z"}
{"type":"assistant","message":{"role":"assistant","usage":{"output_tokens":999}}}`
	for n, b := range map[string]string{"s1": s1, "s2": s2} {
		if err := os.WriteFile(filepath.Join(dir, n+".jsonl"), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "n.txt"), []byte("skip"), 0o644); err != nil {
		t.Fatal(err)
	}

	ranges := []TimeRange{
		{mustTime(t, "2026-05-16T10:00:00Z"), mustTime(t, "2026-05-16T11:00:00Z")}, // 10 + 20 = 30 (both ends inclusive)
		{mustTime(t, "2026-05-16T11:00:00Z"), mustTime(t, "2026-05-16T12:00:00Z")}, // 20 + 30 = 50 (overlaps prev at 11:00)
		{mustTime(t, "2026-05-16T13:00:00Z"), time.Time{}},                         // open-ended -> 40
		{mustTime(t, "2026-05-16T09:00:00Z"), mustTime(t, "2026-05-16T09:30:00Z")}, // disjoint -> 0
		{mustTime(t, "2026-05-16T12:00:00Z"), mustTime(t, "2026-05-16T12:00:00Z")}, // zero-width point -> 30
	}
	got, err := aggregateRangesFrom(dir, ranges)
	if err != nil {
		t.Fatalf("aggregateRangesFrom: %v", err)
	}
	want := []int64{30, 50, 40, 0, 30}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("range %d = %d, want %d (all %v)", i, got[i], want[i], got)
		}
	}

	// Empty ranges -> empty result, no scan.
	if r, err := aggregateRangesFrom(dir, nil); err != nil || len(r) != 0 {
		t.Errorf("empty ranges: got %v err %v", r, err)
	}
	// Missing dir is "no usage", not an error (index-aligned zeros).
	z, err := aggregateRangesFrom(filepath.Join(dir, "nope"), ranges)
	if err != nil || len(z) != len(ranges) {
		t.Fatalf("missing dir: got %v err %v", z, err)
	}
	for i, v := range z {
		if v != 0 {
			t.Errorf("missing dir range %d = %d, want 0", i, v)
		}
	}
}

func TestDiscoverProjects(t *testing.T) {
	home := discoveryHome(t)
	t.Setenv("HOME", home)

	// A real project with 2 sessions carrying its cwd.
	projWD := filepath.Join(home, "Code", "myproj")
	if err := os.MkdirAll(projWD, 0o755); err != nil {
		t.Fatal(err)
	}
	cdir := filepath.Join(home, ".claude", "projects", "-x-Code-myproj")
	if err := os.MkdirAll(cdir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","cwd":"` + projWD + `","uuid":"u1","timestamp":"2026-01-01T00:00:00Z"}` + "\n"
	for _, s := range []string{"s1.jsonl", "s2.jsonl"} {
		if err := os.WriteFile(filepath.Join(cdir, s), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// A throwaway /private/tmp session -> must be filtered out.
	tdir := filepath.Join(home, ".claude", "projects", "-private-tmp")
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(tdir, "t.jsonl"),
		[]byte(`{"type":"user","cwd":"/private/tmp","uuid":"x"}`+"\n"), 0o644)

	got, err := DiscoverProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("discovered %d, want 1 (temp must be filtered): %+v", len(got), got)
	}
	if got[0].WorkingDir != projWD || got[0].SessionCount != 2 {
		t.Errorf("got %+v, want {WorkingDir:%s SessionCount:2}", got[0], projWD)
	}
}

// TestNewestSessionFile: stat-only newest-transcript pick (the polled
// live-activity hot path must never re-parse a whole session dir).
func TestNewestSessionFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const workingDir = "/fake/proj"

	// No session dir at all: not ok.
	if _, _, ok := NewestSessionFile(workingDir); ok {
		t.Fatal("NewestSessionFile with no session dir: ok=true, want false")
	}

	dir := filepath.Join(home, ".claude", "projects", EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Empty dir: not ok.
	if _, _, ok := NewestSessionFile(workingDir); ok {
		t.Fatal("NewestSessionFile with empty dir: ok=true, want false")
	}

	older := filepath.Join(dir, "older.jsonl")
	newer := filepath.Join(dir, "newer.jsonl")
	if err := os.WriteFile(older, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Deterministic mtimes (write order is too close to trust).
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute)
	if err := os.Chtimes(newer, now, now); err != nil {
		t.Fatal(err)
	}
	// A non-transcript file must be ignored even if newest.
	junk := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(junk, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, mod, ok := NewestSessionFile(workingDir)
	if !ok || p != newer {
		t.Fatalf("NewestSessionFile = %q,%v, want %q,true", p, ok, newer)
	}
	if mod.Sub(now).Abs() > 2*time.Second {
		t.Errorf("mod = %v, want ~%v", mod, now)
	}
}

// TestTranscriptTail: the bounded tail read returns the same last turns
// as a full Transcript parse, while reading only the file's tail -- and
// tolerates the seek landing mid-line (the partial first line is
// discarded, never mis-parsed).
func TestTranscriptTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")

	var b strings.Builder
	// Bulk padding turns so the file is much larger than the tail window.
	pad := strings.Repeat("x", 1024)
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"pad %d %s"}]},"timestamp":"2026-05-16T09:00:00Z"}`+"\n",
			i, pad)
	}
	b.WriteString(`{"type":"user","message":{"role":"user","content":"penultimate"},"timestamp":"2026-05-16T10:00:00Z"}` + "\n")
	b.WriteString(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"final answer"}]},"timestamp":"2026-05-16T10:00:01Z"}` + "\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	// A window well below the file size (file is ~230KB; window 8KB) that
	// is guaranteed to start mid-record.
	turns, err := TranscriptTail(path, 2, 8*1024)
	if err != nil {
		t.Fatalf("TranscriptTail: %v", err)
	}
	if len(turns) != 2 || turns[0].Text != "penultimate" || turns[1].Text != "final answer" {
		t.Fatalf("TranscriptTail turns = %+v, want [penultimate, final answer]", turns)
	}

	// Full-parse agreement: same last turns as Transcript.
	full, err := Transcript(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(full) != 2 || full[0].Text != turns[0].Text || full[1].Text != turns[1].Text {
		t.Errorf("tail %+v disagrees with full parse %+v", turns, full)
	}

	// A file smaller than the window parses whole (no partial-line discard
	// eating the first record).
	small := filepath.Join(dir, "small.jsonl")
	if err := os.WriteFile(small,
		[]byte(`{"type":"user","message":{"role":"user","content":"only"},"timestamp":"2026-05-16T10:00:00Z"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	turns, err = TranscriptTail(small, 1, 1<<20)
	if err != nil || len(turns) != 1 || turns[0].Text != "only" {
		t.Fatalf("small-file tail = %+v (err=%v), want the single turn", turns, err)
	}
}

// mkTranscript writes a jsonl transcript with the given (type, role, model,
// text, ts) lines and returns its path. Mirrors the on-disk envelope
// (type + message{role,content,model} + timestamp).
func mkTranscript(t *testing.T, lines []transcriptFixture) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sess.jsonl")
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b,
			`{"type":%q,"timestamp":%q,"message":{"role":%q,"content":%q,"model":%q}}`+"\n",
			l.typ, l.ts, l.role, l.text, l.model)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

type transcriptFixture struct{ typ, role, model, text, ts string }

func TestLastTurnFrom(t *testing.T) {
	ts1 := "2026-07-09T10:00:00Z"
	ts2 := "2026-07-09T10:05:00Z"
	ts3 := "2026-07-09T10:10:00Z"

	t.Run("assistant spoke last, model from that turn", func(t *testing.T) {
		p := mkTranscript(t, []transcriptFixture{
			{"user", "user", "", "do the thing", ts1},
			{"assistant", "assistant", "claude-opus-4-8", "on it", ts2},
		})
		role, at, model, ok := LastTurnFrom(p)
		if !ok || role != "assistant" || model != "claude-opus-4-8" {
			t.Fatalf("got role=%q model=%q ok=%v", role, model, ok)
		}
		if !at.Equal(mustTime(t, ts2)) {
			t.Errorf("ts = %v, want %v", at, ts2)
		}
	})

	t.Run("user spoke last, model from prior assistant turn", func(t *testing.T) {
		p := mkTranscript(t, []transcriptFixture{
			{"assistant", "assistant", "claude-haiku-4-5", "done step 1", ts1},
			{"user", "user", "", "now step 2", ts3},
		})
		role, _, model, ok := LastTurnFrom(p)
		if !ok || role != "user" || model != "claude-haiku-4-5" {
			t.Fatalf("got role=%q model=%q ok=%v (want user + prior assistant model)", role, model, ok)
		}
	})

	t.Run("zero-message / abandoned spawn degrades", func(t *testing.T) {
		p := mkTranscript(t, nil)
		if role, _, _, ok := LastTurnFrom(p); ok {
			t.Fatalf("empty transcript: ok=true role=%q, want ok=false", role)
		}
	})

	t.Run("missing file degrades", func(t *testing.T) {
		if _, _, _, ok := LastTurnFrom(filepath.Join(t.TempDir(), "nope.jsonl")); ok {
			t.Fatal("missing file: ok=true, want false")
		}
	})
}

func TestOwnedSessionID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const workingDir = "/fake/owned"
	dir := filepath.Join(home, ".claude", "projects", EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	newest := filepath.Join(dir, "abc123.jsonl")
	if err := os.WriteFile(newest, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// lastChat matches the newest session id -> owned.
	if got := OwnedSessionID(workingDir, "abc123"); got != "abc123" {
		t.Errorf("matching lastChat: got %q, want abc123", got)
	}
	// lastChat points at a DIFFERENT (older) session -> not owned (a nudge
	// would resume the wrong conversation).
	if got := OwnedSessionID(workingDir, "old999"); got != "" {
		t.Errorf("stale lastChat: got %q, want empty", got)
	}
	// Empty lastChat -> not owned.
	if got := OwnedSessionID(workingDir, ""); got != "" {
		t.Errorf("empty lastChat: got %q, want empty", got)
	}
	// No sessions on disk -> not owned.
	if got := OwnedSessionID("/fake/none", "abc123"); got != "" {
		t.Errorf("no session dir: got %q, want empty", got)
	}
}

// SessionPath must reject any id that could escape the session dir (the
// /api/session path-traversal fix). Valid UUID-shaped ids still resolve.
func TestSessionPathRejectsTraversal(t *testing.T) {
	for _, bad := range []string{
		"../../etc/passwd", "../secret", "a/b", "a\\b", "..", "/abs/path", "-flag",
	} {
		if _, ok := SessionPath("/tmp", bad); ok {
			t.Errorf("SessionPath(%q) allowed a traversal/invalid id", bad)
		}
	}
	// A normal session id passes validation (file just doesn't exist here).
	if !validSessionID("80a556dd-85fb-46f9-86bb-53836e42f370") {
		t.Error("a normal UUID session id must be valid")
	}
	if validSessionID("../x") || validSessionID("") || validSessionID("a/b") {
		t.Error("traversal-ish ids must be invalid")
	}
}

func TestSessionFileByID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const wd = "/fake/byid"
	dir := filepath.Join(home, ".claude", "projects", EncodePath(wd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "abc.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := SessionFileByID(wd, "abc"); !ok {
		t.Error("existing id: ok=false")
	}
	for _, id := range []string{"", "missing", "../abc", "a/b", "abc.jsonl"} {
		if _, _, ok := SessionFileByID(wd, id); ok {
			t.Errorf("id %q: ok=true, want false", id)
		}
	}
}

// A streamed assistant message is several lines sharing message.id +
// requestId with identical input/cache usage and a growing output. Stats,
// the `usage` pane, and the quota window all read this aggregate, so each
// message must count once at its final usage.
//
// Fixture: message A = 4 lines (in 11054, out 7,7,7,441), B = 1 line (in 5001, out 50).
//
//	per-line: assistant 5, in 4*11054+5001 = 49217, out 462+50 = 512
//	merged:   assistant 2, in 11054+5001   = 16055, out 441+50 = 491
func TestAggregateCountsAStreamedMessageOnce(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	a := func(out int, ts string) string {
		return `{"type":"assistant","requestId":"req_A","message":{"id":"msg_A","role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":2,"cache_read_input_tokens":11052,"output_tokens":` +
			strconv.Itoa(out) + `}},"timestamp":"` + ts + `"}`
	}
	body := a(7, "2026-05-16T13:00:01Z") + "\n" + a(7, "2026-05-16T13:00:01Z") + "\n" +
		a(7, "2026-05-16T13:00:02Z") + "\n" + a(441, "2026-05-16T13:00:03Z") + "\n" +
		`{"type":"assistant","requestId":"req_B","message":{"id":"msg_B","role":"assistant","content":[{"type":"text","text":"y"}],"usage":{"input_tokens":1,"cache_creation_input_tokens":5000,"output_tokens":50}},"timestamp":"2026-05-16T13:01:00Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	since := mustTime(t, "2026-05-16T12:00:00Z")
	all, win, err := AggregateWindowFrom(dir, since, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Stats{"all": all, "window": win} {
		if s.AssistantMessages != 2 || s.InputTokens != 16055 || s.OutputTokens != 491 {
			t.Errorf("%s = msgs %d in %d out %d, want 2 / 16055 / 491", name, s.AssistantMessages, s.InputTokens, s.OutputTokens)
		}
	}
	outs, err := aggregateRangesFrom(dir, []TimeRange{{Since: since}})
	if err != nil || outs[0] != 491 {
		t.Errorf("ranges out = %v err %v, want 491", outs, err)
	}
}

// discoveryHome returns a HOME the discoverer will not filter out as
// throwaway. It filters /tmp and /private/tmp, so prefer t.TempDir() (macOS
// /var/folders) and fall back to /var/tmp only when the temp dir sits under
// /tmp. Lane sandboxes deny writes to /var/tmp, so it is the last resort and
// the test skips, not fails, when even that is refused.
func discoveryHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if home != "/tmp" && home != "/private/tmp" &&
		!strings.HasPrefix(home, "/tmp/") && !strings.HasPrefix(home, "/private/tmp/") {
		return home
	}
	alt, err := os.MkdirTemp("/var/tmp", "commandem-discovery-")
	if err != nil {
		t.Skipf("temp dir %s is filtered as throwaway and /var/tmp is unwritable: %v", home, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(alt) })
	return alt
}
