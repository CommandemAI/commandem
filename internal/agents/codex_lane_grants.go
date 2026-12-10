package agents

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/safegit"
)

// codexLaneWritableRoots is the Codex chat floor's grant beyond its working
// directory (Mission m-6b207f98, gap 5): the same lane-store grants the
// Claude chat floor has, and no broader. Codex's workspaceWrite sandbox
// takes writable roots, each a directory or one exact file, so:
//
//   - a workbench slot (linked worktree) gets what Claude's addSlotGit grants
//     that a root can express: its own gitdir and the object store; the HEAD
//     branch's ref and reflog with their .lock files, unless HEAD is the trunk
//     (main, master or the primary checkout's branch); and packed-refs,
//     packed-refs.lock and packed-refs.new only while the trunk is a loose ref
//     (otherwise just packed-refs.lock, which git takes to read refs);
//   - the support-folder lane stores from laneStoreGrantList (announce,
//     squadron, slot run, workbench reservations, board, receipts), the same
//     list the Claude floor and the Antigravity worker use.
//
// Not expressible as roots, so NOT granted or NOT protected, and disclosed:
// Claude's pattern grant for the slot's other agent/<slot>-* branches (not
// granted to Codex), and Claude's protection of config.worktree inside the
// gitdir (Codex's gitdir root includes it).
//
// The note is the spawn disclosure. An error reading git or the support
// directory grants nothing extra and says so.
func codexLaneWritableRoots(workingDir string) (roots []string, note string) {
	var facts []string
	if git, gitNote := codexSlotGitRoots(workingDir); len(git) > 0 || gitNote != "" {
		roots = append(roots, git...)
		if gitNote != "" {
			facts = append(facts, gitNote)
		}
	}
	if stores, err := laneStoreGrantList(); err == nil {
		roots = append(roots, stores.Dirs...)
		roots = append(roots, stores.Files...)
		facts = append(facts, "Commandem's lane stores (announce, squadron, slot run, workbench reservations, board, receipts) are writable so lane commands work")
	} else {
		facts = append(facts, "Commandem's lane stores are not writable ("+err.Error()+"), so announce, squadron and slot run fail inside Codex")
	}
	return roots, strings.Join(facts, "; ")
}

// codexSlotGitRoots is the git half. A primary checkout or a non-repository
// gets nothing (its git lives inside the working directory already).
func codexSlotGitRoots(workingDir string) ([]string, string) {
	out, err := safegit.Command(nil, workingDir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--absolute-git-dir").Output()
	if err != nil {
		return nil, ""
	}
	lines := strings.Fields(strings.TrimSpace(string(out)))
	if len(lines) < 2 {
		return nil, ""
	}
	common, gitDir := canonicalOr(lines[0]), canonicalOr(lines[1])
	if common == gitDir {
		return nil, "" // primary checkout: no linked gitdir to grant
	}
	roots := []string{gitDir, filepath.Join(common, "objects")}
	notes := []string{"this slot's own gitdir (config.worktree included, which Codex cannot protect separately) and the object store are writable"}
	trunk := slotTrunkBranch(common)
	if head, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
		branch, onBranch := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
		if onBranch && slotRefName(branch) && branch != trunk && branch != "main" && branch != "master" {
			for _, base := range []string{"refs", filepath.Join("logs", "refs")} {
				ref := filepath.Join(common, base, "heads", branch)
				if err := os.MkdirAll(filepath.Dir(ref), 0o755); err == nil {
					roots = append(roots, ref, ref+".lock")
				}
			}
			notes = append(notes, "its branch "+branch+" is writable; the trunk and other branches are not (other agent/<slot>-* branches are not granted to Codex)")
		}
	}
	if info, err := os.Lstat(filepath.Join(common, "refs", "heads", trunk)); err == nil && info.Mode().IsRegular() {
		roots = append(roots, filepath.Join(common, "packed-refs"), filepath.Join(common, "packed-refs.lock"), filepath.Join(common, "packed-refs.new"))
		notes = append(notes, "packed-refs is writable for own-branch deletes, so a ref that exists only in packed form could be rewritten; the trunk ("+trunk+") is a loose ref and stays unwritable")
	} else {
		roots = append(roots, filepath.Join(common, "packed-refs.lock"))
		notes = append(notes, "packed-refs stays unwritable because the trunk ("+trunk+") is not a loose ref")
	}
	return roots, "Git: " + strings.Join(notes, "; ")
}

func canonicalOr(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}
