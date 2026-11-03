package projectdashboard

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contract"
)

func TestTaskPreviewSkipsEnvironmentPreambleGenerally(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"colon", "ENVIRONMENT (read first): sandbox rules.\n- no network\n\nVERIFY:\ngo test\n\nTASK: raise coverage of internal/cache", "TASK: raise coverage of internal/cache"},
		{"numbered", "ENVIRONMENT (read first). You are an unattended agent.\n\nVERIFY:\nx\n\nTASK WIN-1: Mission m-1, make store compile", "TASK WIN-1: Mission m-1, make store compile"},
		{"goal", "ENVIRONMENT: rules\n\nGOAL: ship the thing", "GOAL: ship the thing"},
		{"no marker falls back", "ENVIRONMENT (read first): rules only, no task line", "ENVIRONMENT (read first): rules only, no task line"},
		{"ordinary task untouched", "Fix the flaky test in internal/x", "Fix the flaky test in internal/x"},
		{"task word mid-prose is not a marker", "ENVIRONMENT: rules. The TASK: inline is not at a line start", "ENVIRONMENT: rules. The TASK: inline is not at a line start"},
	}
	for _, c := range cases {
		if got := displayTaskPreview(c.in); got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestTaskPreviewAfterPreambleIsBoundedAndRedacted(t *testing.T) {
	long := "ENVIRONMENT: rules\n\nTASK: " + strings.Repeat("x", 600)
	got := displayTaskPreview(long)
	if !strings.HasPrefix(got, "TASK: xxx") || !strings.Contains(got, "[preview; ") || len(got) > TaskPreviewByteLimit+64 {
		t.Fatalf("not bounded: %q", got)
	}
	secret := "ENVIRONMENT: rules\n\nTASK: use key sk-ant-api03-" + strings.Repeat("A", 40) + " now"
	if strings.Contains(displayTaskPreview(secret), "AAAAAAAAAA") {
		t.Fatal("secret survived into the title")
	}
}

func needsInputs() Inputs {
	in := fixtureInputs()
	in.ApprovalSource = Source{Status: "available"}
	return in
}

func TestNeedsYouClearIsAvailableAndEmpty(t *testing.T) {
	d := Build(needsInputs())
	if d.NeedsYou.Status != "available" || len(d.NeedsYou.Rows) != 0 || !strings.Contains(strings.ToLower(d.NeedsYou.Reason), "nothing") {
		t.Fatalf("a clear inbox must read as clear: %+v", d.NeedsYou)
	}
}

func TestNeedsYouNamesItsFailureInsteadOfClear(t *testing.T) {
	in := needsInputs()
	in.RunSource = Source{Status: "invalid", Reason: "bad"}
	d := Build(in)
	if d.NeedsYou.Status != "unavailable" || !strings.Contains(d.NeedsYou.Reason, "runs") {
		t.Fatalf("an unreadable run store must not read as clear: %+v", d.NeedsYou)
	}
	in = needsInputs()
	in.ApprovalSource = Source{Status: "invalid", Reason: "bad"}
	if d := Build(in); d.NeedsYou.Status != "unavailable" || !strings.Contains(d.NeedsYou.Reason, "approvals") {
		t.Fatalf("unreadable approvals must not read as clear: %+v", d.NeedsYou)
	}
}

func TestNeedsYouSurfacesExactProjectItemsOnly(t *testing.T) {
	in := needsInputs()
	recent := in.Now.Add(-time.Hour)
	old := in.Now.Add(-72 * time.Hour)
	in.Runs = []agents.AgentRun{
		{RunID: "plan1", Project: "target", Task: "plan task", Phase: agents.AwaitingApproval},
		{RunID: "plan-other", Project: "other", Task: "other", Phase: agents.AwaitingApproval},
		{RunID: "failed-new", Project: "target", Task: "boom", Phase: agents.Failed, Err: "exit 1", EndedAt: recent},
		{RunID: "failed-old", Project: "target", Task: "ancient", Phase: agents.Failed, EndedAt: old},
		{RunID: "done-plain", Project: "target", Task: "fine", Phase: agents.Done, EndedAt: recent},
		{RunID: "done-branch", Project: "target", Task: "merge me", Phase: agents.Done, WorktreeBranch: "agent/x", EndedAt: recent},
	}
	in.Approvals = []contract.ApprovalEntry{{ID: "ap1", Project: "target", Tool: "Bash", Preview: "rm -rf build"}, {ID: "ap2", Project: "other", Tool: "Bash"}}
	d := Build(in)
	if d.NeedsYou.Status != "available" {
		t.Fatalf("%+v", d.NeedsYou)
	}
	got := map[string]bool{}
	for _, r := range d.NeedsYou.Rows {
		got[r.Ref] = true
	}
	if len(d.NeedsYou.Rows) != 3 || d.NeedsYou.HasMore == false && len(got) != 3 {
		t.Fatalf("rows=%+v", d.NeedsYou.Rows)
	}
	for _, want := range []string{"ap1", "plan1", "failed-new"} {
		if !got[want] {
			t.Fatalf("missing %s in %+v", want, d.NeedsYou.Rows)
		}
	}
	if !d.NeedsYou.HasMore {
		t.Fatal("done-branch exceeds the 3-row summary; has_more must say so")
	}
	if strings.Contains(strings.ToLower(d.NeedsYou.Reason), "nothing") {
		t.Fatalf("non-empty must not say nothing: %q", d.NeedsYou.Reason)
	}
}
