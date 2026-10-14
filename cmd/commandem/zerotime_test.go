package main

// Mission 800 task 1: a project's compliance view once showed
// "last_action_time": "0001-01-01T00:00:00Z" (and the matching
// "git.last_commit_time") in `commandem status --json`, which the app
// rendered as "739897d ago" -- the Go zero time crossing the wire as if it
// were a real, very old timestamp. encoding/json's `,omitempty` never
// fires for a plain time.Time field (see package wiretime for why), so a
// tag alone could not fix it.
//
// This test walks a representative fixture of every JSON surface the
// sweep touched and fails if the literal zero-time string ever appears.
// It is deliberately narrow about what it asserts clean: a few fields
// (named below, each with its own "NOTE: deliberately NOT given a
// MarshalJSON" comment at the source) were found to be anonymously
// EMBEDDED in a wrapper type elsewhere (project.Project in
// projectWithBucket/privateDemoProject, agents.AgentRun in
// execsurface.Run, swarm.Outcome in ReportWorker, recipehub.PluginVersion
// in PendingPlugin, tokens.Report in tokenCLIReport) -- giving the
// EMBEDDED type its own MarshalJSON gets PROMOTED to the wrapper, which
// silently drops the wrapper's OWN fields from the JSON (confirmed by a
// real test failure, TestSwarmShowJSONDerivesStatus, before it was
// caught). Those got fixed at the actual non-embedded OUTPUT TYPE instead
// (runJSON, tokenCLIReport) or, where the field could never legitimately
// go zero in today's codebase (Project.LastActionTime), via a plain
// *time.Time field instead of a method. This test exercises the real
// output seams, not every internal struct in isolation.
import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/project"
)

// zeroSentinel is the literal Go zero-time wire string this sweep exists to
// eliminate from every surface below.
const zeroSentinel = "0001-01-01"

func assertNoZeroSentinel(t *testing.T, label string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s: marshal: %v", label, err)
	}
	if strings.Contains(string(b), zeroSentinel) {
		t.Errorf("%s: zero-time sentinel leaked into JSON:\n%s", label, string(b))
	}
}

