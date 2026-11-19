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

func TestDemotionPolicy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		prefs      support.Preferences
		wantMode   string
		wantSecond int
	}{
		{"unset defaults to auto/8", support.Preferences{}, "auto", 8},
		{"ask preserved", support.Preferences{RolesDemotionMode: "ask"}, "ask", 8},
		{"never preserved", support.Preferences{RolesDemotionMode: "never"}, "never", 8},
		{"unknown hand-edited value falls back to auto", support.Preferences{RolesDemotionMode: "sometimes"}, "auto", 8},
		{"explicit seconds kept within range", support.Preferences{RolesDemotionCountdownSeconds: 15}, "auto", 15},
		{"hand-edited seconds below range clamp to 3", support.Preferences{RolesDemotionCountdownSeconds: 1}, "auto", 3},
		{"hand-edited seconds above range clamp to 30", support.Preferences{RolesDemotionCountdownSeconds: 999}, "auto", 30},
		{"negative seconds fall back to the default, not clamp to 3", support.Preferences{RolesDemotionCountdownSeconds: -5}, "auto", 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode, seconds := DemotionPolicy(tc.prefs)
			if mode != tc.wantMode || seconds != tc.wantSecond {
				t.Fatalf("DemotionPolicy(%+v) = %q, %d; want %q, %d", tc.prefs, mode, seconds, tc.wantMode, tc.wantSecond)
			}
		})
	}
}
