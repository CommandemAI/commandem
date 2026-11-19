package linkcoverage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func full(id, finished string) Receipt {
	return Receipt{
		ReceiptID: "rc-" + id, RunID: "run-" + id, BaseProject: "Base", BinaryVer: "v1",
		Project: "Base", Kind: "autopilot", FinishedAt: ts(finished),
	}
}

// fixture is the spec section 6 five-row red-control fixture.
func fixture() ([]Receipt, []Run) {
	e := Receipt{Project: "Old", Kind: "autopilot", FinishedAt: ts("2026-01-01T00:00:00Z")}
	a := full("a", "2026-11-13T10:00:00Z")
	a.MissionID = "m-aaaaaaaa"
	b := full("b", "2026-11-13T11:00:00Z")
	b.MissionBasis = "none"
	c := full("c", "2026-11-13T12:00:00Z")
	d := Receipt{RunID: "run-d", Project: "Base", Kind: "runner", FinishedAt: ts("2026-11-13T13:00:00Z")}
	runs := []Run{{RunID: "run-x", Project: "Base", Kind: "runner", Phase: "killed", EndedAt: ts("2026-11-13T14:00:00Z")}}
	return []Receipt{e, a, b, c, d}, runs
}

func TestCoverageRedControl(t *testing.T) {
	rs, runs := fixture()
	rep := Compute(rs, runs)
	if rep.Total != 4 || rep.Linked != 2 || rep.Percent != 50 {
		t.Fatalf("want 2 of 4 (50%%), got %d of %d (%d%%)", rep.Linked, rep.Total, rep.Percent)
	}
	if rep.Mission != 1 || rep.DeclaredNone != 1 {
		t.Fatalf("mission=%d declared_none=%d, want 1 and 1", rep.Mission, rep.DeclaredNone)
	}
	if len(rep.UnlinkedRows) != 2 {
		t.Fatalf("want 2 unlinked rows, got %+v", rep.UnlinkedRows)
	}
	c, d := rep.UnlinkedRows[0], rep.UnlinkedRows[1]
	if c.ReceiptID != "rc-c" || !reflect.DeepEqual(c.Reasons, []string{ReasonNoMissionChoice}) {
		t.Fatalf("row C: %+v", c)
	}
	wantD := []string{ReasonNoReceiptID, ReasonNoMissionChoice, ReasonNoBaseProject, ReasonNoBinaryStamp}
	if d.RunID != "run-d" || !reflect.DeepEqual(d.Reasons, wantD) {
		t.Fatalf("row D: %+v want reasons %v", d, wantD)
	}
	if rep.RunsWithoutReceiptCount != 1 || rep.RunsWithoutReceiptByPhase["killed"] != 1 {
		t.Fatalf("runs without receipt: %+v", rep)
	}
	if rep.AllTime.Total != 5 || rep.AllTime.Mission != 1 || rep.AllTime.Run != 4 {
		t.Fatalf("all time: %+v", rep.AllTime)
	}
}

func TestCoverageGreenControl(t *testing.T) {
	rs, _ := fixture()
	rep := Compute(rs[1:3], nil)
	if rep.Percent != 100 || rep.Linked != 2 || len(rep.UnlinkedRows) != 0 {
		t.Fatalf("green control: %+v", rep)
	}
}

func TestCoverageEpochIsFirstLinkAwareReceipt(t *testing.T) {
	rs, _ := fixture()
	rep := Compute(rs, nil)
	if rep.Epoch == nil || !rep.Epoch.Equal(ts("2026-11-13T10:00:00Z")) {
		t.Fatalf("epoch = %v", rep.Epoch)
	}
	none := Compute(rs[:1], nil)
	if none.Epoch != nil || none.Total != 0 || !strings.Contains(none.Line(), "no link-aware receipts yet") {
		t.Fatalf("no-epoch case: %+v / %s", none, none.Line())
	}
	if none.AllTime.Total != 1 {
		t.Fatalf("all time still counted: %+v", none.AllTime)
	}
}

func TestCoverageNeverCountsDeclaredNoneAsMissionLinked(t *testing.T) {
	rs, _ := fixture()
	rep := Compute(rs[1:3], nil)
	if rep.Mission != 1 || rep.AllTime.Mission != 1 {
		t.Fatalf("declared none inflated Mission: %+v", rep)
	}
	// A basis with no id is not a link.
	rs[2].MissionBasis = "flag"
	rep = Compute(rs[1:3], nil)
	if rep.Linked != 1 || len(rep.UnlinkedRows) != 1 || rep.UnlinkedRows[0].Reasons[0] != ReasonNoMissionChoice {
		t.Fatalf("flag without id must be unlinked: %+v", rep)
	}
}

func TestCoverageOrphanRunIsNotARun(t *testing.T) {
	r := full("o", "2026-11-13T10:00:00Z")
	r.MissionBasis = "none"
	r.RunOrphan = true
	if got := Reasons(r); !reflect.DeepEqual(got, []string{ReasonNoRun}) {
		t.Fatalf("got %v", got)
	}
}

