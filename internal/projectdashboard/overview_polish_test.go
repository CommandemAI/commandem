package projectdashboard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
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

// --- independent review blockers ---

func TestPreambleStrippingRequiresTheGeneratedShape(t *testing.T) {
	for _, keep := range []string{
		"Setup CI for the repo\nGoal: green builds",
		"Rules of the road for the parser\nTASK: not a preamble",
		"environment (lowercase) notes\nTASK: x",
		"Environment: prose\nGOAL: x",
	} {
		if got := displayTaskPreview(keep); got != keep {
			t.Fatalf("a real title lost its first line: %q -> %q", keep, got)
		}
	}
	if got := displayTaskPreview("ENVIRONMENT (read first): r\n\nTASK: real"); got != "TASK: real" {
		t.Fatalf("generated shape must still strip: %q", got)
	}
	if got := displayTaskPreview("RULES: r\n\nGOAL: real"); got != "GOAL: real" {
		t.Fatalf("RULES header: %q", got)
	}
}

func TestRedactionCoversTheWholeTaskNotOnlyItsFirst4KiB(t *testing.T) {
	key := "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAsecretsecretsecret\n-----END RSA PRIVATE KEY-----"
	long := "ENVIRONMENT: r\n\nTASK: " + strings.Repeat("x ", 3000) + key
	if got := displayTaskPreview(long); strings.Contains(got, "BEGIN") || strings.Contains(got, "secretsecret") {
		t.Fatalf("key past the old bound leaked: %q", got)
	}
	unterminated := "TASK: " + strings.Repeat("x ", 2200) + "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAsecretsecretsecretsecret"
	got := displayTaskPreview(unterminated)
	if strings.Contains(got, "secretsecret") {
		t.Fatalf("unterminated key bytes leaked: %q", got)
	}
	short := "TASK: -----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAsecretsecretsecretsecret"
	if got := displayTaskPreview(short); strings.Contains(got, "secretsecret") {
		t.Fatalf("short unterminated key leaked: %q", got)
	}
}

func TestNeedsYouIncludesBlockedAndKilledRunsLikeTheInbox(t *testing.T) {
	in := needsInputs()
	recent := in.Now.Add(-time.Hour)
	in.Runs = []agents.AgentRun{
		{RunID: "blocked1", Project: "target", Task: "impossible goal", Phase: agents.Done, EndedAt: recent},
		{RunID: "k1", Project: "target", Task: "stopped one", Phase: agents.Killed, EndedAt: recent},
		{RunID: "k2", Project: "target", Task: "stopped two", Phase: agents.Killed, EndedAt: recent.Add(time.Minute)},
		{RunID: "kold", Project: "target", Task: "ancient kill", Phase: agents.Killed, EndedAt: in.Now.Add(-96 * time.Hour)},
		{RunID: "kother", Project: "other", Task: "x", Phase: agents.Killed, EndedAt: recent},
	}
	in.Receipts = []agents.Receipt{{Project: "target", RunID: "blocked1", Reason: "blocked", BlockedNote: "needs a decision", FinishedAt: recent}}
	d := Build(in)
	if d.NeedsYou.Status != "available" || len(d.NeedsYou.Rows) != 2 {
		t.Fatalf("want one blocked row and ONE collapsed killed row: %+v", d.NeedsYou)
	}
	kinds := map[string]NeedsItem{}
	for _, r := range d.NeedsYou.Rows {
		kinds[r.Kind] = r
	}
	if kinds["blocked"].Ref != "blocked1" || !strings.Contains(kinds["blocked"].Detail, "needs a decision") {
		t.Fatalf("blocked: %+v", kinds["blocked"])
	}
	k := kinds["killed"]
	if k.Ref != "k2" || !strings.Contains(k.Title+k.Detail, "2") {
		t.Fatalf("kills must collapse to one row naming the count and the newest run: %+v", k)
	}
}

func TestNeedsYouUnreadableReceiptsAreNotAClear(t *testing.T) {
	in := needsInputs()
	in.ReceiptSource = Source{Status: "invalid", Reason: "bad"}
	if d := Build(in); d.NeedsYou.Status != "unavailable" || !strings.Contains(d.NeedsYou.Reason, "receipts") {
		t.Fatalf("%+v", d.NeedsYou)
	}
	in.ReceiptSource = Source{Status: "missing"}
	if d := Build(in); d.NeedsYou.Status != "available" {
		t.Fatalf("no receipts file at all is a healthy empty: %+v", d.NeedsYou)
	}
}

func TestNeedsYouShowsACrashedRunAsFailed(t *testing.T) {
	in := needsInputs()
	in.Runs = []agents.AgentRun{
		{RunID: "dead", Project: "target", Task: "was running", Phase: agents.Executing, PID: 111, ProcStarted: "t0"},
		{RunID: "alive", Project: "target", Task: "still running", Phase: agents.Executing, PID: 222, ProcStarted: "t1"},
		{RunID: "reused", Project: "target", Task: "pid reused", Phase: agents.Planning, PID: 333, ProcStarted: "old"},
	}
	in.WorkerGone = func(r agents.AgentRun) bool {
		return agents.RunWorkerGone(r, func(pid int) bool { return pid != 111 }, func(pid int) string {
			if pid == 333 {
				return "new"
			}
			return map[int]string{222: "t1"}[pid]
		})
	}
	d := Build(in)
	got := map[string]bool{}
	for _, r := range d.NeedsYou.Rows {
		got[r.Ref] = true
		if !strings.Contains(r.Detail, "failed") {
			t.Fatalf("a gone worker reads as failed: %+v", r)
		}
	}
	if !got["dead"] || !got["reused"] || got["alive"] || len(d.NeedsYou.Rows) != 2 {
		t.Fatalf("rows=%+v", d.NeedsYou.Rows)
	}
}

