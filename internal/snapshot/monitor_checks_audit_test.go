package snapshot

import (
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"testing"
)

func TestAuditTopLevelChecksContributeMonitorState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := monitor.SaveState(monitor.MonitorState{Projects: map[string]monitor.ProjectState{"fixture": {CurrentStatus: monitor.StatusDown}}}); err != nil {
		t.Fatal(err)
	}
	projects := []project.Project{{Name: "fixture"}}
	mergeMonitorState(projects, []registry.ProjectConfig{{Name: "fixture", Checks: []registry.CheckSpec{{Name: "fixture", URL: "http://127.0.0.1:1"}}}})
	if projects[0].Monitor == nil || projects[0].Monitor.Status != "down" {
		t.Error("configured top-level checks lost persisted monitor failure")
	}
}
