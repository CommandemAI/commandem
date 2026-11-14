//go:build darwin

package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the trusted producer, not capture's admission of an existing R.
// No new implementation symbols or constructor relaxation are needed here.
func TestWorktreeBirthCanonicalizesAliasedTempParent(t *testing.T) {
	for _, name := range []string{"Create", "CreateAt", "ResumeAt"} {
		t.Run(name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			realParent := filepath.Join(root, "owned-real-parent")
			aliasParent := filepath.Join(root, "owned-alias-parent")
			if err := os.Mkdir(realParent, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(realParent, aliasParent); err != nil {
				t.Fatal(err)
			}
			repo, err := filepath.EvalSymlinks(initRepo(t))
			if err != nil {
				t.Fatal(err)
			}
			base, err := git(repo, "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			base = strings.TrimSpace(base)
			var create func() (*Worktree, error)
			switch name {
			case "Create":
				create = func() (*Worktree, error) { return Create(repo, "canonical-parent", "create") }
			case "CreateAt":
				create = func() (*Worktree, error) { return CreateAt(repo, "canonical-parent", "at", base) }
			case "ResumeAt":
				prior, err := Create(repo, "canonical-parent", "prior")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = prior.Discard() })
				anchor, ok := RecordedAnchor(prior.Branch)
				if !ok {
					t.Fatal("INSTRUMENT_INVALID: initial worktree anchor not recorded")
				}
				if err := prior.Remove(); err != nil {
					t.Fatal(err)
				}
				create = func() (*Worktree, error) { return ResumeAt(repo, prior.Branch, base, anchor) }
			}
			t.Setenv("TMPDIR", aliasParent)
			wt, err := create()
			if err != nil {
				t.Fatalf("%s with owned aliased temp parent: %v", name, err)
			}
			t.Cleanup(func() { _ = wt.Discard() })
			canonical, err := filepath.EvalSymlinks(wt.Dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("WORKTREE_BIRTH_PATH_RECEIPT api=%s returned=%q canonical=%q", name, wt.Dir, canonical)
			if wt.Dir != canonical || filepath.Dir(wt.Dir) != realParent {
				t.Fatalf("WORKTREE_BIRTH_RECORDED_LEXICAL_ALIAS: %s must create and record canonical R before agent execution: %q", name, wt.Dir)
			}
			if info, err := os.Lstat(wt.Dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				t.Fatalf("new run root must be an actual owned directory: %v", err)
			}
			if wt.Base() != base {
				t.Fatalf("birth path normalization changed base: got %q want %q", wt.Base(), base)
			}
			if err := wt.Verify(); err != nil {
				t.Fatalf("canonical birth must retain recorded plumbing: %v", err)
			}
		})
	}
}
