package projectdashboard

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
)

func fixtureInputs() Inputs {
	return Inputs{Identity: Identity{"target", "/fixture/target"}, Now: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), LaneSource: Source{Status: "available"}, RunSource: Source{Status: "available"}, ReceiptSource: Source{Status: "available"}, MissionSource: Source{Status: "available"}, SnapshotSource: Source{Status: "available"}, NewsSource: Source{Status: "available"}}
}
func TestExactProjectAndReceiptJoin(t *testing.T) {
	in := fixtureInputs()
	in.Lanes.Lanes = []chatlanes.Entry{{Project: text("target"), Agent: text("codex"), Address: text("codex@target"), SessionID: text("session"), State: "busy"}, {Project: text("other"), Agent: text("codex"), Address: text("codex@other"), SessionID: text("session"), State: "busy"}}
	in.Runs = []agents.AgentRun{{RunID: "target-run", Project: "target", Agent: "codex", SessionID: "session", Task: "real task", Model: "observed", Account: "work", Phase: agents.Executing}, {RunID: "other-run", Project: "other", Agent: "codex", SessionID: "session", Task: "private other task", Phase: agents.Executing}}
	in.Receipts = []agents.Receipt{{Project: "other", RunID: "target-run", Task: "wrong project", Reason: "done", FinishedAt: in.Now}, {Project: "target", RunID: "wrong-run", Task: "wrong run", Reason: "done", FinishedAt: in.Now}, {Project: "target", RunID: "target-run", SessionID: "wrong-session", Task: "wrong session", Reason: "done", FinishedAt: in.Now}}
	got := Build(in)
	if len(got.Tracker.Rows) != 1 {
		t.Fatalf("rows: %+v", got.Tracker.Rows)
	}
	row := got.Tracker.Rows[0]
	if row.CurrentTask == nil || *row.CurrentTask != "real task" || row.LastCompleted != nil || row.LiveVerified || row.Actions.Stop.Available {
		t.Fatalf("unsafe join/liveness: %+v", row)
	}
	in.Receipts = append(in.Receipts, agents.Receipt{Project: "target", RunID: "target-run", SessionID: "session", Task: "finished task", Reason: "done", FinishedAt: in.Now})
	if Build(in).Tracker.Rows[0].LastCompleted == nil {
		t.Fatal("exact receipt not joined")
	}
}
func TestDistinctAccountsAndAmbiguousSessionStaySeparate(t *testing.T) {
	in := fixtureInputs()
	in.Lanes.Lanes = []chatlanes.Entry{{Project: text("target"), Agent: text("codex"), SessionID: text("shared"), State: "busy"}}
	in.Runs = []agents.AgentRun{{RunID: "one", Project: "target", Agent: "codex", SessionID: "shared", Account: "one", Phase: agents.Executing}, {RunID: "two", Project: "target", Agent: "codex", SessionID: "shared", Account: "two", Phase: agents.Executing}}
	d := Build(in)
	if len(d.Tracker.Rows) != 3 || d.Tracker.Rows[0].Account != nil {
		t.Fatalf("account inference or lost rows: %+v", d.Tracker)
	}
	if d.AccountSlots.Used != nil || d.AccountSlots.Limit != nil {
		t.Fatal("fabricated capacity")
	}
}
func TestMissingSourceDiffersFromKnownEmptyAndNeverInfersTask(t *testing.T) {
	in := fixtureInputs()
	in.LaneSource = Source{Status: "missing"}
	in.RunSource = Source{Status: "invalid"}
	d := Build(in)
	if d.Tracker.Status != "unavailable" || d.Tracker.Rows == nil {
		t.Fatal("missing is not empty success")
	}
	in.LaneSource = Source{Status: "available"}
	d = Build(in)
	if d.Tracker.Status != "available" || d.Sources["runs"].Status != "invalid" {
		t.Fatal("source states lost")
	}
	in.Lanes.Lanes = []chatlanes.Entry{{Project: text("target"), Agent: text("codex"), State: "busy", Preview: text("this is not an executing task")}}
	row := Build(in).Tracker.Rows[0]
	if row.CurrentTask != nil || row.Model != nil || row.Account != nil || row.LiveVerified {
		t.Fatal("fabricated from stored lane")
	}
}
func TestMissionBudgetsKeepNowAndNextAndExcludeSkippedTasks(t *testing.T) {
	in := fixtureInputs()
	for i := 0; i < 93; i++ {
		in.Missions = append(in.Missions, registry.Mission{Id: "now", Title: "Now", Status: "now", Tasks: []registry.MissionTask{{Done: true}, {State: "skip"}, {}}})
	}
	for i := 0; i < 31; i++ {
		in.Missions = append(in.Missions, registry.Mission{Id: "next", Title: "Next", Status: "next"})
	}
	d := Build(in)
	if len(d.Missions.Rows) != 6 || !d.Missions.HasMore {
		t.Fatal("mission bound")
	}
	if d.Missions.Rows[0].Status != "now" || d.Missions.Rows[3].Status != "next" || d.Missions.Rows[0].Done != 1 || d.Missions.Rows[0].Total != 2 {
		t.Fatalf("next starved or wrong progress: %+v", d.Missions)
	}
}
func TestNewsScopeEligibilityAndSnapshotIdentity(t *testing.T) {
	in := fixtureInputs()
	in.News = []activity.Event{{Project: "other", Title: "other"}, {Project: "target", Title: "maintenance", Significance: activity.SignificanceMaintenance}, {Project: "target", Title: "retained unknown"}}
	in.Snapshot = &project.Project{Name: "target", WorkingDir: "/wrong/path"}
	d := Build(in)
	if len(d.News.Rows) != 1 || d.News.Rows[0].Title != "retained unknown" || d.Health.Project != nil || d.Health.Status != "unavailable" {
		t.Fatal("scope/eligibility")
	}
}
func TestCollectTypedStoredFactsAndCorruptEvidenceAreReadOnly(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	repo := t.TempDir()
	paths := Paths{filepath.Join(root, "snapshot-cache.json"), filepath.Join(root, "chat_processes.json"), filepath.Join(root, "agents.json"), filepath.Join(root, "receipts.jsonl")}
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(repo, "commandem.toml"), "name='target'\n[[mission]]\nid='m-demo'\ntitle='Current work'\nstatus='now'\n")
	write(paths.Runs, `{"schema_version":2,"runs":[{"run_id":"r","project":"target","agent":"codex","phase":"done","task":"Stored work"},{"run_id":"secret","project":"other","task":"other"}]}`)
	write(paths.Receipts, "{\"project\":\"target\",\"run_id\":\"r\",\"task\":\"Stored work\",\"reason\":\"done\",\"finished_at\":\"2026-11-03T00:00:00Z\"}\n")
	write(paths.Snapshot, `{"schema_version":1,"timestamp":"2026-11-03T00:00:00Z","projects":[{"name":"target","working_dir":`+string(mustJSON(repo))+`,"workbench_count":2}]}`)
	cfg := registry.ProjectConfig{Name: "target", WorkingDir: repo}
	d := Collect(context.Background(), cfg, paths, time.Date(2026, 11, 3, 0, 1, 0, 0, time.UTC))
	if len(d.Tracker.Rows) != 1 || d.Tracker.Rows[0].LastCompleted == nil || len(d.Missions.Rows) != 1 || d.Health.Project == nil || d.Health.Status != "stale" {
		t.Fatalf("lost saved facts: %+v", d)
	}
	bad := []byte("{broken")
	if err := os.WriteFile(paths.Runs, bad, 0600); err != nil {
		t.Fatal(err)
	}
	d = Collect(context.Background(), cfg, paths, time.Now())
	if d.Sources["runs"].Status != "invalid" {
		t.Fatal("invalid store presented as empty success")
	}
	after, _ := os.ReadFile(paths.Runs)
	if string(after) != string(bad) {
		t.Fatal("corrupt original changed")
	}
	matches, _ := filepath.Glob(paths.Runs + ".corrupt*")
	if len(matches) != 0 {
		t.Fatal("reader quarantined source")
	}
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestOversizedSummaryCannotExceedReceiverBudget(t *testing.T) {
	in := fixtureInputs()
	large := strings.Repeat("界", 400000)
	in.Runs = []agents.AgentRun{{Project: "target", RunID: large, Task: "small", Phase: agents.Executing}}
	in.News = []activity.Event{{Project: "target", Title: large}}
	in.Snapshot = &project.Project{Name: "target", WorkingDir: "/fixture/target", LastAction: large}
	d := Build(in)
	wire, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) > 1<<20 {
		t.Fatalf("bounded row counts still deliver %d bytes to a 1 MiB native receiver", len(wire))
	}
	if d.Tracker.Status != "unavailable" || len(d.Tracker.Rows) != 0 || d.News.Status != "unavailable" || d.Health.Project != nil {
		t.Fatal("oversized source needs explicit unavailable summary, not silent clipping")
	}
	if !utf8.Valid(wire) {
		t.Fatal("invalid UTF8 output")
	}
}

