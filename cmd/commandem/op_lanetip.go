package main

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// opLaneTip returns the commit Commandem itself recorded when it captured the
// lane's run (worktree.Commit), never a value re-read from the branch ref,
// which a run or a sibling lane could have repointed (second audit S4). Empty
// when this process recorded none; integration then has no tip to pin and says
// so rather than trusting the ref.
func opLaneTip(project, branch string) string {
	if strings.TrimSpace(branch) == "" {
		return ""
	}
	sha, _ := worktree.RecordedTip(branch)
	return sha
}
