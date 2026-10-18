//go:build darwin || linux

package approvalexplain

import "testing"

func TestPrivateRetainedRowsCannotBecomeObservedExplanation(t *testing.T) {
	for _, mode := range []string{"incognito", "strict"} {
		t.Run(mode, func(t *testing.T) {
			event := fixtureEvent("private-fixture", "allow", "desktop_chat")
			event.PrivacyMode = mode
			dir := t.TempDir()
			fixtureFile(t, dir, fixtureBytes(t, event))
			read := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
			if len(read.events) != 0 || !read.Coverage.Incomplete {
				t.Error("retained private-mode row became an explanation candidate")
			}
			for _, input := range []ReadResult{read, fixtureResult(event)} {
				out := Project("private-fixture", []ReadResult{input})
				if out.State != "unobserved" || out.MatchedRows != 0 || !out.Incomplete {
					t.Error("private-mode evidence acquired an observed owner or decision")
				}
			}
		})
	}
}

func TestStandardAndLegacyPrivacyRowsRemainHealthyOpposites(t *testing.T) {
	for _, mode := range []string{"standard", ""} {
		t.Run("mode-"+mode, func(t *testing.T) {
			event := fixtureEvent("regular-privacy-fixture", "allow", "desktop_chat")
			event.PrivacyMode = mode
			dir := t.TempDir()
			fixtureFile(t, dir, fixtureBytes(t, event))
			read := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
			out := Project("regular-privacy-fixture", []ReadResult{read})
			if len(read.events) != 1 || read.Coverage.Incomplete || out.State != "resolved_allow" || out.MatchedRows != 1 {
				t.Fatal("healthy standard/legacy privacy opposite failed")
			}
		})
	}
}
