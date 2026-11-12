package debrief

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestDebriefNamesTheRealPostureAndFlagsUnverifiedEnforcement(t *testing.T) {
	for _, tc := range []struct {
		engine     string
		wantRender string
	}{
		{"codex", "agent_sandbox"},
		{"goose", "unverified"},
		{"antigravity", "unverified"},
	} {
		run := baseRun()
		run.Agent = tc.engine
		p := agents.PostureFor(tc.engine, false, "")
		run.Posture = &p
		d := Build(Inputs{Now: now, Run: run, Receipt: baseReceipt(), Git: fakeGit{}})
		if d.Posture == nil || d.Posture.Engine != tc.engine {
			t.Fatalf("%s: posture missing from debrief: %+v", tc.engine, d.Posture)
		}
		out := Render(d)
		line := ""
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "Ran under:") {
				line = l
			}
		}
		if !strings.Contains(line, tc.wantRender) {
			t.Errorf("%s: Ran under line %q lacks %q", tc.engine, line, tc.wantRender)
		}
	}
	// No posture recorded (an older run): no invented line.
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt(), Git: fakeGit{}})
	if d.Posture != nil || strings.Contains(Render(d), "Ran under:") {
		t.Error("a run with no recorded posture must not show one")
	}
}
