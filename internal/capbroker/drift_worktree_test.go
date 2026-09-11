package capbroker

import (
	"os"
	"path/filepath"
	"testing"
)

// A `--worktree` run has a .git FILE, not dir; the audit (2026-09-11) found the
// effects card + drift gate silently no-op'd there. gitConfigPath must follow
// the gitdir pointer + commondir to the shared config so both work again.
func TestWorktreeGitConfigResolved(t *testing.T) {
	root := t.TempDir()
	parentGit := filepath.Join(root, "parent", ".git")
	wtGitdir := filepath.Join(parentGit, "worktrees", "w1")
	wt := filepath.Join(root, "wt")
	for _, d := range []string{parentGit, wtGitdir, wt} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "[remote \"origin\"]\n\turl = git@github.com:acme/real.git\n"
	if err := os.WriteFile(filepath.Join(parentGit, "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	// commondir (relative, as git writes it) points from the worktree gitdir to
	// the shared .git; the worktree's .git FILE points at that gitdir.
	if err := os.WriteFile(filepath.Join(wtGitdir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+wtGitdir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := gitConfigPath(wt)
	want := filepath.Join(parentGit, "config")
	if got != want {
		t.Fatalf("gitConfigPath(worktree) = %q, want the shared config %q", got, want)
	}
	if url := gitRemoteURL(wt); url != "git@github.com:acme/real.git" {
		t.Errorf("gitRemoteURL(worktree) = %q, want the real remote (card must show it)", url)
	}
	// SampleInputs must key on the RESOLVED config so drift actually fires.
	m := SampleInputs(wt)
	if _, ok := m[want]; !ok {
		t.Errorf("SampleInputs must pin the resolved config path %q; got keys %v", want, keysOf(m))
	}
	// A plain (non-worktree) repo still resolves to workdir/.git/config.
	plain := filepath.Join(root, "plain")
	_ = os.MkdirAll(filepath.Join(plain, ".git"), 0o755)
	if got := gitConfigPath(plain); got != filepath.Join(plain, ".git", "config") {
		t.Errorf("plain repo config = %q, want workdir/.git/config", got)
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
