package roadmap

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"testing"
)

func TestAuditOwnerFieldsDivergingOnlyOnGitHubStillPush(t *testing.T) {
	for _, which := range []string{"title", "uncheck"} {
		t.Run(which, func(t *testing.T) {
			mission := registry.Mission{Id: "m-12345678", Title: "Owner title", Status: "now", Issue: 42, Tasks: []registry.MissionTask{{Title: "task", Done: true}}}
			gh := IssueSide{Title: mission.Title, Body: UpsertTaskBlock("", mission.Tasks)}
			mission = Reconcile(mission, gh, RememberedRules{}).Merged
			if which == "title" {
				gh.Title = "Remote title"
			} else {
				gh.Body = UpsertTaskBlock("", []registry.MissionTask{{Title: "task"}})
			}
			result := Reconcile(mission, gh, RememberedRules{})
			if !result.Push {
				t.Fatalf("owner-wins fields diverge but no remote correction: %+v", result)
			}
			if result.Merged.Title != "Owner title" || !result.Merged.Tasks[0].Done {
				t.Fatal("owner state changed")
			}
		})
	}
}