func TestLoadReceiptsToleratesAbsentFieldsAndTornLines(t *testing.T) {
	dir := t.TempDir()
	body := `{"project":"P","kind":"autopilot","finished_at":"2026-01-01T00:00:00Z","run_id":"r1"}` + "\n" +
		`{"torn` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "receipts.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "receipts.jsonl.archive-001"),
		[]byte(`{"project":"Q","finished_at":"2025-12-01T00:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, skipped, err := LoadReceipts(dir)
	if err != nil || len(rs) != 2 || skipped != 1 {
		t.Fatalf("rs=%d skipped=%d err=%v", len(rs), skipped, err)
	}
	if rs[0].Project != "Q" {
		t.Fatalf("archive must read first: %+v", rs)
	}
	if empty, _, err := LoadReceipts(t.TempDir()); err != nil || len(empty) != 0 {
		t.Fatalf("missing files: %v %v", empty, err)
	}
}

func TestAllTimeMissionCountsLegacyMissionRef(t *testing.T) {
	old := Receipt{Project: "P", MissionRef: "P@m-11111111", FinishedAt: ts("2026-01-01T00:00:00Z")}
	rep := Compute([]Receipt{old}, nil)
	if rep.AllTime.Mission != 1 {
		t.Fatalf("legacy mission_ref must count all-time: %+v", rep.AllTime)
	}
}

// The instrument reads these keys through agents.Receipt; if the typed
// receipt drops or renames one, this fails instead of every row reading as
// unlinked.
func TestInstrumentKeysExistOnTheTypedReceipt(t *testing.T) {
	r := agents.Receipt{Project: "p", Kind: "k", RunID: "r", MissionRef: "p@m-1", FinishedAt: time.Now(),
		ReceiptLinks: agents.ReceiptLinks{ReceiptID: "rc", RunOrphan: true, MissionID: "m-1", MissionBasis: "flag", BaseProject: "b", BinaryVersion: "v"}}
	b, _ := json.Marshal(r)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"receipt_id", "run_id", "run_orphan", "mission_id", "mission_ref", "mission_basis", "base_project", "binary_version", "project", "kind", "finished_at"} {
		if _, ok := m[k]; !ok {
			t.Errorf("agents.Receipt does not emit %q", k)
		}
	}
}

// P4: the report counts privacy, start_commit, parent_run_id and worktree, and
// detects stripping: a field present on the receipt but missing on its run
// (an older binary's read-modify-write dropped it from the run record).
func TestReportCountsLinkFieldsAndDetectsStripping(t *testing.T) {
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	full := Receipt{ReceiptID: "rc-1", RunID: "run-1", MissionID: "m-1", BaseProject: "B", BinaryVer: "v1", Project: "B", Kind: "autopilot",
		FinishedAt: now, Privacy: "incognito", StartCommit: "abc", ParentRunID: "run-0", Worktree: "B-claude-1"}
	plain := Receipt{ReceiptID: "rc-2", RunID: "run-2", MissionBasis: "none", BaseProject: "B", BinaryVer: "v1", Project: "B", Kind: "runner",
		FinishedAt: now.Add(time.Minute), Privacy: "standard"}
	runs := []Run{
		// run-1 lost privacy, start_commit and parent_run_id: stripped.
		{RunID: "run-1", Project: "B", Phase: "done", EndedAt: now, Worktree: "B-claude-1"},
		{RunID: "run-2", Project: "B", Phase: "done", EndedAt: now.Add(time.Minute), Privacy: "standard"},
	}
	rep := Compute([]Receipt{full, plain}, runs)
	if rep.PrivacyCounts["incognito"] != 1 || rep.PrivacyCounts["standard"] != 1 {
		t.Errorf("privacy counts: %v", rep.PrivacyCounts)
	}
	if rep.WithStartCommit != 1 || rep.WithParentRun != 1 || rep.OnLane != 1 {
		t.Errorf("field counts: start=%d parent=%d lane=%d", rep.WithStartCommit, rep.WithParentRun, rep.OnLane)
	}
	if rep.StrippedCount != 1 || len(rep.Stripped) != 1 || rep.Stripped[0].RunID != "run-1" {
		t.Fatalf("stripping not detected: %+v", rep.Stripped)
	}
	got := strings.Join(rep.Stripped[0].Fields, ",")
	for _, f := range []string{"privacy", "start_commit", "parent_run_id"} {
		if !strings.Contains(got, f) {
			t.Errorf("stripped fields %q miss %s", got, f)
		}
	}
	if strings.Contains(got, "worktree") {
		t.Errorf("worktree is present on the run, it must not be listed: %q", got)
	}
	if !strings.Contains(rep.Text(), "stripped") {
		t.Errorf("the text report must say stripped: %s", rep.Text())
	}
}
