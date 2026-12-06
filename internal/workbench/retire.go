package workbench

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/safegit"
)

// keepBranchTime is the UTC timestamp used in keep/ ref names.
const keepBranchTime = "20060102T150405.000000000Z"

// RetireSlotBranch disposes of the pool ref agent/<slot> during keep-work
// removal. The next take recreates that ref with worktree add -b, and git
// refuses when the name already exists. Trigger: rm --keep-work deleted only
// the branch the slot was on, so a slot that had moved to a task branch left
// agent/<slot> behind.
//
// A ref checked out in st.Dir is left alone. The caller deletes that branch
// after the worktree is gone, and its commits already sit on the keep
// snapshot. A ref checked out anywhere else is an error. A missing ref is
// success. A tip contained in trunk is deleted. Any other tip is renamed to
// keep/<slot>-branch-<timestamp> so those commits stay reachable. The
// returned name is empty when the ref was deleted, missing, or left for the
// caller.
func RetireSlotBranch(repo string, st State, now time.Time) (string, error) {
	slot := Slugify(st.Agent)
	if slot == "" {
		return "", fmt.Errorf("cannot retire a workbench branch without a slot name")
	}
	if st.Trunk == "" || st.Trunk == "HEAD" {
		return "", fmt.Errorf("cannot retire slot branch %s without a named trunk", slot)
	}
	base := BranchFor(slot)
	tip, err := gitRO(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+base)
	if err != nil {
		if gitQuietMissing(err) {
			return "", nil
		}
		return "", err
	}
	if tip == "" {
		return "", nil
	}
	own, other, err := slotBranchCheckout(repo, base, st.Dir)
	if err != nil {
		return "", err
	}
	if other != "" {
		return "", fmt.Errorf("slot branch %s is checked out in %s", base, other)
	}
	if own {
		return "", nil
	}
	trunkTip, err := gitRO(repo, "rev-parse", "--verify", st.Trunk+"^{commit}")
	if err != nil {
		return "", err
	}
	ahead, err := gitRO(repo, "rev-list", "--count", tip, "^"+trunkTip)
	if err != nil {
		return "", err
	}
	ref := "refs/heads/" + base
	if ahead == "0" {
		script := fmt.Sprintf("start\ndelete %s %s\nprepare\ncommit\n", ref, tip)
		if err := updateRefs(repo, script); err != nil {
			return "", fmt.Errorf("cannot delete merged slot branch %s: %w", base, err)
		}
		return "", nil
	}
	name := "keep/" + slot + "-branch-" + now.UTC().Format(keepBranchTime)
	dst := "refs/heads/" + name
	script := fmt.Sprintf("start\ncreate %s %s\ndelete %s %s\nprepare\ncommit\n", dst, tip, ref, tip)
	if err := updateRefs(repo, script); err != nil {
		return "", fmt.Errorf("cannot rename unlanded slot branch %s to %s: %w", base, name, err)
	}
	got, err := gitRO(repo, "rev-parse", "--verify", dst+"^{commit}")
	if err != nil || got != tip {
		return "", fmt.Errorf("renamed slot branch %s does not resolve to %s", name, tip)
	}
	return name, nil
}

func gitQuietMissing(err error) bool {
	return err != nil && strings.HasSuffix(err.Error(), ": exit status 1")
}

// slotBranchCheckout reports whether branch is checked out in ownDir and, if
// it is checked out somewhere else, that other worktree path.
func slotBranchCheckout(repo, branch, ownDir string) (own bool, other string, err error) {
	out, err := gitRO(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return false, "", err
	}
	want := "branch refs/heads/" + branch
	var dir string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case line == want:
			if sameWorktree(dir, ownDir) {
				own = true
			} else if other == "" {
				other = dir
			}
		}
	}
	return own, other, nil
}

func sameWorktree(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	ra, ea := filepath.EvalSymlinks(a)
	rb, eb := filepath.EvalSymlinks(b)
	return ea == nil && eb == nil && filepath.Clean(ra) == filepath.Clean(rb)
}

func updateRefs(repo, script string) error {
	cmd := safegit.Command(nil, repo, "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(script)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return err
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}
