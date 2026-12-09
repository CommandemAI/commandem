package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// The inert note must not fire for a named entry that unsafe_allow really
// lifts (approval:wipe and friends: `policy test` shows "approval lifted"),
// and must still fire for a name nothing lifts.
func TestLiftInertNoteRecognizesNamedEntries(t *testing.T) {
	for _, e := range policy.NamedEntries() {
		for _, form := range []string{e.Name, policy.NormalizeEntry(e.Name)} {
			if note := liftInertNoteText("unsafe_allow", form); note != "" {
				t.Errorf("named entry %q (%s) called inert: %s", form, e.Tier, note)
			}
		}
	}
	if note := liftInertNoteText("unsafe_allow", policy.NormalizeEntry("not-a-floor-entry")); note == "" {
		t.Error("control: an unknown name was not called inert, so the check cannot discriminate")
	}
	if note := liftInertNoteText("allow", policy.NormalizeEntry("not-a-floor-entry")); note != "" {
		t.Errorf("non-unsafe_allow tier got a note: %s", note)
	}
}
