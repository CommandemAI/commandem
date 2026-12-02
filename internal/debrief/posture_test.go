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

func TestDebriefDisclosesAntigravityWorkerWriteAndNetworkScope(t *testing.T) {
	run := baseRun()
	run.Agent = "antigravity"
	run.Posture = &agents.EnginePosture{Engine: run.Agent, ModeUsed: "acceptEdits", Enforcement: "kernel_sandbox"}
	out := Render(Build(Inputs{Now: now, Run: run, Receipt: baseReceipt(), Git: fakeGit{}}))
	for _, want := range []string{"filesystem writes", "network egress is unconstrained"} {
		if !strings.Contains(out, want) {
			t.Errorf("debrief does not disclose %q:\n%s", want, out)
		}
	}
	// Historical records keep the uncertainty they recorded.
	run.Posture.Enforcement = "unknown"
	if out := Render(Build(Inputs{Now: now, Run: run, Receipt: baseReceipt(), Git: fakeGit{}})); !strings.Contains(out, "unverified") {
		t.Errorf("historical posture lost its uncertainty:\n%s", out)
	}
}

// Audit blocker 3: nested repositories a run created are not captured; Debrief
// says so instead of letting the work vanish silently.
func TestDebriefListsNestedRepositoriesNotCaptured(t *testing.T) {
	run := baseRun()
	run.NotCaptured = []string{"pkg", "scaffold"}
	d := Build(Inputs{Now: now, Run: run, Receipt: baseReceipt(), Git: fakeGit{}})
	if len(d.NotCaptured) != 2 {
		t.Fatalf("debrief lost the not-captured list: %+v", d.NotCaptured)
	}
	out := Render(d)
	if !strings.Contains(out, "Not captured: pkg, scaffold") && !strings.Contains(out, "not captured: nested repositor") {
		t.Fatalf("the rendered debrief must name what was not captured:\n%s", out)
	}
	if strings.Contains(Render(Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt(), Git: fakeGit{}})), "Not captured") {
		t.Error("a run with nothing skipped must not show the line")
	}
}

func TestDebriefRendersReviewCaveats(t *testing.T) {
	d := Build(Inputs{Now: now, Run: func() *agents.AgentRun {
		r := baseRun()
		r.ReviewCaveats = []string{"a.txt", "b.txt"}
		return r
	}(), Receipt: baseReceipt(), Git: fakeGit{}})
	out := Render(d)
	if !strings.Contains(out, "a.txt, b.txt") || !strings.Contains(out, "not the files on disk") {
		t.Fatalf("the debrief must carry the review caveat:\n%s", out)
	}
}

// Owner decision 2026-11-13 (log only): an unattended run that sent personal
// data shows one quiet line naming the kinds, never a value, and nothing at
// all when there was none.
func TestDebriefShowsPersonalDataSentAsOneQuietLine(t *testing.T) {
	rc := baseReceipt()
	rc.PersonalDataSent = []string{"email_address", "payment_card"}
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Git: fakeGit{}})
	if len(d.PersonalDataSent) != 2 {
		t.Fatalf("debrief lost the labelled kinds: %+v", d.PersonalDataSent)
	}
	out := Render(d)
	if strings.Count(out, "Personal data sent: email_address, payment_card (logged on a privacy receipt, not blocked)") != 1 {
		t.Fatalf("the rendered debrief must say what was sent, once:\n%s", out)
	}
	if strings.Contains(Render(Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt(), Git: fakeGit{}})), "Personal data") {
		t.Error("a run that sent none must not show the line")
	}
}

// The receipt is not the only place the label lives: a run whose receipt
// lacks it (written by another process) or that has no receipt still shows the
// line from the durable label record, once, with no duplicate kinds.
func TestDebriefShowsPersonalDataSentWithoutAReceiptLabel(t *testing.T) {
	want := "Personal data sent: email_address, payment_card (logged on a privacy receipt, not blocked)"
	for name, rc := range map[string]*agents.Receipt{"receipt without the label": baseReceipt(), "no receipt": nil} {
		d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Git: fakeGit{}, PersonalDataSent: []string{"payment_card", "email_address"}})
		if strings.Count(Render(d), want) != 1 {
			t.Fatalf("%s: the debrief must say what was sent, once:\n%s", name, Render(d))
		}
	}
	rc := baseReceipt()
	rc.PersonalDataSent = []string{"email_address"}
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Git: fakeGit{}, PersonalDataSent: []string{"payment_card", "email_address"}})
	if strings.Count(Render(d), want) != 1 {
		t.Fatalf("receipt and record must merge without duplicates:\n%s", Render(d))
	}
}
