package agents

import "testing"

func TestPutRunStampsBaseOnceAndSkipsTerminal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(RunIDEnv, "parent-run-9")
	SetBuildStamp("vtest", "c0ffee")
	t.Cleanup(func() { SetBuildStamp("", "") })
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	live := &AgentRun{RunID: "r-live", Project: "Ghost", Task: "t", Phase: Queued, MissionRef: "Ghost@m-12345678"}
	if err := st.PutRun(live); err != nil {
		t.Fatal(err)
	}
	got := st.GetRun("r-live")
	if got.BaseProject != "Ghost" || got.BaseBasis != "unregistered" || got.MissionID != "m-12345678" {
		t.Errorf("base/mission not stamped: %+v", got.RunLinks)
	}
	if got.BinaryVersion != "vtest" || got.BinaryCommit != "c0ffee" || got.ParentRunID != "parent-run-9" {
		t.Errorf("binary/parent not stamped: %+v", got.RunLinks)
	}
	got.BaseProject = "Changed"
	_ = st.PutRun(got)
	if st.GetRun("r-live").BaseProject != "Changed" {
		t.Error("an already-stamped run must not be re-resolved")
	}
	dead := &AgentRun{RunID: "r-dead", Project: "Ghost", Phase: Killed}
	_ = st.PutRun(dead)
	if st.GetRun("r-dead").BaseProject != "" {
		t.Error("a terminal run must skip the git-backed base resolution")
	}
	self := &AgentRun{RunID: "r-self", Project: "Ghost", Phase: Queued}
	t.Setenv(RunIDEnv, "r-self")
	_ = st.PutRun(self)
	if st.GetRun("r-self").ParentRunID != "" {
		t.Error("a run is never its own parent")
	}
}

func TestAppendReceiptBackfillsLinksFromRun(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st, _ := LoadStore()
	run := &AgentRun{RunID: "r-bf", Project: "Ghost", Phase: Queued, MissionRef: "Ghost@m-aaaaaaaa", RunLinks: RunLinks{MissionBasis: "flag", StartCommit: "abc123"}}
	if err := st.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := AppendReceipt(Receipt{Project: "Ghost", Reason: "done", RunID: "r-bf"}); err != nil {
		t.Fatal(err)
	}
	got, _ := RecentReceipts(1)
	l := got[0].ReceiptLinks
	if l.MissionID != "m-aaaaaaaa" || l.MissionBasis != "flag" || l.BaseProject != "Ghost" || l.StartCommit != "abc123" {
		t.Fatalf("receipt must backfill from its run: %+v", l)
	}
}
