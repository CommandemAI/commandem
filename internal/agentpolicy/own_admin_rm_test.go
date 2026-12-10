package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Captured card 2026-12-09 13:38:19Z (critical-rm): a lane clearing a stale
// cherry-pick in its own slot's admin directory. Outside Ask mode it runs and
// is disclosed; the admin directory itself, the shared .git and $HOME still card.
func TestOwnWorktreeAdminDeleteCardsOnlyInAskMode(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "Code", "Commandem")
	slot := filepath.Join(home, "Code", "worktrees", "commandem-claude-9")
	admin := filepath.Join(project, ".git", "worktrees", "commandem-claude-9")
	for _, d := range []string{filepath.Join(admin, "sequencer"), slot} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(slot, ".git"), "gitdir: "+admin+"\n")
	write(filepath.Join(admin, "gitdir"), filepath.Join(slot, ".git")+"\n")
	write(filepath.Join(admin, "CHERRY_PICK_HEAD"), "x\n")

	q := func(cmd string) []Hit {
		return ClassifyProtected(ProtectedQuery{
			PostureQuery: PostureQuery{SupportDir: filepath.Join(home, "support"), Home: home, Cwd: project, Tool: "Bash", Command: cmd},
			ProjectRoot:  project,
		})
	}
	exact := "cd " + slot + ` && gd=$(git rev-parse --git-dir) && ls $gd | grep -i -E "cherry|sequencer"; rm -f $gd/CHERRY_PICK_HEAD && rm -rf $gd/sequencer; git switch -c agent/claude-9-wipe-demote main 2>&1 | tail -1; git log -1 --oneline`
	for _, tc := range []struct {
		name, cmd      string
		cardOutsideAsk bool
	}{
		{"exact captured command", exact, false},
		{"admin dir itself", "cd " + slot + " && gd=$(git rev-parse --git-dir) && rm -rf $gd", true},
		{"shared .git", "rm -rf " + filepath.Join(project, ".git"), true},
		{"slot root", "cd " + home + " && rm -rf " + slot, true},
		{"home", "rm -rf $HOME", true},
		{"admin gitdir back-pointer", "cd " + slot + " && gd=$(git rev-parse --git-dir) && rm -f $gd/gitdir", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits := UnliftedHits(policy.Effective{}, q(tc.cmd))
			if len(hits) == 0 {
				t.Fatalf("expected a protected hit for %q", tc.cmd)
			}
			if card, _ := CardHits(hits, true); len(card) == 0 {
				t.Errorf("Ask mode must card %q: %+v", tc.cmd, hits)
			}
			card, _ := CardHits(hits, false)
			if got := len(card) > 0; got != tc.cardOutsideAsk {
				t.Errorf("outside Ask card=%v want %v for %q: %+v", got, tc.cardOutsideAsk, tc.cmd, hits)
			}
		})
	}
}

// The classifier lowercases path forms. On a case-sensitive filesystem the
// admin directory's gitdir back-pointer must still be found, so the own-slot
// exemption holds there; two case variants of one name stay guarded.
func TestReadFoldFileCaseSensitiveFilesystem(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := filepath.Join(root, "Mixed", "Case")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "gitdir"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	lower := filepath.Join(root, "mixed", "case", "gitdir")
	if b, err := readFoldFile(lower); err != nil || string(b) != "ok" {
		t.Fatalf("lowercased path not found: %q %v", b, err)
	}
	// Ambiguity (only possible on a case-sensitive volume) must fail closed.
	if err := os.MkdirAll(filepath.Join(root, "MIXED"), 0o700); err == nil {
		if _, serr := os.Stat(filepath.Join(root, "Mixed", "Case")); serr == nil {
			if ents, _ := os.ReadDir(root); len(ents) > 1 {
				if _, err := readFoldFile(lower); err == nil {
					t.Fatal("ambiguous case variants must not resolve")
				}
			}
		}
	}
}