func TestNeedsYouPartialApprovalsNeverReadAsClear(t *testing.T) {
	in := needsInputs()
	in.ApprovalSource = Source{Status: "partial", Reason: "2 approval files could not be read"}
	d := Build(in)
	if d.NeedsYou.Status != "partial" || !strings.Contains(d.NeedsYou.Reason, "not an all-clear") || strings.Contains(strings.ToLower(d.NeedsYou.Reason), "nothing is waiting") {
		t.Fatalf("%+v", d.NeedsYou)
	}
	in.Approvals = []contract.ApprovalEntry{{ID: "a", Project: "target", Tool: "Bash"}}
	d = Build(in)
	if d.NeedsYou.Status != "partial" || len(d.NeedsYou.Rows) != 1 {
		t.Fatalf("items found are still shown while partial: %+v", d.NeedsYou)
	}
}

func TestCollectWiresApprovalStatsAndWorkerLivenessReadOnly(t *testing.T) {
	root := t.TempDir()
	paths := Paths{filepath.Join(root, "snapshot-cache.json"), filepath.Join(root, "chat_processes.json"), filepath.Join(root, "agents.json"), filepath.Join(root, "receipts.jsonl")}
	runs := `{"schema_version":2,"runs":[{"run_id":"crashed","project":"target","task":"was running","phase":"executing","pid":2147483646,"proc_started":"x"}]}`
	if err := os.WriteFile(paths.Runs, []byte(runs), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "approvals"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "approvals", "bad.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{Name: "target", WorkingDir: root}
	d := Collect(context.Background(), cfg, paths, time.Now())
	if d.NeedsYou.Status != "partial" || len(d.NeedsYou.Rows) != 1 || d.NeedsYou.Rows[0].Ref != "crashed" {
		t.Fatalf("%+v", d.NeedsYou)
	}
	if _, err := os.Stat(filepath.Join(root, "approvals", "bad.json")); err != nil {
		t.Fatal("the read must not touch the approvals dir")
	}
	after, _ := os.ReadFile(paths.Runs)
	if string(after) != runs {
		t.Fatal("the read must not rewrite agents.json")
	}
}

// --- second review: real shape, cost bounds, deadlines ---

func realGeneratedTask() string {
	pre := "ENVIRONMENT (read first): you are an unattended Commandem autopilot run in an isolated git worktree, inside the codex workspace-write sandbox. You have NO network.\n"
	for i := 0; i < 14; i++ {
		pre += "- Rule " + strings.Repeat("x", 120) + "\n"
	}
	pre += "\nVERIFY (the harness runs this):\ngo build ./... && go test ./internal/cache/\n\n"
	return pre + `TASK (Mission 586 task 1, "Inventory the writers of the managed guidance block"): list every writer and its marker handling. ` + strings.Repeat("Detail. ", 50)
}

func TestRealParenthesizedTaskShapeIsStripped(t *testing.T) {
	in := realGeneratedTask()
	if len(in) < 2400 || len(in) > 3200 {
		t.Fatalf("fixture should be the real ~2.7 KB shape, got %d", len(in))
	}
	got := displayTaskPreview(in)
	if !strings.HasPrefix(got, `TASK (Mission 586 task 1, "Inventory the writers`) {
		t.Fatalf("the canonical TASK (...) shape stayed raw: %.120q", got)
	}
}

func TestRedactionCostIsBoundedAndTheWindowGuaranteeHolds(t *testing.T) {
	huge := "ENVIRONMENT: r\n\nTASK: " + strings.Repeat("lorem ipsum ", 700000) // ~8.4 MB
	start := time.Now()
	got := displayTaskPreview(huge)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("an 8 MiB task cost %v; the work must be bounded by the window", d)
	}
	if !strings.HasPrefix(got, "TASK: lorem") || !strings.Contains(got, "[preview;") {
		t.Fatalf("preview shape: %.80q", got)
	}
	pad := strings.Repeat("y", 60<<10)
	crossing := "TASK: " + pad + "-----BEGIN RSA PRIVATE KEY-----\nAAAAsecretsecretsecretAAAA\n" + strings.Repeat("z", 20<<10) + "\n-----END RSA PRIVATE KEY-----"
	if out := redactTask(crossing); strings.Contains(out, "secretsecret") || strings.Contains(out, "-----BEGIN") {
		t.Fatalf("a BEGIN whose END is outside the window must be cut at its header")
	}
	whole := "x -----BEGIN RSA PRIVATE KEY-----\nAAAAsecretsecretsecretAAAA\n-----END RSA PRIVATE KEY----- y"
	if out := redactTask(whole); strings.Contains(out, "secretsecret") {
		t.Fatalf("complete block must be masked: %q", out)
	}
	many := strings.Repeat("-----BEGIN X-----\n", 20000) + "-----END X-----"
	start = time.Now()
	_ = redactTask(many)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("BEGIN/END check must be linear, took %v", d)
	}
}

func TestNeedsYouIsPartialWhenWorkersCouldNotBeChecked(t *testing.T) {
	in := needsInputs()
	in.WorkerUnverified = func() int { return 2 }
	d := Build(in)
	if d.NeedsYou.Status != "partial" || !strings.Contains(d.NeedsYou.Reason, "not an all-clear") || !strings.Contains(d.NeedsYou.Reason, "2 running run(s)") {
		t.Fatalf("%+v", d.NeedsYou)
	}
}
