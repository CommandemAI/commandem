package workbench

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func envFixture(t *testing.T) (repo, wt string) {
	t.Helper()
	repo = newRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env\n.env.local\nsecrets/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tracked.env"), []byte("T=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", "ignore")
	wt = filepath.Join(filepath.Dir(repo), "wt")
	run(t, repo, "worktree", "add", wt, "-b", "agent/x")
	return repo, wt
}

func TestCopyIgnoredOnlyIgnoredAndNeverOverwrites(t *testing.T) {
	repo, wt := envFixture(t)
	write := func(p, c string) {
		if err := os.WriteFile(filepath.Join(repo, p), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "SECRET=primary\n")
	write(".env.local", "LOCAL=primary\n")
	write("notes.txt", "untracked, not ignored\n")
	// An already-present file in the workbench must survive.
	if err := os.WriteFile(filepath.Join(wt, ".env.local"), []byte("LOCAL=mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := CopyIgnored(repo, wt, []string{".env", ".env.local", "notes.txt", "tracked.env", "../outside", "/etc/passwd"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Copied) != 1 || rep.Copied[0] != ".env" {
		t.Fatalf("only .env may be copied, got %+v", rep)
	}
	got, _ := os.ReadFile(filepath.Join(wt, ".env"))
	if string(got) != "SECRET=primary\n" {
		t.Fatalf("copied content wrong: %q", got)
	}
	if kept, _ := os.ReadFile(filepath.Join(wt, ".env.local")); string(kept) != "LOCAL=mine\n" {
		t.Fatalf("existing file was overwritten: %q", kept)
	}
	if _, err := os.Stat(filepath.Join(wt, "notes.txt")); err == nil {
		t.Fatal("a non-ignored file must never be copied")
	}
	reasons := map[string]string{}
	for _, s := range rep.Skipped {
		reasons[s.Name] = s.Reason
	}
	for _, name := range []string{".env.local", "notes.txt", "../outside", "/etc/passwd"} {
		if reasons[name] == "" {
			t.Errorf("%s must be reported skipped, got %+v", name, rep.Skipped)
		}
	}
	// tracked.env is tracked (not ignored): skipped, and git sees no new file.
	if st := run(t, wt, "status", "--porcelain"); st != "" {
		t.Fatalf("copy must leave the workbench clean, git status: %q", st)
	}
	// Report carries names only.
	for _, s := range rep.Skipped {
		if strings.Contains(s.Reason, "primary") || strings.Contains(s.Name, "SECRET") {
			t.Fatalf("report leaked content: %+v", s)
		}
	}
	// Nested ignored file keeps its relative path.
	if err := os.MkdirAll(filepath.Join(repo, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("secrets/k.txt", "k\n")
	rep, err = CopyIgnored(repo, wt, []string{"secrets/*"})
	if err != nil || len(rep.Copied) != 1 || rep.Copied[0] != "secrets/k.txt" {
		t.Fatalf("nested copy: %+v %v", rep, err)
	}
	if fi, _ := os.Stat(filepath.Join(wt, "secrets", "k.txt")); fi == nil || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("copied secret must not be group/world readable")
	}
}

func TestPortBlocksDoNotOverlapAndAreStable(t *testing.T) {
	s := EnvStore{Dir: t.TempDir()}
	type blk struct{ a, b int }
	var blocks []blk
	first := map[string]SlotEnv{}
	for _, agent := range []string{"claude-1", "claude-2", "claude-3", "claude-4"} {
		e, err := s.Ensure("Proj", agent, "/w/"+agent, 10)
		if err != nil {
			t.Fatal(err)
		}
		first[agent] = e
		blocks = append(blocks, blk{e.PortStart, e.PortStart + e.PortCount})
	}
	// Another project shares the same allocator.
	other, _ := s.Ensure("Other", "claude-1", "/o", 10)
	blocks = append(blocks, blk{other.PortStart, other.PortStart + other.PortCount})
	for i := range blocks {
		if blocks[i].a < PortBase {
			t.Fatalf("block below base: %+v", blocks[i])
		}
		for j := i + 1; j < len(blocks); j++ {
			if blocks[i].a < blocks[j].b && blocks[j].a < blocks[i].b {
				t.Fatalf("blocks overlap: %+v %+v", blocks[i], blocks[j])
			}
		}
	}
	// Re-take: same block, even if the configured size changed.
	again, _ := s.Ensure("Proj", "claude-2", "/w/claude-2", 25)
	if again.PortStart != first["claude-2"].PortStart || again.PortCount != 10 {
		t.Fatalf("block moved across re-take: %+v vs %+v", again, first["claude-2"])
	}
	// Removal frees the block for the next slot.
	if err := s.Forget("Proj", "claude-1"); err != nil {
		t.Fatal(err)
	}
	re, _ := s.Ensure("Proj", "codex-1", "/w/codex-1", 10)
	if re.PortStart != first["claude-1"].PortStart {
		t.Fatalf("freed block not reused: %d vs %d", re.PortStart, first["claude-1"].PortStart)
	}
	if env := re.Environ(); len(env) != 2 || env[0] != "COMMANDEM_PORT="+itoa(re.PortStart) || env[1] != "COMMANDEM_PORT_COUNT=10" {
		t.Fatalf("environ: %v", env)
	}
	if e, ok := s.LookupDir("/w/claude-2/sub"); !ok || e.Agent != "claude-2" {
		t.Fatalf("LookupDir inside slot: %+v %v", e, ok)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestRunScriptReportsFailureTimeoutAndExportsPorts(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(t.TempDir(), "logs", "s.log")
	env := []string{"COMMANDEM_PORT=41000", "COMMANDEM_PORT_COUNT=10"}
	if err := RunScript(dir, `echo "p=$COMMANDEM_PORT n=$COMMANDEM_PORT_COUNT" > out.txt`, env, 5*time.Second, log, "setup"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "out.txt")); strings.TrimSpace(string(b)) != "p=41000 n=10" {
		t.Fatalf("ports not exported: %q", b)
	}
	err := RunScript(dir, "echo boom; exit 3", env, 5*time.Second, log, "setup")
	if err == nil || !strings.Contains(err.Error(), "setup failed") || !strings.Contains(err.Error(), log) {
		t.Fatalf("failure must be reported with the log path: %v", err)
	}
	start := time.Now()
	err = RunScript(dir, "sleep 30", nil, 300*time.Millisecond, log, "setup")
	if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 5*time.Second {
		t.Fatalf("timeout must kill and report: %v after %s", err, time.Since(start))
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "boom") {
		t.Fatalf("output must reach the log")
	}
}

func TestReadEnvConfig(t *testing.T) {
	d := t.TempDir()
	if c, err := ReadEnvConfig(d); err != nil || !c.Empty() {
		t.Fatalf("absent file is the zero config: %+v %v", c, err)
	}
	os.WriteFile(filepath.Join(d, "commandem.toml"), []byte("name='x'\n[workbench]\nsetup='make deps'\nteardown='make clean'\ncopy=['.env']\nports=10\ntimeout_seconds=9\n"), 0o644)
	c, err := ReadEnvConfig(d)
	if err != nil || c.Setup != "make deps" || c.Teardown != "make clean" || len(c.Copy) != 1 || c.PortCount() != 10 || c.Timeout() != 9*time.Second {
		t.Fatalf("%+v %v", c, err)
	}
	os.WriteFile(filepath.Join(d, "commandem.toml"), []byte("[workbench\n"), 0o644)
	if _, err := ReadEnvConfig(d); err == nil {
		t.Fatal("a malformed file must be an error")
	}
}
