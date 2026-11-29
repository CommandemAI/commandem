package handoffnote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(t *testing.T) (work string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "cm"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	work = filepath.Join(root, "proj")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", work}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "trunk")
	git("commit", "-q", "--allow-empty", "-m", "feat: first change")
	git("commit", "-q", "--allow-empty", "-m", "fix: second change")
	toml := "name = \"proj\"\nmode = \"self\"\n\n[[mission]]\ntitle = \"Ship the carry\"\nstatus = \"now\"\n\n[[mission]]\ntitle = \"Later thing\"\nstatus = \"next\"\n"
	_ = os.WriteFile(filepath.Join(work, "commandem.toml"), []byte(toml), 0o600)
	return work
}

func transcript(t *testing.T, dir, summary string, turns ...[2]string) string {
	t.Helper()
	var b strings.Builder
	for i, tn := range turns {
		b.WriteString(`{"type":"` + tn[0] + `","uuid":"u` + string(rune('a'+i)) + `","timestamp":"2026-11-28T10:0` + string(rune('0'+i%10)) + `:00Z","message":{"role":"` + tn[0] + `","content":` + quote(tn[1]) + "}}\n")
	}
	if summary != "" {
		b.WriteString(`{"type":"user","isCompactSummary":true,"uuid":"s","timestamp":"2026-11-28T11:00:00Z","message":{"role":"user","content":` + quote(summary) + "}}\n")
	}
	p := filepath.Join(dir, "sess.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}

const summaryText = `1. Primary Request and Intent:
   Build the carry-over.

7. Pending Tasks:
   - Wire the settings picker
   - Add the digest seed

8. Current Work:
   Writing the handoff package. Waiting on claude-3 to confirm the graph fix.

9. Optional Next Step:
   Run the focused Go tests, then the Swift snapshots.
`

func TestUpdateFromCompactionSummary(t *testing.T) {
	work := env(t)
	tp := transcript(t, t.TempDir(), summaryText, [2]string{"user", "hi"}, [2]string{"assistant", "hello"})
	if err := Update(Input{Project: "proj", WorkingDir: work, Session: "sess-1", Transcript: tp, Kind: KindCompaction}); err != nil {
		t.Fatal(err)
	}
	n, err := Load("proj")
	if err != nil {
		t.Fatal(err)
	}
	if n.Branch != "trunk" || len(n.RecentCommits) != 2 || !strings.Contains(n.RecentCommits[0], "second change") {
		t.Fatalf("git facts: %+v", n)
	}
	if len(n.NowMissions) != 1 || n.NowMissions[0] != "Ship the carry" {
		t.Fatalf("missions: %v", n.NowMissions)
	}
	if len(n.Threads) != 2 || n.Threads[0] != "Wire the settings picker" {
		t.Fatalf("threads: %v", n.Threads)
	}
	joined := strings.Join(n.InFlight, "|")
	if !strings.Contains(joined, "Writing the handoff package") || !strings.Contains(joined, "Waiting on claude-3") {
		t.Fatalf("in flight (incl. waiting lane): %v", n.InFlight)
	}
	if !strings.Contains(n.Plan, "focused Go tests") {
		t.Fatalf("plan: %q", n.Plan)
	}
	if len(n.Sources) != 1 || n.Sources[0].Session != "sess-1" || n.Sources[0].Kind != KindCompaction || n.Sources[0].At == "" {
		t.Fatalf("sources: %+v", n.Sources)
	}
	if fi, err := os.Stat(Path("proj")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("note file: %v %v", fi, err)
	}
}

func TestUpdateWithoutSummaryIsBoundedDeterministic(t *testing.T) {
	work := env(t)
	long := strings.Repeat("x", 5000)
	tp := transcript(t, t.TempDir(), "",
		[2]string{"user", "please fix the sidebar " + long},
		[2]string{"assistant", "Done with the sidebar.\nStill waiting for the reviewer lane to answer.\n" + long})
	if err := Update(Input{Project: "proj", WorkingDir: work, Session: "s2", Transcript: tp, Kind: KindSessionEnd}); err != nil {
		t.Fatal(err)
	}
	n, _ := Load("proj")
	if len(n.Threads) != 1 || !strings.HasPrefix(n.Threads[0], "Last request: please fix the sidebar") || len([]rune(n.Threads[0])) > ItemCap {
		t.Fatalf("threads: %v", n.Threads)
	}
	if len(n.InFlight) != 1 || !strings.Contains(n.InFlight[0], "waiting for the reviewer") {
		t.Fatalf("in flight: %v", n.InFlight)
	}
	if !strings.HasPrefix(n.Plan, "Last reply:") || len([]rune(n.Plan)) > PlanCap {
		t.Fatalf("plan: %q", n.Plan)
	}
}

func TestIncognitoAndStrictPrivacyNeverWrite(t *testing.T) {
	work := env(t)
	tp := transcript(t, t.TempDir(), summaryText, [2]string{"user", "hi"})
	for name, in := range map[string]Input{
		"incognito": {Incognito: true},
		"strict":    {Privacy: "strict"},
	} {
		in.Project, in.WorkingDir, in.Session, in.Transcript, in.Kind = "proj", work, "s", tp, KindSessionEnd
		if err := Update(in); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(Path("proj")); !os.IsNotExist(err) {
			t.Fatalf("%s: a note was written", name)
		}
	}
}

func TestCorruptIsQuarantinedAndNewerSchemaIsNeverRewritten(t *testing.T) {
	work := env(t)
	p := Path("proj")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte("{not json"), 0o600)
	n, err := Load("proj")
	if err != nil || n.Project != "" {
		t.Fatalf("corrupt must read as empty: %+v %v", n, err)
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("quarantine: %v", err)
	}
	newer := []byte(`{"schema": 99, "project": "proj", "plan": "from the future"}`)
	_ = os.WriteFile(p, newer, 0o600)
	if err := Update(Input{Project: "proj", WorkingDir: work, Kind: KindSessionEnd}); err != ErrNewerSchema {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(newer) {
		t.Fatal("a newer-schema file must stay byte-identical")
	}
}

func TestIdleUpdatesAreDebounced(t *testing.T) {
	work := env(t)
	now := time.Now()
	if err := Update(Input{Project: "proj", WorkingDir: work, Kind: KindIdle, Now: now}); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(Path("proj"))
	if err := Update(Input{Project: "proj", WorkingDir: work, Kind: KindIdle, Now: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(Path("proj")); string(again) != string(first) {
		t.Fatal("an idle update within the debounce window must not rewrite")
	}
	if err := Update(Input{Project: "proj", WorkingDir: work, Kind: KindIdle, Now: now.Add(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if later, _ := os.ReadFile(Path("proj")); string(later) == string(first) {
		t.Fatal("an idle update past the window must refresh")
	}
}

func TestRenderDeterministicOnlyDropsTranscriptText(t *testing.T) {
	n := Note{Branch: "trunk", RecentCommits: []string{"abc fix"}, NowMissions: []string{"M1"},
		Threads: []string{"SECRET-THREAD"}, InFlight: []string{"SECRET-FLIGHT"}, Plan: "SECRET-PLAN",
		Sources: []Source{{Session: "abcdefgh1", Kind: KindIdle, At: "t"}}}
	full := Render(n, false, time.Now())
	for _, w := range []string{"trunk", "abc fix", "M1", "SECRET-THREAD", "SECRET-FLIGHT", "SECRET-PLAN", "abcdefgh"} {
		if !strings.Contains(full, w) {
			t.Fatalf("full render lacks %q:\n%s", w, full)
		}
	}
	det := Render(n, true, time.Now())
	if strings.Contains(det, "SECRET") || !strings.Contains(det, "trunk") || !strings.Contains(det, "M1") {
		t.Fatalf("deterministic render:\n%s", det)
	}
}

func TestSizeIsCapped(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("7. Pending Tasks:\n")
	for i := 0; i < 50; i++ {
		sb.WriteString("   - " + strings.Repeat("y", 900) + "\n")
	}
	ex := fromSummary(sb.String())
	if len(ex.Threads) != ItemsMax {
		t.Fatalf("items = %d", len(ex.Threads))
	}
	for _, it := range ex.Threads {
		if len([]rune(it)) > ItemCap {
			t.Fatal("item over cap")
		}
	}
}

// The note is transcript-derived and is re-injected into new chats and read by
// other providers, so a secret in the transcript must not reach the stored file
// (mission m-17cf3691). The token is built at runtime so no literal lands in
// the repo.
func TestUpdateRedactsSecretsFromTranscript(t *testing.T) {
	token := "sk-ant-" + strings.Repeat("abcDEF0123", 4)
	work := env(t)
	summary := strings.Replace(summaryText, "Writing the handoff package.", "Writing the handoff package with key "+token+".", 1)
	for name, tp := range map[string]string{
		"summary": transcript(t, t.TempDir(), summary, [2]string{"user", "hi"}),
		"tail": transcript(t, t.TempDir(), "",
			[2]string{"user", "use this key " + token + " for the call"},
			[2]string{"assistant", "Plan: rotate " + token + "\nStill waiting for the reviewer to reply with " + token}),
	} {
		if err := Update(Input{Project: "proj", WorkingDir: work, Session: "s", Transcript: tp, Kind: KindSessionEnd}); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(Path("proj"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), token) || strings.Contains(string(raw), "abcDEF0123") {
			t.Fatalf("%s: the stored note carries a planted token:\n%s", name, raw)
		}
	}
}
