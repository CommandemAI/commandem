package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/debrief"
)

// The new_task argv (without the task text a person adds) must parse through
// the real command tree with --mission bound and the project as a positional,
// even though a flag precedes "--".
func TestDebriefNewTaskArgvParsesThroughRealCommand(t *testing.T) {
	d := debrief.Build(debrief.Inputs{Now: debriefNow(), Run: debriefRun("Demo@m-aaaaaaaa"), MissionsFound: true, MissionProject: "Demo",
		Missions: debriefMissions()})
	var argv []string
	for _, n := range d.Next {
		if n.ID == "new_task" {
			argv = append(n.Argv, "write a tighter task")
		}
	}
	if len(argv) < 4 {
		t.Fatalf("argv %v", argv)
	}
	root := newRootCmd()
	cmd, rest, err := root.Find(argv[1:])
	if err != nil || cmd.Name() != "enqueue" {
		t.Fatalf("find: %v %v", cmd, err)
	}
	if err := cmd.ParseFlags(rest); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got, _ := cmd.Flags().GetString("mission"); got != "Demo@m-aaaaaaaa" {
		t.Fatalf("mission flag = %q", got)
	}
	pos := cmd.Flags().Args()
	if len(pos) != 2 || pos[0] != "Demo" || pos[1] != "write a tighter task" {
		t.Fatalf("positionals %v", pos)
	}
}
