package registry

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestBackfillTaskIDsIsDeterministicAndPreservesIdentityAcrossReorder(t *testing.T) {
	base := []Mission{{
		Id: "m-1234abcd", Title: "Projection", Status: "now",
		Tasks: []MissionTask{{Title: "Alpha"}, {Title: "Beta"}, {Title: "Alpha"}},
	}}
	clone := func() []Mission {
		out := append([]Mission(nil), base...)
		out[0].Tasks = append([]MissionTask(nil), base[0].Tasks...)
		return out
	}
	first, second := clone(), clone()
	firstReport, err := BackfillTaskIDs(first)
	if err != nil {
		t.Fatal(err)
	}
	secondReport, err := BackfillTaskIDs(second)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(firstReport, secondReport) {
		t.Fatalf("same migration input was not deterministic:\n%+v\n%+v", firstReport, secondReport)
	}
	if firstReport.TaskCount != 3 || firstReport.MissionCount != 1 || len(firstReport.Assignments) != 3 || !strings.HasPrefix(firstReport.Digest, "sha256:") {
		t.Fatalf("report = %+v", firstReport)
	}
	seen := map[string]bool{}
	for _, task := range first[0].Tasks {
		if !validRoadmapID(task.Id, "t-") || seen[task.Id] {
			t.Fatalf("invalid or duplicate task id %q", task.Id)
		}
		seen[task.Id] = true
	}
	alphaID, betaID := first[0].Tasks[0].Id, first[0].Tasks[1].Id
	first[0].Tasks[0], first[0].Tasks[1] = first[0].Tasks[1], first[0].Tasks[0]
	first[0].Tasks[0].Title = "Beta renamed"
	if _, err := BackfillTaskIDs(first); err != nil {
		t.Fatal(err)
	}
	if first[0].Tasks[0].Id != betaID || first[0].Tasks[1].Id != alphaID {
		t.Fatalf("reorder/rename retargeted identities: %+v", first[0].Tasks)
	}
}

func TestBackfillTaskIDsNeverUsesMissionOrTaskPositionAsIdentity(t *testing.T) {
	missions := []Mission{
		{Id: "m-11111111", Tasks: []MissionTask{{Title: "Same"}}},
		{Id: "m-22222222", Tasks: []MissionTask{{Title: "Same"}}},
	}
	if _, err := BackfillTaskIDs(missions); err != nil {
		t.Fatal(err)
	}
	if missions[0].Tasks[0].Id == missions[1].Tasks[0].Id || missions[0].Tasks[0].Id == "t-00000001" || missions[1].Tasks[0].Id == "t-00000001" {
		t.Fatalf("position became identity: %+v", missions)
	}
	missions[0], missions[1] = missions[1], missions[0]
	if _, err := BackfillTaskIDs(missions); err != nil {
		t.Fatal(err)
	}
	if missions[0].Id != "m-22222222" || missions[0].Tasks[0].Id == missions[1].Tasks[0].Id {
		t.Fatalf("Mission reorder changed task ownership: %+v", missions)
	}
}

func TestTaskIDBackfillReportContainsNoTaskText(t *testing.T) {
	secretTitle := "private checklist text"
	missions := []Mission{{Id: "m-1234abcd", Tasks: []MissionTask{{Title: secretTitle}}}}
	report, err := BackfillTaskIDs(missions)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secretTitle) {
		t.Fatalf("migration report leaked task text: %s", raw)
	}
}

func TestMissionTaskIDIsAdditiveJSON(t *testing.T) {
	legacy, err := json.Marshal(MissionTask{Title: "Legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), `"id"`) {
		t.Fatalf("missing legacy id did not omit cleanly: %s", legacy)
	}
	current, err := json.Marshal(MissionTask{Id: "t-1234abcd", Title: "Current", Done: true})
	if err != nil {
		t.Fatal(err)
	}
	var oldReader struct {
		Title string `json:"title"`
		Done  bool   `json:"done"`
	}
	if err := json.Unmarshal(current, &oldReader); err != nil || oldReader.Title != "Current" || !oldReader.Done {
		t.Fatalf("older JSON reader lost known fields: %+v, %v", oldReader, err)
	}
}

func TestBackfillTaskIDsRefusesMissingMissionAndBadExistingIDs(t *testing.T) {
	if _, err := BackfillTaskIDs([]Mission{{Tasks: []MissionTask{{Title: "Needs identity"}}}}); err == nil || !strings.Contains(err.Error(), "Mission 1") {
		t.Fatalf("missing Mission identity error = %v", err)
	}
	if err := ValidateTaskIDs([]Mission{{Tasks: []MissionTask{{Id: "task-1"}}}}); err == nil || !strings.Contains(err.Error(), "invalid task id") {
		t.Fatalf("invalid task id error = %v", err)
	}
	duplicate := []Mission{
		{Tasks: []MissionTask{{Id: "t-1234abcd"}}},
		{Tasks: []MissionTask{{Id: "t-1234abcd"}}},
	}
	if err := ValidateTaskIDs(duplicate); err == nil || !strings.Contains(err.Error(), "duplicate task id") {
		t.Fatalf("duplicate task id error = %v", err)
	}
}
