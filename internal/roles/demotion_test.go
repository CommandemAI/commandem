package roles

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"testing"
)

func TestDemote(t *testing.T) {
	for _, floor := range []string{"hard", "moderate", "off"} {
		for _, tier := range []string{"trivial", "simple", "moderate", "hard", "unknown"} {
			for _, kind := range TaskKinds() {
				for _, role := range All() {
					want, effort := role, ""
					if role == Super && floor != "off" {
						switch tier {
						case "trivial":
							want, effort = Trivial, "low"
						case "simple":
							want = Research
							if kind == "implement" {
								want = Worker
							}
						case "moderate":
							if floor == "hard" {
								want = Worker
							}
						}
					}
					got, gotEffort, reason := Demote(role, tier, kind, floor)
					if got != want || gotEffort != effort || (reason != "") != (role != want) {
						t.Errorf("%s/%s/%s/%s = %s/%s/%q, want %s/%s", role, tier, kind, floor, got, gotEffort, reason, want, effort)
					}
				}
			}
		}
	}
	if got := SuperFloor(registry.ProjectConfig{}, support.Preferences{}); got != "hard" {
		t.Fatal(got)
	}
	if got := SuperFloor(registry.ProjectConfig{RolesSuperFloor: "off"}, support.Preferences{RolesSuperFloor: "moderate"}); got != "off" {
		t.Fatal(got)
	}
}