// TestZeroTimeNeverCrossesTheWire walks the surfaces named in Mission 800
// task 1 with a fixture that leaves every applicable timestamp at its Go
// zero value (new project, never-run agent task, fresh pairing, ...) and
// asserts none of them render "0001-01-01".
func TestZeroTimeNeverCrossesTheWire(t *testing.T) {
	// status/stream snapshot: a brand-new project with git/claude/agent/gh
	// state but no recorded activity yet -- exactly the shape that produced
	// the original bug report (last_action_time + git.last_commit_time).
	proj := project.Project{
		Name:       "NewProject",
		WorkingDir: "/tmp/new-project",
		Git:        &project.GitStatus{Branch: "main"},     // LastCommitTime, FetchedAt unset
		Claude:     &project.ClaudeStatus{SessionCount: 0}, // LastActivity, WaitingSince, LastTurnAt unset
		Agent:      &project.AgentStatus{Phase: "planned"}, // UpdatedAt unset
		GH:         &project.GHStatus{OpenPRs: 0},          // FetchedAt unset
		// LastActionTime is a *time.Time (nil here) -- never set for a
		// project with no git commit and no finished agent run.
	}
	assertNoZeroSentinel(t, "project.Project (status/stream snapshot)", proj)

	// inbox: an approval or plan item queued the instant it's created can
	// have Created unset on a defensive/degraded read path.
	item := inboxItem{Kind: "plan", Project: "NewProject", Title: "do the thing"}
	assertNoZeroSentinel(t, "inboxItem (commandem inbox --json)", item)

	// queue/agent runs started_at: a freshly queued run has no StartedAt/
	// EndedAt yet. This is the actual `commandem queue --json` /
	// menubar-Agents-window wire shape (runJSON), not bare agents.AgentRun
	// (see runJSON's doc comment for why the fix lives here).
	run := &agents.AgentRun{RunID: "r-fresh", Project: "NewProject", Phase: agents.Queued}
	assertNoZeroSentinel(t, "runJSON (commandem queue --json)", runJSON{AgentRun: run, Live: "planning"})
	assertNoZeroSentinel(t, "runJSON (commandem queue --run --json)", runJSON{AgentRun: run})

	// web /api/*: the web_chat session-turn shape, before any turn has run.
	msg := webChatMessage{Role: "user", Text: "hello"}
	assertNoZeroSentinel(t, "webChatMessage (web /api/chat)", msg)

	// web /api/*: a run just dispatched, not yet started (StartedAt empty
	// string via rfc3339OrEmpty -- the pre-existing, independently-safe
	// pattern this field already used; included here as a regression
	// guard, not a new fix).
	webRun := runToWebJSON(run, "", "")
	assertNoZeroSentinel(t, "webRunJSON (web /api/queue)", webRun)

	// `commandem replay`: an event whose timestamp couldn't be recovered.
	rev := replayEvent{ID: "e1", Source: "agents", Kind: "phase", Actor: "commandem"}
	assertNoZeroSentinel(t, "replayEvent (commandem replay --json)", rev)

	// `commandem time --json`: a project with commits clustered but no
	// single "last commit" resolved on a degraded read.
	pt := projectTime{Project: "NewProject"}
	assertNoZeroSentinel(t, "projectTime (commandem time --json)", pt)

	// `commandem cost --json`: no --period given, so Since is unset.
	cr := costReport{Projects: []costRow{}, Providers: []providerRunAccounting{}}
	assertNoZeroSentinel(t, "costReport (commandem cost --json)", cr)

	// pairing: a just-paired device that hasn't made a request yet. Created
	// is always stamped at pairing time (never the fixed field here; only
	// LastSeen can legitimately be unset), so it's set to a real time to
	// isolate the one field this sweep actually touched.
	dev := Device{Name: "phone", TokenHash: "abc", Created: time.Now().UTC()}
	assertNoZeroSentinel(t, "Device (commandem pair --list --json)", dev)
}

// TestZeroTimeAgentRunEmbeddingHazardIsAvoided pins the mechanism: giving
// agents.AgentRun its own MarshalJSON (the naive fix) would have been
// PROMOTED to any type that embeds *agents.AgentRun anonymously, silently
// dropping that wrapper's own fields. runJSON embeds *agents.AgentRun
// specifically to add Live -- this proves Live survives alongside the
// omitted-when-zero timestamps, i.e. the fix landed at the right layer.
func TestZeroTimeAgentRunEmbeddingHazardIsAvoided(t *testing.T) {
	run := &agents.AgentRun{RunID: "r1", Project: "P", Phase: agents.Executing}
	b, err := json.Marshal(runJSON{AgentRun: run, Live: "running tests"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["live"] != "running tests" {
		t.Errorf("Live dropped by embedding promotion: %s", b)
	}
	if decoded["run_id"] != "r1" {
		t.Errorf("run_id dropped: %s", b)
	}
	for _, key := range []string{"enqueued_at", "started_at", "ended_at"} {
		if _, present := decoded[key]; present {
			t.Errorf("%s should be omitted for a zero timestamp, got %v in %s", key, decoded[key], b)
		}
	}
}

// TestZeroTimeStartedAtOmittedOnce pins the queue --run single-item path
// (agentq.go's queueShowRun), which the menubar's CommandemAgentRuns.one()
// decodes for approval-race reconciliation.
func TestZeroTimeStartedAtOmittedOnce(t *testing.T) {
	now := time.Now().UTC()
	run := &agents.AgentRun{RunID: "r2", Project: "P", Phase: agents.Done, EndedAt: now}
	b, err := json.Marshal(runJSON{AgentRun: run})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), zeroSentinel) {
		t.Errorf("zero-time sentinel in single-run JSON: %s", b)
	}
	if !strings.Contains(string(b), `"ended_at"`) {
		t.Errorf("a REAL ended_at must still be present: %s", b)
	}
}
