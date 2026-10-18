//go:build (darwin || linux) && approvalexplain_legacy_contract

// Current-source contract controls intentionally
// interrogate the existing generic metrics reader, not the proposed new reader.
// Enable ONLY in the separately admitted RED selection; never hide them as a
// passing normal gate. A failure demonstrates unsafe reuse for this diagnostic,
// not a claim that the metrics reader promised contradictory-row preservation.
package approvalexplain

import (
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestLegacyReadBoundedSameKeyMustRetainBothExplanationCandidates(t *testing.T) {
	dir := t.TempDir()
	allow := fixtureEvent("same-key", "allow", "desktop_chat")
	deny := allow
	deny.Outcome = "deny"
	fixtureFile(t, dir, fixtureBytes(t, allow, deny))
	rows, _ := interactionevents.ReadBounded(filepath.Join(dir, GoJournal.filename()), interactionevents.DefaultReadOptions(fixtureNow))
	if len(rows) != 2 {
		t.Fatal("CONTRACT_RED: actual generic dedup erased contradictory same-ID/stage/attempt candidates")
	}
}

func TestLegacyReadBoundedFIFOIsNotSafeForExplanation(t *testing.T) {
	fifoContract(t, func(root string) string {
		_, stats := interactionevents.ReadBounded(filepath.Join(root, GoJournal.filename()), interactionevents.DefaultReadOptions(fixtureNow))
		if stats.Unavailable {
			return "refused"
		}
		return "not-refused"
	})
}

func TestLegacyReadBoundedRegularHealthyOpposite(t *testing.T) {
	dir := t.TempDir()
	fixtureFile(t, dir, fixtureBytes(t, fixtureEvent("regular-control", "allow", "desktop_chat")))
	rows, stats := interactionevents.ReadBounded(filepath.Join(dir, GoJournal.filename()), interactionevents.DefaultReadOptions(fixtureNow))
	if stats.Unavailable || stats.Missing || len(rows) != 1 || rows[0].ID != "regular-control" {
		t.Fatal("INVALID: real regular-file opposite failed")
	}
}
