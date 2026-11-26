package registry

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestWriteMissionsGuardsOwnerStepNotes(t *testing.T) {
	root := t.TempDir()
	legacy := "ghp_" + strings.Repeat("m", 36)
	current := []Mission{{Id: "m-00000001", Title: "Fixture", Status: "now", Tasks: []MissionTask{{
		Id: "t-00000001", Title: "Inspect result", State: TaskStateAsk, Note: "Old note " + legacy,
	}}}}
	// Seed data created before the guard through the same format used on disk.
	raw := fmt.Sprintf("name = \"Fixture\"\n[[mission]]\nid = %q\ntitle = %q\nstatus = \"now\"\n[[mission.task]]\nid = %q\ntitle = %q\nstate = \"ask\"\nnote = %q\n",
		current[0].Id, current[0].Title, current[0].Tasks[0].Id, current[0].Tasks[0].Title, current[0].Tasks[0].Note)
	if err := os.WriteFile(ManifestPath(root), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}

	current[0].Title = "Renamed fixture"
	if err := WriteMissions(root, current); err != nil {
		t.Fatal("an unchanged legacy note blocked an unrelated edit")
	}
	previous, err := os.ReadFile(ManifestPath(root))
	if err != nil {
		t.Fatal(err)
	}

	newValue := "AKIA" + strings.Repeat("N", 16)
	original := current[0].Tasks[0].Note
	current[0].Tasks[0].Note = "New note " + newValue
	SetTaskState(&current[0].Tasks[0], TaskStateDone)
	if err := WriteMissions(root, current); err == nil || !strings.Contains(err.Error(), "Mission 1 task 1") || strings.Contains(err.Error(), newValue) {
		t.Error("changing the owner note during closure did not safely refuse")
	}
	current[0].Tasks[0].Note = original
	current[0].Tasks = append(current[0].Tasks, MissionTask{Title: "New ask", State: TaskStateAsk, Note: newValue})
	if err := WriteMissions(root, current); err == nil || !strings.Contains(err.Error(), "Mission 1 task 2") || strings.Contains(err.Error(), newValue) {
		t.Error("adding a credential through WriteMissions did not safely refuse")
	}
	after, err := os.ReadFile(ManifestPath(root))
	if err != nil || !bytes.Equal(previous, after) {
		t.Error("a refusal changed the manifest")
	}
	current[0].Tasks = current[0].Tasks[:1]
	if err := WriteMissions(root, current); err != nil {
		t.Error("an unchanged legacy note blocked status-only closure")
	}
}
