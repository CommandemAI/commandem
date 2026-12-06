package workbench

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// submoduleRefusal is the text git prints when `worktree remove` finds nested
// repositories it will not delete (observed 2026-12-06 removing claude-8 with
// menubar/.build/checkouts/* and menubar/.live-support/fixture-repos/*).
const submoduleRefusal = "working trees containing submodules cannot be moved or removed"

// removeWorktree runs `git worktree remove`. When git refuses because of
// nested repositories it deletes only the paths git reports as IGNORED
// (`status --ignored`), then retries once. Tracked and unignored files are
// never touched; if the retry still fails, git's own error is returned.
func removeWorktree(repo, dir string, force bool) error {
	args := []string{"worktree", "remove", dir}
	if force {
		args = append(args, "--force")
	}
	_, err := git(repo, args...)
	if err == nil || !strings.Contains(err.Error(), submoduleRefusal) {
		return err
	}
	n, cerr := ClearIgnored(dir)
	if cerr != nil {
		return fmt.Errorf("%w (clearing ignored build directories failed: %v)", err, cerr)
	}
	if n == 0 {
		return err
	}
	_, err = git(repo, args...)
	return err
}

// ClearIgnored deletes every path in dir that git reports as ignored and
// returns how many it removed. The list comes from `git status --ignored`, so
// tracked and unignored files cannot be on it.
func ClearIgnored(dir string) (int, error) {
	out, err := gitRO(dir, "status", "--porcelain", "-z", "--ignored")
	if err != nil {
		return 0, err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range strings.Split(out, "\x00") {
		if !strings.HasPrefix(entry, "!! ") {
			continue
		}
		rel := filepath.Clean(strings.TrimSuffix(strings.TrimPrefix(entry, "!! "), "/"))
		if rel == "." || rel == ".git" || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		target := filepath.Join(root, rel)
		if _, err := os.Lstat(target); err != nil {
			continue
		}
		if err := removeAllWritable(target); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// removeAllWritable is os.RemoveAll that retries after making read-only
// directories (package-manager checkouts) writable.
func removeAllWritable(path string) error {
	if err := os.RemoveAll(path); err == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o755)
		}
		return nil
	})
	return os.RemoveAll(path)
}
