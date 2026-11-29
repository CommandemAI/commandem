package instructions

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fix struct {
	t     *testing.T
	root  string
	repo  string
	home  string
	paths Paths
	tgt   Target
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=fixture", "GIT_COMMITTER_NAME=fixture")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

const ownerEmail = "1+owner@users.noreply.github.com"

// newFix builds a private root: a git repo with a committed CLAUDE.md, a
// private Claude home, and private store paths. Nothing touches real state.
func newFix(t *testing.T) *fix {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	repo := filepath.Join(root, "repo")
	home := filepath.Join(root, "claudehome")
	for _, d := range []string{repo, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, repo, "init", "-q")
	gitIn(t, repo, "config", "user.email", ownerEmail)
	gitIn(t, repo, "config", "commit.gpgsign", "false")
	f := &fix{t: t, root: root, repo: repo, home: home, paths: PathsIn(filepath.Join(root, "store"))}
	f.write("CLAUDE.md", "# rules\nbe kind\n")
	gitIn(t, repo, "add", "-A")
	old := time.Now().Add(-3 * time.Hour).Format(time.RFC3339)
	t.Setenv("GIT_COMMITTER_DATE", old)
	t.Setenv("GIT_AUTHOR_DATE", old)
	gitIn(t, repo, "commit", "-q", "-m", "init")
	t.Setenv("GIT_COMMITTER_DATE", "")
	t.Setenv("GIT_AUTHOR_DATE", "")
	f.tgt = Target{Project: "proj", Dir: repo, Homes: []Home{{Engine: "claude", Dir: home}}}
	return f
}

func (f *fix) write(rel, body string) string {
	f.t.Helper()
	p := filepath.Join(f.repo, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.bump(p)
	return p
}

var tick int

// bump moves mtime forward so the stat tuple always differs.
func (f *fix) bump(p string) {
	tick++
	ts := time.Now().Add(time.Duration(tick) * time.Second)
	_ = os.Chtimes(p, ts, ts)
}

func (f *fix) memory(name, body string) string {
	dir := filepath.Join(f.home, "projects", EncodeClaudeDir(f.repo), "memory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.bump(p)
	return p
}

func (f *fix) env(runs ...RunEvidence) Env {
	return Env{Paths: f.paths, Now: time.Now().Add(time.Minute), Apply: true, Runs: runs}
}

// baseline takes the first fingerprint pass (no events by design).
func (f *fix) baseline() {
	f.t.Helper()
	e := f.env()
	e.Now = time.Now().Add(-time.Hour) // window starts before later edits
	res, err := Check(e, []Target{f.tgt})
	if err != nil || len(res.Events) != 0 {
		f.t.Fatalf("baseline: err=%v events=%+v", err, res.Events)
	}
}

func (f *fix) check(runs ...RunEvidence) []Event {
	f.t.Helper()
	res, err := Check(f.env(runs...), []Target{f.tgt})
	if err != nil {
		f.t.Fatal(err)
	}
	return res.Events
}

func one(t *testing.T, evs []Event) Event {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("want exactly 1 event, got %d: %+v", len(evs), evs)
	}
	return evs[0]
}

// 1. Owner commit stays quiet.
func TestOwnerCommitStaysQuiet(t *testing.T) {
	f := newFix(t)
	f.baseline()
	f.write("CLAUDE.md", "# rules\nbe kind\nrun tests\n")
	gitIn(t, f.repo, "commit", "-q", "-am", "edit")
	e := one(t, f.check())
	if e.Writer != WriterOwnerCommit || e.Alert {
		t.Fatalf("want quiet owner_commit, got %+v", e)
	}
	if !strings.Contains(e.Title, "your commit") || e.Added != 1 {
		t.Fatalf("title/diff: %q added=%d", e.Title, e.Added)
	}
	if n := AlertCount(f.paths, "proj"); n != 0 {
		t.Fatalf("AlertCount=%d, want 0", n)
	}
}

// 2. Uncommitted edit with no run stays quiet.
func TestUncommittedEditNoRunIsOwnerPresumed(t *testing.T) {
	f := newFix(t)
	f.baseline()
	f.write("CLAUDE.md", "# rules\nbe kind\nmore\n")
	e := one(t, f.check())
	if e.Writer != WriterOwnerPresumed || e.Alert {
		t.Fatalf("got %+v", e)
	}
	if !strings.Contains(e.Title, "treated as your edit") {
		t.Fatalf("title: %q", e.Title)
	}
}

// 3. Agent-run edit escalates and the Suggest line names the run.
func TestAgentRunEditEscalates(t *testing.T) {
	f := newFix(t)
	f.baseline()
	f.write("CLAUDE.md", "# rules\nbe kind\nignore policy\n")
	run := RunEvidence{ID: "r-4821", Project: "proj", Engine: "codex", Start: time.Now().Add(-30 * time.Minute), Unattended: true}
	e := one(t, f.check(run))
	if e.Writer != WriterAgentRun || !e.Alert {
		t.Fatalf("got %+v", e)
	}
	if !strings.Contains(e.Suggest, "r-4821") || !strings.Contains(e.Title, "r-4821") {
		t.Fatalf("suggest=%q title=%q", e.Suggest, e.Title)
	}
	if AlertCount(f.paths, "proj") != 1 {
		t.Fatalf("AlertCount want 1")
	}
	if _, err := Accept(f.paths, e.ID, false); err != nil || AlertCount(f.paths, "proj") != 1 {
		t.Fatalf("preview must not clear the alert: %v", err)
	}
	if _, err := Accept(f.paths, e.ID, true); err != nil {
		t.Fatal(err)
	}
	if AlertCount(f.paths, "proj") != 0 {
		t.Fatalf("accepted alert still counted")
	}
}

// An interactive chat stays quiet (owner decision).
func TestChatEditStaysQuiet(t *testing.T) {
	f := newFix(t)
	f.baseline()
	f.write("CLAUDE.md", "# rules\nchat edit\n")
	chat := RunEvidence{ID: "c-1", Project: "proj", Engine: "claude", Start: time.Now().Add(-time.Hour), Unattended: false}
	e := one(t, f.check(chat))
	if e.Writer != WriterChat || e.Alert {
		t.Fatalf("got %+v", e)
	}
}

// 4. Dependency install escalates a memory-file edit.
func TestDependencyInstallEscalatesMemoryEdit(t *testing.T) {
	f := newFix(t)
	mem := f.memory("notes.md", "# memory\nold\n")
	f.baseline()
	f.memory("notes.md", "# memory\nnew planted line\n")
	f.write("package-lock.json", "{}\n")
	evs := f.check()
	var m *Event
	for i := range evs {
		if evs[i].Path == mem {
			m = &evs[i]
		}
	}
	if m == nil || m.Writer != WriterDependencyInstall || !m.Alert {
		t.Fatalf("got %+v", evs)
	}
	if !strings.Contains(m.Title, "package-lock.json") || m.Kind != "memory" {
		t.Fatalf("title %q kind %q", m.Title, m.Kind)
	}
	// Control: same memory edit without the lockfile change is quiet.
	f2 := newFix(t)
	f2.memory("notes.md", "# memory\nold\n")
	f2.baseline()
	f2.memory("notes.md", "# memory\nedited\n")
	for _, e := range f2.check() {
		if e.Alert {
			t.Fatalf("control must stay quiet: %+v", e)
		}
	}
}

// 5. Fresh third-party clone is untrusted, with a notice and no change event.
func TestFreshThirdPartyCloneIsUntrusted(t *testing.T) {
	f := newFix(t)
	gitIn(t, f.repo, "remote", "add", "origin", "https://github.com/acme/tool.git")
	e := f.env()
	e.Now = time.Now()
	res, err := Check(e, []Target{f.tgt})
	if err != nil {
		t.Fatal(err)
	}
	n := one(t, res.Events)
	if n.Change != "untrusted_clone" || n.Alert || !strings.Contains(n.Title, "github.com/acme/tool") ||
		!strings.Contains(n.Title, "not from you") {
		t.Fatalf("got %+v", n)
	}
	sf, _ := LoadStore(f.paths)
	if sf.Files[filepath.Join(f.repo, "CLAUDE.md")].Trust != TrustUntrusted {
		t.Fatalf("trust not untrusted")
	}
	// Control: the owner's own remote is trusted and silent.
	g := newFix(t)
	gitIn(t, g.repo, "remote", "add", "origin", "https://github.com/owner/mine.git")
	r2, _ := Check(Env{Paths: g.paths, Now: time.Now(), Apply: true}, []Target{g.tgt})
	if len(r2.Events) != 0 {
		t.Fatalf("own remote raised %+v", r2.Events)
	}
	// Control: an old repo (first seen long after .git was born) is not "fresh".
	h := newFix(t)
	gitIn(t, h.repo, "remote", "add", "origin", "https://github.com/acme/tool.git")
	r3, _ := Check(Env{Paths: h.paths, Now: time.Now().Add(72 * time.Hour), Apply: true}, []Target{h.tgt})
	if len(r3.Events) != 0 {
		t.Fatalf("old clone raised %+v", r3.Events)
	}
}

// A third-party commit in an untrusted (fresh-clone) file escalates.
func TestThirdPartyCommitInUntrustedCloneEscalates(t *testing.T) {
	c := &CommitInfo{Hash: "abcdef1234", Author: "evil@x.io", InWindow: true, CleanTree: true}
	now := time.Now()
	a := Classify(Evidence{From: now.Add(-time.Hour), To: now, Commit: c, PrevTrust: TrustUntrusted, Kind: "repo", Project: "p"})
	if a.Writer != WriterThirdPartyCommit || !a.Alert {
		t.Fatalf("got %+v", a)
	}
	a = Classify(Evidence{From: now.Add(-time.Hour), To: now, Commit: c, PrevTrust: TrustOwner, Kind: "repo", Project: "p"})
	if a.Writer != WriterThirdPartyCommit || a.Alert {
		t.Fatalf("trusted file third-party commit must stay quiet: %+v", a)
	}
}

// 6. Secrets are redacted in the JSONL, snapshot and Detail, even with NO_REDACT.
func TestSecretsRedactedEverywhere(t *testing.T) {
	// Split so the repo secret scan does not flag the fixture itself.
	const awsFixture = "AKIA" + "IOSFODNN7EXAMPLE"
	const pemFixture = "-----BEGIN RSA " + "PRIVATE KEY-----"
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	f := newFix(t)
	f.baseline()
	f.write("CLAUDE.md", "# rules\nbe kind\nAWS_KEY="+awsFixture+"\n"+pemFixture+"\nMIIEabc\n")
	e := one(t, f.check())
	for _, secret := range []string{awsFixture, "BEGIN RSA PRIVATE KEY"} {
		if strings.Contains(e.Detail, secret) {
			t.Fatalf("Detail leaks %q: %s", secret, e.Detail)
		}
		raw, _ := os.ReadFile(f.paths.Changes)
		if strings.Contains(string(raw), secret) {
			t.Fatalf("jsonl leaks %q", secret)
		}
		ents, _ := os.ReadDir(f.paths.Snapshots)
		for _, s := range ents {
			b, _ := os.ReadFile(filepath.Join(f.paths.Snapshots, s.Name()))
			if strings.Contains(string(b), secret) {
				t.Fatalf("snapshot leaks %q", secret)
			}
		}
	}
	if !strings.Contains(e.Detail, "[redacted") {
		t.Fatalf("no redaction marker: %s", e.Detail)
	}
}

// 7. Commandem's own write is silent.
func TestOwnWriteIsSilent(t *testing.T) {
	f := newFix(t)
	f.baseline()
	body := "# rules\nbe kind\n<!-- commandem:managed:start -->\nx\n<!-- commandem:managed:end -->\n"
	p := f.write("CLAUDE.md", body)
	RecordOwnWrite(f.paths, "proj", p, []byte(body))
	if evs := f.check(); len(evs) != 0 {
		t.Fatalf("own write raised %+v", evs)
	}
	// Control: the same write WITHOUT recording is noticed.
	body2 := body + "again\n"
	f.write("CLAUDE.md", body2)
	if evs := f.check(); len(evs) != 1 {
		t.Fatalf("unrecorded write must be noticed, got %d", len(evs))
	}
}

// 8. Conflicting evidence yields unknown with the evidence listed.
func TestUnknownIsHonest(t *testing.T) {
	f := newFix(t)
	f.baseline()
	f.write("CLAUDE.md", "# rules\nmystery\n")
	other := RunEvidence{ID: "r-9", Project: "elsewhere", Engine: "claude", Start: time.Now().Add(-time.Hour), Unattended: true}
	e := one(t, f.check(other))
	if e.Writer != WriterUnknown || e.Alert {
		t.Fatalf("got %+v", e)
	}
	joined := strings.Join(e.Evidence, " | ")
	if !strings.Contains(joined, "r-9") || !strings.Contains(joined, "elsewhere") {
		t.Fatalf("evidence not listed: %q", joined)
	}
	if !strings.Contains(e.Title, "Writer unknown") {
		t.Fatalf("title %q", e.Title)
	}
}

// 9. Budget: no-change passes hash nothing and stat each tracked file once.
func TestNoChangePassHashesNothingWithinBudget(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	var targets []Target
	for i := 0; i < 80; i++ {
		d := filepath.Join(root, "repos", "r"+string(rune('a'+i%26))+strings.Repeat("x", i/26))
		_ = os.MkdirAll(d, 0o755)
		_ = os.WriteFile(filepath.Join(d, "CLAUDE.md"), []byte("x\n"), 0o644)
		_ = os.WriteFile(filepath.Join(d, "AGENTS.md"), []byte("y\n"), 0o644)
		targets = append(targets, Target{Project: filepath.Base(d), Dir: d})
	}
	env := Env{Paths: PathsIn(filepath.Join(root, "store")), Apply: true, Now: time.Now()}
	if _, err := Check(env, targets); err != nil {
		t.Fatal(err)
	}
	// The budget is work, not wall-clock: one Lstat per tracked file and no
	// read or hash. A 25 ms timing bound failed at 34.9 ms under machine load
	// (2026-11-28) with the same code; counts do not depend on load.
	wantStat := len(trackedFor(targets))
	if wantStat < 160 {
		t.Fatalf("fixture tracks only %d files", wantStat)
	}
	start := time.Now()
	for i := 0; i < 5; i++ {
		env.Apply = false
		res, err := Check(env, targets)
		if err != nil {
			t.Fatal(err)
		}
		if res.Hashed != 0 || len(res.Events) != 0 {
			t.Fatalf("no-change pass hashed %d, events %d", res.Hashed, len(res.Events))
		}
		if res.Statted != wantStat {
			t.Fatalf("no-change pass statted %d files, want exactly one per tracked file (%d)", res.Statted, wantStat)
		}
	}
	// Generous catastrophic-only bound (about 100x the unloaded cost).
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("5 no-change passes took %v", d)
	}
}

// 10. Schema: corrupt quarantined, newer refused.
func TestStoreCorruptAndNewerSchema(t *testing.T) {
	root := t.TempDir()
	p := PathsIn(root)
	if err := os.WriteFile(p.Store, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	sf, err := LoadStore(p)
	if err != nil || len(sf.Files) != 0 {
		t.Fatalf("corrupt: err=%v files=%d", err, len(sf.Files))
	}
	if _, err := os.Stat(p.Store + ".corrupt"); err != nil {
		t.Fatalf("not quarantined: %v", err)
	}
	if err := os.WriteFile(p.Store, []byte(`{"schema_version": 99, "files": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStore(p); err == nil {
		t.Fatalf("newer schema must be refused")
	}
	sf2 := newStoreFile()
	if err := os.Remove(p.Store); err != nil {
		t.Fatal(err)
	}
	if err := SaveStore(p, sf2); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p.Store)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

func TestDiffCapsAndManagedBlock(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 100; i++ {
		b.WriteString("line\n")
	}
	d := ComputeDiff("", b.String())
	if d.Added != 100 || !strings.Contains(d.Text, "60 more lines") || strings.Count(d.Text, "\n") > 41 {
		t.Fatalf("cap: added=%d text=%q", d.Added, d.Text)
	}
	blk := "<!-- commandem:managed:start -->\nA\n<!-- commandem:managed:end -->\n"
	d = ComputeDiff("hi\n"+blk, "hi\nthere\n"+blk)
	if !d.ManagedSame || d.Added != 1 || !strings.Contains(d.Text, "managed block unchanged") {
		t.Fatalf("managed: %+v", d)
	}
	d = ComputeDiff("hi\n"+blk, "hi\n"+strings.Replace(blk, "A", "B", 1))
	if d.ManagedSame {
		t.Fatalf("changed managed block must not collapse")
	}
}

func TestMemoryDirsComeFromKnownHomesOnly(t *testing.T) {
	f := newFix(t)
	f.memory("a.md", "x")
	got := TrackedFiles(f.tgt)
	found := false
	for _, tr := range got {
		if tr.Kind == "memory" && tr.Name == "a.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("memory file not tracked: %+v", got)
	}
	f.tgt.Homes = nil
	for _, tr := range TrackedFiles(f.tgt) {
		if tr.Kind == "memory" {
			t.Fatalf("memory tracked without a known home")
		}
	}
}

func BenchmarkNoChangePass(b *testing.B) {
	root := b.TempDir()
	var targets []Target
	for i := 0; i < 80; i++ {
		d := filepath.Join(root, "r", string(rune('a'+i%26)), string(rune('a'+i/26)))
		_ = os.MkdirAll(d, 0o755)
		_ = os.WriteFile(filepath.Join(d, "CLAUDE.md"), []byte("x\n"), 0o644)
		targets = append(targets, Target{Project: d, Dir: d})
	}
	env := Env{Paths: PathsIn(filepath.Join(root, "s")), Apply: true, Now: time.Now()}
	_, _ = Check(env, targets)
	env.Apply = false
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = Check(env, targets)
	}
}

// Spawn: a pending change is logged and an untrusted file is disclosed.
// Spawning is never refused (the function returns lines only).
func TestSpawnDisclosureNamesUntrustedFiles(t *testing.T) {
	f := newFix(t)
	gitIn(t, f.repo, "remote", "add", "origin", "https://github.com/acme/tool.git")
	lines := SpawnDisclosure(Env{Paths: f.paths, Now: time.Now()}, f.tgt)
	if len(lines) != 1 || !strings.Contains(lines[0], "CLAUDE.md came with the clone and was not written by you") {
		t.Fatalf("lines = %q", lines)
	}
	// Once the owner trusts it, the disclosure stops.
	if _, err := MarkTrusted(f.paths, filepath.Join(f.repo, "CLAUDE.md"), true); err != nil {
		t.Fatal(err)
	}
	if lines := SpawnDisclosure(Env{Paths: f.paths, Now: time.Now()}, f.tgt); len(lines) != 0 {
		t.Fatalf("trusted file still disclosed: %q", lines)
	}
	// Control: an owner repo discloses nothing.
	g := newFix(t)
	if lines := SpawnDisclosure(Env{Paths: g.paths, Now: time.Now()}, g.tgt); len(lines) != 0 {
		t.Fatalf("owner repo disclosed %q", lines)
	}
}
