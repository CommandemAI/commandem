package main

import (
	"strings"
	"testing"
)

func TestRoadmapRefusesTypedOwnerStepWithoutNext(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	note := "```owner-step\n" + `{"fields":[{"label":"Artifact","value":"/workspace/out","kind":"path"}]}` + "\n```"
	code, _, stderr := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha,
		"--add-task", "Inspect build", "--task-state", "ask", "--task-note", note)
	if code == 0 || !strings.Contains(stderr, "what_happens_next") {
		t.Errorf("filing invalid owner step returned %d: %s", code, stderr)
	}
	if q := queueSteps(t).AdmiralSteps; q.Count != 0 {
		t.Errorf("invalid owner step was written: %+v", q)
	}
}

func TestRoadmapFilesValidTypedOwnerStep(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	const path = "/workspace/Release Files/Build.zip"
	note := "```owner-step\n" + `{"fields":[{"label":"Artifact","value":"` + path + `","kind":"path"}],"what_happens_next":"The lane uploads it."}` + "\n```"
	addOwnerStep(t, "stepalpha", alpha, "Inspect build", note)
	q := queueSteps(t).AdmiralSteps
	if q.Count != 1 || q.NextID != q.Steps[0].ID || !strings.Contains(q.Steps[0].Message, "```text\n"+path+"\n```") {
		t.Errorf("typed owner step was not queued with copyable path: %+v", q)
	}
}
