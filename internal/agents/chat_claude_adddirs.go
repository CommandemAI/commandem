package agents

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/support"
)

// Mission m-7d8da19f task 5: --add-dir for Claude chat. Grok gets
// grokWorkspaceDirectories() (the support directory and the worktree pool).
// Claude gets that list without the support directory: the owner's
// 2026-12-09 sandbox review decided the support folder is not a Claude chat
// root (it holds other accounts' homes, approvals and settings), and --add-dir
// would also remove claude's own read prompt there.
//
// --add-dir only widens claude's own working-directory permission layer. The
// OS floor (claude_chat_sandbox.go) is built without reference to it, so an
// added directory is writable only if the floor already granted it; otherwise
// it is read-only. TestClaudeAddDirsNeverBecomeWriteRoots pins that.

// claudeAddDirExtras returns the --add-dir argv and the spawn notice.
func claudeAddDirExtras(opts ChatOpts) (args, notices []string) {
	work := grokWorkspaceDirectory(opts.WorkingDir)
	state := grokWorkspaceDirectory(support.Dir())
	var dirs []string // display forms: the web chat stream must not carry absolute paths
	for _, dir := range grokWorkspaceDirectories() {
		if dir == "" || dir == work || pathOverlaps(dir, state) {
			continue
		}
		dirs = append(dirs, addDirLabel(dir))
		args = append(args, "--add-dir", dir)
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	return args, []string{"Added directories for Claude: " + strings.Join(dirs, ", ") +
		". They are for reading; the sandbox still decides where this chat can write, and the Commandem support folder is not included."}
}

// pathOverlaps reports whether a equals b or either contains the other.
func pathOverlaps(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	sep := string(filepath.Separator)
	return a == b || strings.HasPrefix(a, b+sep) || strings.HasPrefix(b, a+sep)
}

// addDirLabel shows a directory without an absolute path: ~/... under the
// home directory, otherwise just its name.
func addDirLabel(dir string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if real, err := filepath.EvalSymlinks(home); err == nil {
			home = real
		}
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.Base(dir)
}
