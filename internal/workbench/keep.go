package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/safegit"
)

// KeptWork identifies a local recovery branch and its verified commit.
type KeptWork struct {
	Branch string `json:"kept_branch"`
	Head   string `json:"kept_head"`
}

// NeedsKeepWork checks for unsaved work even when Git's status output is
// configured to hide untracked files.
func NeedsKeepWork(st State) (bool, error) {
	if st.Dirty || st.Ahead > 0 {
		return true, nil
	}
	status, err := gitRO(st.Dir, "status", "--porcelain", "--untracked-files=all")
	return status != "", err
}

// KeepWork saves the existing commit history, staged version, and current
// unignored files. It runs Git's ordinary commit hooks in the agent worktree.
// A failed step leaves the worktree in place and any completed commit reachable.
func KeepWork(repo string, st State, now time.Time) (KeptWork, error) {
	slot := Slugify(st.Agent)
	if st.Missing || slot == "" {
		return KeptWork{}, fmt.Errorf("cannot keep work from an unavailable workbench")
	}
	initial, err := keepHead(st)
	if err != nil {
		return KeptWork{}, err
	}
	if err := checkKeepGitOperation(st.Dir); err != nil {
		return KeptWork{}, err
	}
	branch := "keep/" + slot + "-" + now.UTC().Format(keepBranchTime)
	ref := "refs/heads/" + branch
	// Reserve the recovery name before running commit hooks. If this fails
	// (including a namespace collision), no Git staging or commit occurred.
	if _, err := git(repo, "update-ref", ref, initial, strings.Repeat("0", len(initial))); err != nil {
		return KeptWork{}, fmt.Errorf("cannot create keep branch %s: %w", branch, err)
	}
	head := initial
	finalized := false
	defer func() {
		if !finalized {
			// This can only remove our exact reservation, and the same
			// commits remain reachable from the original agent branch.
			_, _ = git(repo, "update-ref", "-d", ref, initial)
		}
	}()

	head, err = commitKeptIndex(st, head, "wip(workbench): keep staged work")
	if err != nil {
		return KeptWork{}, err
	}
	if _, err := git(st.Dir, "add", "-A", "--", "."); err != nil {
		return KeptWork{}, fmt.Errorf("cannot stage work to keep: %w", err)
	}
	head, err = commitKeptIndex(st, head, "wip(workbench): keep working files")
	if err != nil {
		return KeptWork{}, err
	}
	kept := KeptWork{Branch: branch, Head: head}
	if err := verifyKeepWorktree(st, head); err != nil {
		return KeptWork{}, err
	}
	if _, err := git(repo, "update-ref", ref, head, initial); err != nil {
		return KeptWork{}, fmt.Errorf("cannot publish keep branch %s: %w", branch, err)
	}
	finalized = true
	if err := verifyKeepRef(repo, kept); err != nil {
		return kept, err
	}
	return kept, nil
}

