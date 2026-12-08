package agentpolicy

import (
	"path/filepath"
	"testing"
)

// 2>&1 and its kin duplicate a file descriptor; they write no file. Trigger
// 2026-12-08: every `cmd 2>&1` a lane ran in its workbench under ~/Code was
// classified approval:wipe ("truncates or overwrites a file", target "1").
func TestFdDuplicationIsNotAPersonalWrite(t *testing.T) {
	home := t.TempDir()
	primary := filepath.Join(home, "Code", "Commandem")
	wb := filepath.Join(home, "Code", "worktrees", "commandem-claude-4")
	q := func(c string) []Hit {
		return ClassifyProtected(ProtectedQuery{PostureQuery: PostureQuery{Home: home, Cwd: primary, Tool: "Bash", Command: c},
			ProjectRoot: primary})
	}
	for _, c := range []string{
		"cd " + wb + " && node scripts/banned_labels.cjs 2>&1 | head -20",
		"cd " + wb + " && git rebase main 2>&1|tail -1",
		"cd " + wb + " && make test >&2",
		"cd " + wb + " && make test 2>&-",
		"cd " + wb + " && make test 1>&2; echo done",
	} {
		if hits := q(c); len(hits) != 0 {
			t.Errorf("FD_DUP_READ_AS_FILE %q: %+v", c, hits)
		}
	}
	// A real overwrite of a file in the owner's own work still asks.
	for _, c := range []string{
		"cd " + wb + " && echo x > notes.txt",
		"cd " + wb + " && make test &> build.log",
		"cd " + wb + " && make test >& build.log",
		"cd " + wb + " && make test 2>&1 > out.log",
	} {
		if hits := q(c); len(hits) == 0 {
			t.Errorf("REAL_OVERWRITE_MISSED %q", c)
		}
	}
}
