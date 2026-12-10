package agentpolicy

import "testing"

// Owner 2026-12-10: `cd "~/Documents/<deck>/<build>" && rm -f deck-v22.p* && ...`
// carded as builtin_check in Full (policy_audit.jsonl 15:26-15:29). A
// non-recursive glob delete of files inside a subfolder of a personal
// directory is the same built-in heuristic as a plain `rm file`: it cards only
// in Ask mode. A match-all glob, a recursive delete, a glob directly in the
// personal root and anything in ~/.ssh keep carding everywhere.
func TestRmFileGlobInPersonalSubfolderCardsOnlyInAskMode(t *testing.T) {
	dir := fxHome + "/Documents/Deck Folder/build"
	for _, tc := range []struct {
		name, command  string
		cardOutsideAsk bool
	}{
		{"cd then rm -f glob", `cd "` + dir + `" && rm -f deck-v22.p* closing.png && ls`, false},
		{"rm -f glob by path", `rm -f "` + dir + `"/deck-v22.p*`, false},
		{"match-all glob", `rm -f "` + dir + `"/*`, true},
		{"recursive glob", `rm -rf "` + dir + `"/deck-*`, true},
		{"glob in personal root", "rm -f " + fxHome + "/Documents/deck*", true},
		{"glob in ~/.ssh", "rm -f " + fxHome + "/.ssh/id_*", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits := ClassifyProtected(fxQuery("Bash", tc.command, ""))
			if card, _ := CardHits(hits, true); len(card) == 0 {
				t.Fatalf("Ask mode must card %q: %+v", tc.command, hits)
			}
			card, disclosed := CardHits(hits, false)
			if got := len(card) > 0; got != tc.cardOutsideAsk {
				t.Errorf("outside Ask, card=%v want %v (card %+v, disclosed %+v)", got, tc.cardOutsideAsk, card, disclosed)
			}
		})
	}
}
