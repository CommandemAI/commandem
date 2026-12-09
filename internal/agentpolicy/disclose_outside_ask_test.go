package agentpolicy

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Owner rule 2026-12-09: "unless we're in the ask mode the user or a set rule
// is tripped the user generally doesn't want to keep getting hammered with
// prompts". The built-in personalWrite heuristic (approval:wipe on an
// overwrite) cards only in Ask mode; elsewhere it is disclosed. Writes into
// ~/.ssh (credentials) and real wipes (home, disk) keep carding in every mode.
//
// The two commands below are the captured previews that carded 2026-12-09
// (policy_audit.jsonl, 17 pending and 6 timed-out cards), reduced to the
// shapes the classifier saw, with the fixture home in place of the real one.
func TestPersonalWriteCardsOnlyInAskMode(t *testing.T) {
	slot := fxHome + "/Code/worktrees/commandem-claude-1"
	for _, tc := range []struct {
		name, command  string
		cardOutsideAsk bool
	}{
		{"python heredoc in own slot",
			"cd " + slot + " && python3 - <<'EOF'\np='internal/agents/compactauto.go'\ns=open(p).read()\ns=s.replace('''a $x `y` ''','''b''')\nopen(p,'w').write(s)\nEOF", false},
		{"cat heredoc in slot subdir",
			"cd " + fxHome + "/Code/worktrees/commandem-claude-3/menubar && cat > Tests/CommandemMenuBarTests/RestartHistoryKeptTests.swift <<'E'\nimport XCTest\nlet s = \"$x `y`\"\nE", false},
		{"overwrite in another project", "cd " + slot + " && printf x > " + fxHome + "/Code/OtherProject/x", false},
		{"overwrite in ~/.ssh", "printf x > " + fxHome + "/.ssh/authorized_keys", true},
		{"wipe home", "rm -rf " + fxHome, true},
		{"delete ~/Code itself", "rm -rf " + fxHome + "/Code", true},
		{"delete a file in ~/.ssh", "rm " + fxHome + "/.ssh/id_ed25519", true},
		{"delete a file in another folder of ~/Code", "rm " + fxHome + "/Code/OtherProject/x", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits := ClassifyProtected(fxQuery("Bash", tc.command, ""))
			if !entrySet(UnliftedHits(policy.Effective{}, hits))[policy.EntryApprovalWipe] &&
				tc.name != "python heredoc in own slot" && tc.name != "cat heredoc in slot subdir" {
				t.Fatalf("fixture no longer trips approval:wipe: %+v", hits)
			}
			if card, _ := CardHits(hits, true); len(card) == 0 && len(hits) > 0 {
				t.Errorf("Ask mode must still card %q: %+v", tc.command, hits)
			}
			card, disclosed := CardHits(hits, false)
			if got := len(card) > 0; got != tc.cardOutsideAsk {
				t.Errorf("outside Ask, card=%v want %v for %q (card %+v, disclosed %+v)", got, tc.cardOutsideAsk, tc.command, card, disclosed)
			}
			if !tc.cardOutsideAsk && len(hits) > 0 && len(disclosed) == 0 {
				t.Errorf("a demoted hit must be disclosed, not dropped: %+v", hits)
			}
		})
	}
}