func TestQueuedTaskIsNotExecutingTask(t *testing.T) {
	in := fixtureInputs()
	in.Runs = []agents.AgentRun{{RunID: "queued", Project: "target", Task: "planned work", Phase: agents.Queued}}
	if Build(in).Tracker.Rows[0].CurrentTask != nil {
		t.Fatal("queued task presented as current executing work")
	}
}
func TestConflictingReceiptMetadataCannotBeAttached(t *testing.T) {
	in := fixtureInputs()
	in.Runs = []agents.AgentRun{{RunID: "r", Project: "target", Agent: "codex", Account: "one", Phase: agents.Done}}
	in.Receipts = []agents.Receipt{{RunID: "r", Project: "target", Agent: "claude", Account: "two", Task: "wrong receipt", Reason: "done", FinishedAt: in.Now}}
	if Build(in).Tracker.Rows[0].LastCompleted != nil {
		t.Fatal("conflicting receipt agent/account joined despite exact run ID")
	}
}

func TestLiveVerifiedOnlyFromAVerifiedAliveWorker(t *testing.T) {
	mk := func(alive func(agents.AgentRun) bool) Dashboard {
		in := Inputs{
			Identity:  Identity{Name: "P"},
			Now:       time.Now(),
			RunSource: Source{Status: "available"},
			Runs: []agents.AgentRun{{RunID: "r1", Project: "P", Phase: agents.Executing, Task: "t", PID: 42},
				{RunID: "r2", Project: "P", Phase: agents.Done, Task: "t", PID: 43}},
			WorkerAlive: alive,
		}
		return Build(in)
	}
	// No probe wired: never live, whatever the stored phase says.
	for _, r := range mk(nil).Tracker.Rows {
		if r.LiveVerified {
			t.Fatalf("no probe must not verify: %+v", r)
		}
	}
	// A probe that says alive verifies the executing run only, never a finished one.
	got := map[string]bool{}
	for _, r := range mk(func(agents.AgentRun) bool { return true }).Tracker.Rows {
		got[r.ID] = r.LiveVerified
	}
	if !got["r1"] || got["r2"] {
		t.Fatalf("live flags: %v", got)
	}
}
