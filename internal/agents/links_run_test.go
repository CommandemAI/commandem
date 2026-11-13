package agents

import (
	"testing"
	"time"
)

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
	if st.GetRun("r-live").BaseProject != "Ghost" {
		t.Error("a stamped base_project is never overwritten (stamped once)")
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
	if l.MissionID != "m-aaaaaaaa" || l.MissionBasis != "flag" || l.BaseProject != "Ghost" || got[0].StartCommit != "abc123" {
		t.Fatalf("receipt must backfill from its run: %+v", l)
	}
}

// Privacy: stamped once at run creation from the launch's privacy decision;
// a legacy record without the field reads "unknown"; it survives phase updates.
func TestRunPrivacyIsStampedOnceAndLegacyReadsUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "incognito")
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	r := &AgentRun{RunID: "p-inc", Project: "Ghost", Phase: Queued}
	if err := st.PutRun(r); err != nil {
		t.Fatal(err)
	}
	if got, ok := RunPrivacy("p-inc"); !ok || got != "incognito" {
		t.Fatalf("an incognito launch must record incognito, got %q %v", got, ok)
	}
	// Phase updates (and a different launch environment) never rewrite it.
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	cur := st.GetRun("p-inc")
	cur.Phase = Executing
	if err := st.PutRun(cur); err != nil {
		t.Fatal(err)
	}
	cur.Phase = Done
	_ = st.PutRun(cur)
	if got, _ := RunPrivacy("p-inc"); got != "incognito" {
		t.Fatalf("privacy must survive phase updates, got %q", got)
	}
	// A standard launch.
	_ = st.PutRun(&AgentRun{RunID: "p-std", Project: "Ghost", Phase: Queued})
	if got, _ := RunPrivacy("p-std"); got != "standard" {
		t.Fatalf("an ordinary launch records standard, got %q", got)
	}
	// Legacy: a record with no field (written by an older binary), then re-put.
	legacy := &AgentRun{RunID: "p-old", Project: "Ghost", Phase: Done, EndedAt: time.Now()}
	st.mutate(func() error { st.runs["p-old"] = legacy; return nil })
	if got, ok := RunPrivacy("p-old"); !ok || got != "unknown" {
		t.Fatalf("a legacy record must read unknown, got %q %v", got, ok)
	}
	_ = st.PutRun(st.GetRun("p-old"))
	if got, _ := RunPrivacy("p-old"); got != "unknown" {
		t.Fatalf("re-putting a legacy run must not invent a value, got %q", got)
	}
	if got, ok := RunPrivacy("no-such-run"); ok || got != "unknown" {
		t.Fatalf("a missing run is unknown and not found, got %q %v", got, ok)
	}
}

func TestReceiptCarriesTheRunsPrivacy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "strict")
	st, _ := LoadStore()
	_ = st.PutRun(&AgentRun{RunID: "p-rcpt", Project: "Ghost", Phase: Queued})
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	if err := AppendReceipt(Receipt{Project: "Ghost", RunID: "p-rcpt", Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	got, _ := RecentReceipts(1)
	if got[0].Privacy != "strict" {
		t.Fatalf("a receipt must carry its run's privacy, got %q", got[0].Privacy)
	}
}

// P3: "stamped once" must hold when a caller puts a FRESH struct (not the
// loaded pointer): the stamped link fields are merged from the stored record
// under the lock, never dropped and never overwritten.
func TestPutRunFreshStructKeepsTheStampedLinkFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "incognito")
	SetBuildStamp("vstamp", "c0ffee")
	t.Cleanup(func() { SetBuildStamp("", "") })
	st, _ := LoadStore()
	if err := st.PutRun(&AgentRun{RunID: "p3", Project: "Ghost", Phase: Queued, MissionRef: "Ghost@m-12345678",
		RunLinks: RunLinks{MissionBasis: "flag"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PRIVACY_MODE", "") // a later writer's environment differs
	SetBuildStamp("vother", "deadbeef")
	// A fresh struct for the same run id, with a DIFFERENT claim about privacy.
	fresh := &AgentRun{RunID: "p3", Project: "Ghost", Phase: Executing, RunLinks: RunLinks{Privacy: "standard", BinaryVersion: "forged", StartCommit: "w-base"}}
	if err := st.PutRun(fresh); err != nil {
		t.Fatal(err)
	}
	got := st.GetRun("p3")
	if got.Privacy != "incognito" {
		t.Errorf("privacy was rewritten: %q", got.Privacy)
	}
	if got.BinaryVersion != "vstamp" || got.BinaryCommit != "c0ffee" {
		t.Errorf("the creating binary stamp was rewritten: %+v", got.RunLinks)
	}
	if got.MissionID != "m-12345678" || got.MissionBasis != "flag" || got.BaseProject != "Ghost" {
		t.Errorf("link fields were dropped by a fresh struct: %+v", got.RunLinks)
	}
	if got.StartCommit != "w-base" {
		t.Errorf("start_commit is the one link field a later writer may set (worktree base), got %q", got.StartCommit)
	}
	// A fresh struct for a legacy record must not invent a value.
	legacy := &AgentRun{RunID: "p3-old", Project: "Ghost", Phase: Done}
	st.mutate(func() error { st.runs["p3-old"] = legacy; return nil })
	_ = st.PutRun(&AgentRun{RunID: "p3-old", Project: "Ghost", Phase: Done})
	if got := st.GetRun("p3-old").Privacy; got != "" {
		t.Errorf("a legacy run must stay without a value, got %q", got)
	}
}

// P2: a receipt that names a run which cannot be loaded must not take the
// writer's environment as that run's privacy.
func TestReceiptForAnUnloadableRunReadsUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	if err := AppendReceipt(Receipt{Project: "Ghost", RunID: "no-such-run", Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	got, _ := RecentReceipts(1)
	if got[0].Privacy != "unknown" {
		t.Fatalf("an unloadable run's receipt must say unknown, got %q", got[0].Privacy)
	}
	// An orphan (no run id supplied) legitimately carries this launch's decision.
	if err := AppendReceipt(Receipt{Project: "Ghost", Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	got, _ = RecentReceipts(1)
	if got[0].Privacy != "standard" || !got[0].RunOrphan {
		t.Fatalf("an orphan carries the launch decision, got %q orphan=%v", got[0].Privacy, got[0].RunOrphan)
	}
}

func TestRunStampsUnconfinedCaptureOptInOnce(t *testing.T) {
	old := sandboxAvailable
	sandboxAvailable = func() bool { return false }
	defer func() { sandboxAvailable = old }()
	t.Setenv("COMMANDEM_UNCONFINED_CAPTURE", "1")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	r := &AgentRun{}
	stampNewRun(nil, r)
	if !r.UnconfinedCapture {
		t.Fatal("run created under the unconfined opt-in must record it")
	}
	r2 := &AgentRun{}
	t.Setenv("COMMANDEM_UNCONFINED_CAPTURE", "")
	stampNewRun(nil, r2)
	if r2.UnconfinedCapture {
		t.Fatal("no opt-in, no flag")
	}
}