func checkKeepGitOperation(dir string) error {
	paths, err := gitRO(dir, "rev-parse",
		"--git-path", "MERGE_HEAD", "--git-path", "CHERRY_PICK_HEAD", "--git-path", "REVERT_HEAD",
		"--git-path", "rebase-merge", "--git-path", "rebase-apply", "--git-path", "sequencer")
	if err != nil {
		return err
	}
	for _, name := range strings.Split(paths, "\n") {
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, name)
		}
		if _, err := os.Lstat(name); err == nil {
			return fmt.Errorf("finish the Git operation before keeping this workbench (%s)", filepath.Base(name))
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func keepHead(st State) (string, error) {
	ref, err := gitRO(st.Dir, "symbolic-ref", "--quiet", "HEAD")
	if st.Branch == "" {
		// A detached slot: HEAD must still be detached.
		if err == nil {
			return "", fmt.Errorf("worktree %s no longer has a detached HEAD", st.Dir)
		}
	} else if err != nil || ref != "refs/heads/"+st.Branch {
		return "", fmt.Errorf("worktree %s no longer holds branch %s", st.Dir, st.Branch)
	}
	return gitRO(st.Dir, "rev-parse", "--verify", "HEAD^{commit}")
}

func commitKeptIndex(st State, expectedHead, message string) (string, error) {
	head, err := keepHead(st)
	if err != nil {
		return "", err
	}
	if head != expectedHead {
		return "", fmt.Errorf("workbench head changed while saving work")
	}
	tree, err := git(st.Dir, "write-tree")
	if err != nil {
		return "", fmt.Errorf("cannot snapshot the staged index: %w", err)
	}
	headTree, err := gitRO(st.Dir, "rev-parse", "--verify", "HEAD^{tree}")
	if err != nil {
		return "", err
	}
	if tree == headTree {
		return head, nil
	}
	cmd := safegit.CommandWithHooks(nil, st.Dir, "commit", "-m", message)
	if output, err := cmd.CombinedOutput(); err != nil {
		detail := strings.TrimSpace(string(output))
		if keepSwiftFileTransportRefused(detail) {
			detail += fmt.Sprintf("\nRun `swift package resolve` in %q from your Terminal, then retry keeping the workbench.", filepath.Join(st.Dir, "menubar"))
		}
		return "", fmt.Errorf("keep-work commit failed: %w\n%s", err, detail)
	}
	next, err := keepHead(st)
	if err != nil {
		return "", err
	}
	parent, err := gitRO(st.Dir, "rev-parse", "--verify", next+"^")
	if err != nil || parent != head {
		return "", fmt.Errorf("kept commit does not extend the observed workbench head")
	}
	actualTree, err := gitRO(st.Dir, "rev-parse", "--verify", next+"^{tree}")
	if err != nil || actualTree != tree {
		return "", fmt.Errorf("kept commit tree differs from the verified staged tree")
	}
	return next, nil
}

func keepSwiftFileTransportRefused(output string) bool {
	swiftHook := false
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if hook, ok := strings.CutPrefix(line, "- hook id: "); ok {
			swiftHook = hook == "swift-test-menubar"
		}
		if swiftHook && (line == "fatal: transport 'file' not allowed" || line == "fatal: transport file not allowed") {
			return true
		}
	}
	return false
}

func verifyKeepWorktree(st State, expectedHead string) error {
	head, err := keepHead(st)
	if err != nil {
		return err
	}
	if head != expectedHead {
		return fmt.Errorf("workbench head changed after the keep snapshot")
	}
	status, err := gitRO(st.Dir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	if status != "" {
		return fmt.Errorf("workbench has changes outside the verified keep snapshot")
	}
	return nil
}

func verifyKeepRef(repo string, kept KeptWork) error {
	head, err := gitRO(repo, "rev-parse", "--verify", "refs/heads/"+kept.Branch+"^{commit}")
	if err != nil || head != kept.Head {
		return fmt.Errorf("keep branch %s no longer resolves to %s", kept.Branch, kept.Head)
	}
	return nil
}

// RemoveKeptWork removes a clean worktree using Git's nonforced operation.
// It retires a leftover agent/<slot> ref first, then deletes only the exact
// checked-out ref backed by the still-verified keep ref.
func RemoveKeptWork(repo string, st State, kept KeptWork) error {
	if err := verifyKeepWorktree(st, kept.Head); err != nil {
		return err
	}
	if err := verifyKeepRef(repo, kept); err != nil {
		return err
	}
	// Retire a leftover agent/<slot> before the worktree is removed, so a
	// failure leaves the slot in place. The checked-out branch is skipped
	// here and deleted below once the worktree is gone.
	if _, err := RetireSlotBranch(repo, st, time.Now()); err != nil {
		return err
	}
	if err := removeWorktree(repo, st.Dir, false); err != nil {
		return err
	}
	if err := ConfirmRemoved(st.Dir); err != nil {
		return err
	}
	if st.Branch == "" {
		// Detached slot: the keep branch is the only ref; none to delete.
		return nil
	}
	script := fmt.Sprintf(
		"start\nverify refs/heads/%s %s\ndelete refs/heads/%s %s\nprepare\ncommit\n",
		kept.Branch, kept.Head, st.Branch, kept.Head,
	)
	if err := updateRefs(repo, script); err != nil {
		return fmt.Errorf("worktree removed but agent ref retained: %w", err)
	}
	return nil
}
