package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func digestStatRepo(t *testing.T, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git(append([]string{"init", "-q"}, extra...)...)
	for i, body := range []string{"a\nb\nc\n", "a\nB\nc\nd\n", "x\n"} {
		name := []string{"f.txt", "f.txt", "g.txt"}[i]
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "c"+string(rune('0'+i)))
	}
	return dir
}

// Trigger: `git log --shortstat` over one busy repo took 27 s at load 77 and
// was the whole digest (40 s) leg of week --json. The bounded path must give
// the identical totals when it finishes, flag a lower bound when it cannot,
// and converge via the immutable per-commit cache.
func TestGitDigestBoundedMatchesLegacyAndConvergesAcrossDeadlines(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	dir := digestStatRepo(t)
	since := time.Now().Add(-time.Hour)
	wantCommits, _, wantFiles, wantIns, wantDel := gitDigest(dir, since)
	if wantCommits != 3 || wantIns == 0 {
		t.Fatalf("fixture broken: %d %d %d", wantCommits, wantFiles, wantIns)
	}

	expired, cancel := context.WithCancel(context.Background())
	cancel()
	st := loadDigestStatStore()
	c, _, f, i, d, partial := gitDigestBounded(expired, dir, since, st)
	if c != 3 || !partial || f+i+d != 0 {
		t.Fatalf("a deadline already past must give exact commits and a flagged lower bound: c=%d partial=%v %d/%d/%d", c, partial, f, i, d)
	}
	c, _, f, i, d, partial = gitDigestBounded(context.Background(), dir, since, st)
	if partial || c != wantCommits || f != wantFiles || i != wantIns || d != wantDel {
		t.Fatalf("bounded totals differ from legacy: got %d/%d/%d partial=%v want %d/%d/%d", f, i, d, partial, wantFiles, wantIns, wantDel)
	}
	st.save()
	warm := loadDigestStatStore()
	if len(warm.stats) != 3 {
		t.Fatalf("per-commit stats not cached: %v", warm.stats)
	}
	_, _, f, i, d, partial = gitDigestBounded(expired, dir, since, warm)
	if partial || f != wantFiles || i != wantIns || d != wantDel {
		t.Fatalf("warm cache should satisfy a dead deadline: %d/%d/%d partial=%v", f, i, d, partial)
	}
}

// A sha256 repository has 64-char headers; they must be read as headers, not
// mistaken for stat lines.
func TestGitDigestBoundedSha256Repo(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if out, err := exec.Command("git", "init", "-q", "--object-format=sha256", t.TempDir()).CombinedOutput(); err != nil {
		t.Skipf("git lacks sha256 support: %s", out)
	}
	dir := digestStatRepo(t, "--object-format=sha256")
	since := time.Now().Add(-time.Hour)
	_, _, wf, wi, wd := gitDigest(dir, since)
	_, _, f, i, d, partial := gitDigestBounded(context.Background(), dir, since, loadDigestStatStore())
	if partial || f != wf || i != wi || d != wd || wi == 0 {
		t.Fatalf("sha256 totals %d/%d/%d partial=%v want %d/%d/%d", f, i, d, partial, wf, wi, wd)
	}
}

// Trigger (review): eight project goroutines each loaded and saved the whole
// file, so the last writer won. Concurrent adds through one store must all
// survive one save.
func TestDigestStatStoreConcurrentAddsAllSurviveOneSave(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	st := loadDigestStatStore()
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			st.add(map[string]digestCommitStat{fmt.Sprintf("%040x", n+1): newDigestCommitStat(n, n, n)})
		}(n)
	}
	wg.Wait()
	st.save()
	if got := len(loadDigestStatStore().stats); got != 8 {
		t.Fatalf("lost updates: %d of 8 survived", got)
	}
}

// Trigger (review): over the cap the old code returned without saving, so it
// recomputed forever. Over the cap must reset to this run's commits.
func TestDigestStatStoreOverCapResetsToTouched(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	big := map[string]digestCommitStat{}
	for n := 0; n <= digestStatCacheMax; n++ {
		big[fmt.Sprintf("%040x", n)] = newDigestCommitStat(1, 1, 1)
	}
	b, _ := json.Marshal(digestStatFile{SchemaVersion: digestStatSchema, Stats: big})
	if err := os.WriteFile(digestStatCachePath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	st := loadDigestStatStore()
	fresh := strings.Repeat("f", 40)
	st.add(map[string]digestCommitStat{fresh: newDigestCommitStat(2, 3, 4)})
	st.save()
	got := loadDigestStatStore().stats
	if _, ok := got[fresh]; !ok || len(got) > 2 {
		t.Fatalf("cache did not reset to the touched commits: %d entries, has fresh=%v", len(got), ok)
	}
}

// Trigger (review): contract resilience. Corrupt file is quarantined (bytes
// kept), a newer schema is neither read nor rewritten, a short entry is
// recomputed rather than counted as zeros.
func TestDigestStatStoreContractResilience(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := digestStatCachePath()
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := loadDigestStatStore(); len(st.stats) != 0 {
		t.Fatal("corrupt file produced entries")
	}
	if b, err := os.ReadFile(path + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("corrupt bytes not quarantined: %v %q", err, b)
	}

	future := []byte(`{"schema_version":99,"stats":{"` + strings.Repeat("a", 40) + `":{"f":1,"i":1,"d":1}}}`)
	if err := os.WriteFile(path, future, 0o600); err != nil {
		t.Fatal(err)
	}
	st := loadDigestStatStore()
	st.add(map[string]digestCommitStat{strings.Repeat("b", 40): newDigestCommitStat(1, 1, 1)})
	st.save()
	if b, _ := os.ReadFile(path); string(b) != string(future) || len(st.stats) != 1 {
		t.Fatalf("a newer-schema file was read or rewritten: %s", b)
	}

	short := `{"schema_version":1,"stats":{"` + strings.Repeat("c", 40) + `":{"f":5},"` + strings.Repeat("d", 40) + `":{"f":1,"i":2,"d":3},"zz":{"f":1,"i":1,"d":1}}}`
	if err := os.WriteFile(path, []byte(short), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadDigestStatStore().stats
	if len(got) != 1 {
		t.Fatalf("short/invalid entries must be dropped, not zero-filled: %v", got)
	}
}
