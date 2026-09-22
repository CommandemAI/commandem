package main

import "testing"

func TestGeneratedBriefSyncIsNotCapturedAsLesson(t *testing.T) {
	for _, subject := range []string{
		"docs(brief): sync current mission history",
		"  DOCS(BRIEF): SYNC managed guides  ",
	} {
		if !isGeneratedBriefSync(subject) {
			t.Errorf("isGeneratedBriefSync(%q) = false, want true", subject)
		}
	}
	if isGeneratedBriefSync("docs(brief): explain the managed contract") {
		t.Error("ordinary brief documentation must remain eligible for capture")
	}
}
