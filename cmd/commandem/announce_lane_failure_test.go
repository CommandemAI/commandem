package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
)

func TestAnnounceLaneKeyFailureNamesCollidingTabs(t *testing.T) {
	project, a, b := "Commandem", "claude@11111111-1111-4111-8111-111111111111", "claude@22222222-2222-4222-8222-222222222222"
	rows := []chatlanes.Entry{{Project: &project, Address: &a, State: "idle"}, {Project: &project, Address: &b, State: "unknown"}}
	open := []chatlanes.OpenTab{{Project: project, PreferenceKey: "Commandem\x01tab:0", Agent: "claude", State: chatlanes.OpenTabStateNotStarted}}
	amb := announceLaneKeyFailure("commandem-coord", "Commandem", laneid.Resolution{Reason: laneid.ReasonAmbiguous, Candidates: rows}, open)
	want := `commandem: @commandem-coord lane key "Commandem|tab:0" is ambiguous: matches 3 tabs (` + a + ` idle, ` + b + ` unknown, claude not started); no note was stored.`
	if amb != want {
		t.Fatalf("ambiguous message\n got %q\nwant %q", amb, want)
	}
	off := announceLaneKeyFailure("commandem-coord", "Commandem", laneid.Resolution{Reason: laneid.ReasonOffline}, nil)
	if !strings.Contains(off, "is offline") || strings.Contains(off, "ambiguous") {
		t.Fatalf("offline message: %q", off)
	}
}
