package sandbox

import (
	"strings"
	"testing"
)

func TestSpawnSelectionRequiresConfinementOrExplicitGatedYOLO(t *testing.T) {
	baseline := SpawnOptions{
		Mode: "Full", Profile: "workspace", WritableRoots: []string{"/approved/root"},
		ApprovalGate: "ACP", ConfinementAvailable: true, Watched: true,
	}
	tests := []struct {
		name    string
		change  func(*SpawnOptions)
		profile string
	}{
		{"retains sandbox by default", func(*SpawnOptions) {}, "workspace"},
		{"opt-in without YOLO retains sandbox", func(o *SpawnOptions) { o.AllowUnconfinedYOLO = true }, "workspace"},
		{"YOLO without opt-in retains sandbox", func(o *SpawnOptions) { o.YOLO = true }, "workspace"},
		{"both opt-ins select NONE", func(o *SpawnOptions) { o.YOLO, o.AllowUnconfinedYOLO = true, true }, NoSandbox},
		{"sandbox unavailable", func(o *SpawnOptions) { o.ConfinementAvailable = false }, ""},
		{"no profile", func(o *SpawnOptions) { o.Profile = NoSandbox }, ""},
		{"unattended YOLO refused", func(o *SpawnOptions) {
			o.YOLO, o.AllowUnconfinedYOLO, o.Watched = true, true, false
		}, ""},
		{"agent run YOLO refused", func(o *SpawnOptions) {
			o.YOLO, o.AllowUnconfinedYOLO, o.AgentRun = true, true, true
		}, ""},
		{"Plan YOLO refused", func(o *SpawnOptions) {
			o.YOLO, o.AllowUnconfinedYOLO, o.Mode = true, true, "plan"
		}, ""},
		{"ungated YOLO refused", func(o *SpawnOptions) {
			o.YOLO, o.AllowUnconfinedYOLO, o.ApprovalGate = true, true, "none"
		}, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			options := baseline
			test.change(&options)
			actual, err := options.Select()
			if test.profile == "" {
				if err == nil {
					t.Fatalf("unsafe launch selected: %+v", actual)
				}
				return
			}
			if err != nil || actual.Profile != test.profile {
				t.Fatalf("profile = %q, error = %v, want %q", actual.Profile, err, test.profile)
			}
			hasRoot := strings.Contains(actual.Notice(), "/approved/root")
			if hasRoot != (test.profile != NoSandbox) || !strings.Contains(actual.Notice(), "ACP") {
				t.Fatalf("incorrect launch disclosure: %s", actual.Notice())
			}
		})
	}
}
