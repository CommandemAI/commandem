package freshseed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

type fix struct {
	root, work, canon, acctA, acctB string
}

func newFix(t *testing.T) fix {
	t.Helper()
	root := t.TempDir()
	f := fix{root: root, work: filepath.Join(root, "proj"), canon: filepath.Join(root, "dot-claude"),
		acctA: filepath.Join(root, "acct-a"), acctB: filepath.Join(root, "acct-b")}
	if err := os.MkdirAll(f.work, 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fix) memory(t *testing.T, home, index string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(home, "projects", claude.EncodePath(f.work), "memory")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (f fix) session(t *testing.T, home, id, user, assistant string, age time.Duration) {
	t.Helper()
	dir := filepath.Join(home, "projects", claude.EncodePath(f.work))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-age).UTC().Format(time.RFC3339)
	var body string
	for i := 0; i < 4; i++ { // enough turns that the tail cap matters
		body += fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":%q}}`+"\n"+
			`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`+"\n",
			ts, user, ts, assistant)
	}
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := time.Now().Add(-age)
	_ = os.Chtimes(p, mt, mt)
}

func (f fix) opts() Options {
	return Options{WorkingDir: f.work, CanonicalHome: f.canon,
		Homes: map[string]string{f.acctA: "console", f.acctB: "share"}}
}

func TestBuildCarriesCanonicalMemoryAndLinkedFiles(t *testing.T) {
	f := newFix(t)
	f.memory(t, f.canon, "- [Deploy rule](deploy.md) never deploy on Friday\n", map[string]string{
		"deploy.md": "---\nname: deploy\n---\nDeploy only from main after the gate is green.\n"})
	r := Build(f.opts())
	if r.MemoryFiles != 2 {
		t.Fatalf("memory files = %d, want index plus one linked file", r.MemoryFiles)
	}
	for _, want := range []string{"never deploy on Friday", "Deploy only from main", "Context carried into this new chat"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("seed missing %q:\n%s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, "name: deploy") {
		t.Error("front matter must be stripped")
	}
	if !strings.Contains(r.Notice, "Started with context from project memory") || strings.Contains(r.Notice, "—") {
		t.Errorf("notice = %q", r.Notice)
	}
}

func TestBuildFallsBackToNewestAccountMemoryAndNamesIt(t *testing.T) {
	f := newFix(t)
	f.memory(t, f.acctA, "- account-only fact\n", nil)
	r := Build(f.opts())
	if !strings.Contains(r.Text, "account-only fact") || !strings.Contains(r.Notice, "account console") {
		t.Fatalf("fallback not disclosed: %q / %q", r.Text, r.Notice)
	}
}

func TestBuildSessionsAcrossAccountHomesNewestFirstAndExcluded(t *testing.T) {
	f := newFix(t)
	f.session(t, f.acctA, "old-one", "first question", "first answer", 5*time.Hour)
	f.session(t, f.acctB, "mid-one", "second question", "second answer", 2*time.Hour)
	f.session(t, f.canon, "new-one", "third question", "third answer", 10*time.Minute)
	f.session(t, f.canon, "own-one", "my own chat", "mine", time.Minute)
	f.session(t, f.canon, "stale-one", "ancient question", "ancient", 40*24*time.Hour)
	o := f.opts()
	o.ExcludeSessions = []string{"own-one"}
	r := Build(o)
	if r.Sessions != SessionsMax {
		t.Fatalf("sessions = %d, want cap %d", r.Sessions, SessionsMax)
	}
	if !strings.Contains(r.Text, "third question") || !strings.Contains(r.Text, "second question") {
		t.Fatalf("two newest sessions across homes expected:\n%s", r.Text)
	}
	for _, bad := range []string{"first question", "my own chat", "ancient question"} {
		if strings.Contains(r.Text, bad) {
			t.Errorf("seed must not carry %q", bad)
		}
	}
	if !strings.Contains(r.Notice, "2 recent sessions") || !strings.Contains(r.Notice, "share") {
		t.Errorf("notice must name the sessions and their accounts: %q", r.Notice)
	}
}

func TestBuildTitlesOnlyCarriesNoTranscriptText(t *testing.T) {
	f := newFix(t)
	f.session(t, f.canon, "s1", "plan the release", "SECRET-ANSWER-TEXT", time.Hour)
	o := f.opts()
	o.TitlesOnly = true
	r := Build(o)
	if !strings.Contains(r.Text, "plan the release") {
		t.Fatalf("title expected:\n%s", r.Text)
	}
	if strings.Contains(r.Text, "SECRET-ANSWER-TEXT") {
		t.Fatal("a cross-provider seed must not carry transcript text")
	}
}

func TestBuildSkipMemoryAndNothingToCarry(t *testing.T) {
	f := newFix(t)
	f.memory(t, f.canon, "- already loaded by the agent\n", nil)
	o := f.opts()
	o.SkipMemory = true
	if r := Build(o); r.Text != "" || r.Notice != "" {
		t.Fatalf("nothing but skipped memory must give an empty seed, got %q", r.Text)
	}
}

func TestBuildCapsAreRenderSafe(t *testing.T) {
	f := newFix(t)
	big := strings.Repeat("lorem ipsum dolor sit amet ", 2000)
	links := ""
	files := map[string]string{}
	for i := 0; i < 12; i++ {
		n := fmt.Sprintf("f%d.md", i)
		links += fmt.Sprintf("- [f%d](%s) %s\n", i, n, big[:200])
		files[n] = big
	}
	f.memory(t, f.canon, links+big, files)
	for i := 0; i < 5; i++ {
		f.session(t, f.canon, fmt.Sprintf("s%d", i), big, big, time.Duration(i+1)*time.Hour)
	}
	r := Build(f.opts())
	if n := utf8.RuneCountInString(r.Text); n > TotalCap {
		t.Fatalf("seed = %d runes, cap %d", n, TotalCap)
	}
	if r.MemoryFiles > MemoryFilesMax+1 {
		t.Fatalf("memory files = %d, cap %d linked plus index", r.MemoryFiles, MemoryFilesMax)
	}
	if r.Sessions > SessionsMax {
		t.Fatalf("sessions = %d", r.Sessions)
	}
}

func TestBuildEmptyProject(t *testing.T) {
	f := newFix(t)
	if r := Build(f.opts()); r.Text != "" || r.Notice != "" {
		t.Fatalf("empty project must seed nothing: %+v", r)
	}
}

func TestWireWordsMatchVocab(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Seed struct {
			PreferenceKey string `json:"preference_key"`
			NoticePrefix  string `json:"notice_prefix"`
			Header        string `json:"header"`
		} `json:"fresh_chat_seed"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.Seed.PreferenceKey != PreferenceKey || v.Seed.NoticePrefix != NoticePrefix || v.Seed.Header != Header {
		t.Fatalf("vocab %+v drifted from Go constants", v.Seed)
	}
}
