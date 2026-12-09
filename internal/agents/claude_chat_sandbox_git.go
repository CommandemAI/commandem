package agents

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// addSlotGit grants a linked worktree (a workbench slot) what it needs to
// commit and clean up its own branches, whatever its HEAD is (sandbox review
// 2026-12-09, finding 3):
//
//   - its own gitdir and the shared object store, for every HEAD (agent/<name>,
//     any other branch, or detached); config.worktree stays protected;
//   - the HEAD branch's ref and reflog, unless HEAD is the trunk (the primary
//     checkout's branch, main or master): a slot never moves the trunk;
//   - the slot's own branch family agent/<slot> and agent/<slot>-<suffix>
//     (ref, reflog and their .lock files), so it can delete a branch it made;
//   - packed-refs, packed-refs.lock and packed-refs.new (git 2.51 stages the rewrite there), which git rewrites to delete any
//     packed ref (branch -d, cherry-pick --quit).
//
// Tradeoff, disclosed at spawn: packed-refs is one file holding every packed
// ref, so a slot that may rewrite it can change any ref that exists ONLY in
// packed form. A loose ref file shadows its packed value and stays unwritable,
// so the grant is made only while the trunk ref is loose; otherwise
// packed-refs stays unwritable (own-branch deletes of packed refs then fail)
// and the notice says why.
func (p *claudeChatSandbox) addSlotGit(workspace, gitDir, common string) error {
	p.roots = append(p.roots, gitDir, filepath.Join(common, "objects"))
	p.protected = append(p.protected, filepath.Join(gitDir, "config.worktree"), filepath.Join(gitDir, "config.worktree.lock"))
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return err
	}
	trunk := slotTrunkBranch(common)
	branch, onBranch := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
	if onBranch && slotRefName(branch) && branch != trunk && branch != "main" && branch != "master" {
		for _, base := range []string{"refs", filepath.Join("logs", "refs")} {
			ref := filepath.Join(common, base, "heads", branch)
			if err := ensureClaudeChatDirectory(filepath.Dir(ref)); err != nil {
				return err
			}
			p.files = append(p.files, ref, ref+".lock")
		}
		if family := slotBranchFamily(workspace, branch); family != "" {
			p.allows = append(p.allows, "^"+regexp.QuoteMeta(common)+`/(logs/)?refs/heads/agent/`+
				regexp.QuoteMeta(family)+`(-[-A-Za-z0-9_.]+)?(\.lock)?$`)
		}
	}
	if info, err := os.Lstat(filepath.Join(common, "refs", "heads", trunk)); err == nil && info.Mode().IsRegular() {
		p.files = append(p.files, filepath.Join(common, "packed-refs"), filepath.Join(common, "packed-refs.lock"), filepath.Join(common, "packed-refs.new"))
		p.discloseGit("packed-refs is writable for own-branch deletes, so a ref that exists only in packed form could be rewritten; the trunk (" + trunk + ") is a loose ref and stays unwritable")
	} else {
		// git takes packed-refs.lock to read a consistent ref snapshot.
		p.files = append(p.files, filepath.Join(common, "packed-refs.lock"))
		p.discloseGit("packed-refs stays unwritable because the trunk (" + trunk + ") is not a loose ref, so deleting a packed branch fails")
	}
	return nil
}

// slotTrunkBranch is the primary checkout's branch (the common dir's HEAD),
// falling back to main.
func slotTrunkBranch(common string) string {
	head, err := os.ReadFile(filepath.Join(common, "HEAD"))
	if err == nil {
		if b, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/"); ok && slotRefName(b) {
			return b
		}
	}
	return "main"
}

var slotRefPart = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)

// slotRefName accepts a plain branch name made of safe path components.
func slotRefName(branch string) bool {
	parts := strings.Split(branch, "/")
	if len(parts) > 8 {
		return false
	}
	for _, part := range parts {
		if !slotRefPart.MatchString(part) || strings.Contains(part, "..") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// slotBranchFamily names the workbench slot behind an agent/ branch. Slots
// live in folders named <project>-<slot> and work on agent/<slot> or
// agent/<slot>-<task>; the longest folder-name suffix that the branch starts
// with is the slot. "" when the branch is not an agent/ branch of this slot.
func slotBranchFamily(workspace, branch string) string {
	name, ok := strings.CutPrefix(branch, "agent/")
	if !ok || !gitBenchName.MatchString(name) {
		return ""
	}
	parts := strings.Split(filepath.Base(workspace), "-")
	for i := range parts {
		slot := strings.Join(parts[i:], "-")
		if slot != "" && (name == slot || strings.HasPrefix(name, slot+"-")) {
			return slot
		}
	}
	return ""
}

// discloseGit adds a git grant fact to the spawn notice.
func (p *claudeChatSandbox) discloseGit(text string) {
	p.gitNote = strings.TrimSpace(p.gitNote + " Git: " + text + ".")
}
