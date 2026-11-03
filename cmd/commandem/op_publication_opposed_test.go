package main

// Future source-only opposed cases. Not in the frozen two-method sample.
// Depends on exact reviewed op_inflight_publication_test.go helpers already
// materialized privately; no new production callbacks or hooks are assumed.
import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/orchestrate"
)

func opPublicationTwoLaneFixture(t *testing.T) *operation.Operation {
	t.Helper()
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	t.Setenv("COMMANDEM_MAX_FANOUT", "2")
	fake, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, fake)
	}
	op := operation.New("Synthetic two-lane publication", "2026-W45", time.Now())
	op.Caps.Fanout, op.Caps.MaxTurns = 2, 1
	stage := operation.Stage{Index: 0, Status: operation.StagePending}
	for i, project := range []string{"publicationleft", "publicationright"} {
		mission := []string{"m-0000000a", "m-0000000b"}[i]
		root := opGateFixtureProject(t, project, mission, "Synthetic parallel publication", "")
		gate := opGateFixtureContract(t, root, project, mission, "outcome.json", "test -f outcome.txt")
		stage.Lanes = append(stage.Lanes, operation.Lane{
			ID: fmt.Sprintf("s0-l%d", i), Project: project, MissionRef: project + "@" + mission,
			Task: "Synthetic parallel publication", Agent: "claude", Model: "sonnet", Account: "default",
			State: operation.LanePlanned, GateContract: &gate,
		})
	}
	op.Stages = []operation.Stage{stage}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal(err)
	}
	code, _ := execVerbStdout(t, "op", "start", op.ID, "--yes", "--json")
	if code != 0 {
		t.Fatalf("INVALID_TWO_LANE_AUTHORIZATION: code=%d", code)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("INVALID_TWO_LANE_AUTHORIZATION: provider entered")
	}
	stored, err := operation.Open().Load(op.ID)
	if err != nil || len(stored.Stages) != 1 || len(stored.Stages[0].Lanes) != 2 {
		t.Fatal("INVALID_TWO_LANE_STORED_FIXTURE")
	}
	if err := opCheckGateBindings(stored, 0, time.Now()); err != nil {
		t.Fatalf("INVALID_GATE: %v", err)
	}
	if _, err := opCheckExperimentIntents(stored, 0); err != nil {
		t.Fatalf("INVALID_STUDY: %v", err)
	}
	if err := opCheckRouteBindings(stored, 0); err != nil {
		t.Fatalf("INVALID_ROUTE: %v", err)
	}
	return stored
}

// One whole-store read while BOTH distinct fake provider children are held is
// the observation barrier. It does not claim multi-process transaction stress;
// it rejects a lost first-lane update at that precisely delivered boundary.
func TestOpPublicationTwoAdmittedLanesRemainVisible(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private Unix-IPC fixture; Windows runtime unverified")
	}
	op := opPublicationTwoLaneFixture(t)
	base := "/tmp"
	if runtime.GOOS == "darwin" {
		base = "/private/var/tmp"
	}
	ipc, err := os.MkdirTemp(base, "cm-op-two-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(ipc) })
	socket := filepath.Join(ipc, "gate.sock")
	if len(socket) > 100 {
		t.Fatal("INVALID_TWO_LANE_IPC_PATH")
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	nonce := filepath.Base(ipc)
	fake := filepath.Join(ipc, "fake-claude")
	script := "#!/bin/sh\nexec " + quote(executable) + " -test.run='^TestOpPublicationFakeChild$' -- " + quote("--op-publication-socket="+socket) + " " + quote("--op-publication-nonce="+nonce) + " \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	type result struct {
		lanes []operation.Lane
		rows  []orchestrate.SubResult
		err   error
	}
	done := make(chan result, 1)
	go func() { lanes, rows, err := opDispatchStage(ctx, op, 0); done <- result{lanes, rows, err} }()
	joined := false
	var connections []*net.UnixConn
	release := func() {
		for _, c := range connections {
			_, _ = c.Write([]byte{'g'})
			_ = c.Close()
		}
		connections = nil
	}
	t.Cleanup(func() {
		release()
		cancel()
		if !joined {
			select {
			case <-done:
				joined = true
			case <-time.After(10 * time.Second):
				t.Error("INVALID_TWO_LANE_JOIN_AFTER_CANCELLATION")
			}
		}
	})
	_ = listener.SetDeadline(time.Now().Add(15 * time.Second))
	pids := map[int]bool{}
	for i := 0; i < 2; i++ {
		c, err := listener.AcceptUnix()
		if err != nil {
			t.Fatalf("INVALID_TWO_PROVIDER_PREREQUISITE: child%d absent: %v", i, err)
		}
		connections = append(connections, c)
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		var e struct {
			Phase string `json:"phase"`
			Nonce string `json:"nonce"`
			PID   int    `json:"pid"`
		}
		if err := json.NewDecoder(c).Decode(&e); err != nil || e.Phase != "entered" || e.Nonce != nonce || e.PID <= 0 || pids[e.PID] {
			t.Fatal("INVALID_TWO_PROVIDER_HANDSHAKE")
		}
		pids[e.PID] = true
	}
	select {
	case <-done:
		joined = true
		t.Fatal("INVALID_TWO_LANE_BATCH_RETURNED_BEFORE_RELEASE")
	default:
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	runs := store.ListRuns()
	if len(runs) != 2 {
		t.Fatal("INVALID_TWO_LANE_QUEUE_COUNT")
	}
	runByProject := map[string]string{}
	for _, r := range runs {
		if r.Phase != agents.Executing || r.RunID == "" || runByProject[r.Project] != "" {
			t.Fatal("INVALID_TWO_LANE_ADMISSION")
		}
		runByProject[r.Project] = r.RunID
	}
	if runByProject["publicationleft"] == "" || runByProject["publicationright"] == "" || runByProject["publicationleft"] == runByProject["publicationright"] {
		t.Fatal("INVALID_TWO_PROJECT_RUN_IDENTITIES")
	}
	saved, err := operation.Open().Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	stage := saved.Stages[0]
	visible := opPublicationSavedStageBijection(stage, op.Stages[0].Lanes, runByProject)
	if !visible || operation.DeriveStageStatus(&stage) != operation.StageRunning || operation.Derive(saved, time.Now()) != operation.StatusRunning {
		t.Error("TWO_ADMITTED_LANES_NOT_BOTH_PUBLISHED: exact two queue RunIDs absent from one saved-operation read while both providers blocked")
	}
	t.Log("PREREQUISITES: two distinct owned provider PIDs blocked; two exact projects with distinct executing RunIDs; one whole-operation read")
	release()
	select {
	case r := <-done:
		joined = true
		if r.err != nil || len(r.rows) != 2 || len(r.lanes) != 2 {
			t.Fatal("INVALID_TWO_LANE_TERMINAL_BATCH")
		}
		for _, row := range r.rows {
			if row.Reason != "sentinel" || row.Err != "" || row.RunID == "" {
				t.Fatal("INVALID_TWO_LANE_NATURAL_RESULT")
			}
		}
	case <-ctx.Done():
		t.Fatal("INVALID_TWO_LANE_NATURAL_JOIN")
	}
}

// Same exact predicate is used by the observed-store oracle and the pure
// opposed calibration. Original lane IDs, projects and admitted RunIDs must
// form a complete one-to-one mapping; duplicate-left cannot cover right.
func opPublicationSavedStageBijection(stage operation.Stage, want []operation.Lane, runByProject map[string]string) bool {
	if len(want) == 0 || stage.DispatchedAt == nil || len(stage.Lanes) != len(want) || len(runByProject) != len(want) {
		return false
	}
	byID := make(map[string]operation.Lane, len(want))
	projects := map[string]bool{}
	runs := map[string]bool{}
	for _, lane := range want {
		runID := runByProject[lane.Project]
		if lane.ID == "" || lane.Project == "" || runID == "" || byID[lane.ID].ID != "" || projects[lane.Project] || runs[runID] {
			return false
		}
		byID[lane.ID] = lane
		projects[lane.Project] = true
		runs[runID] = true
	}
	seenIDs := map[string]bool{}
	seenProjects := map[string]bool{}
	seenRuns := map[string]bool{}
	for _, lane := range stage.Lanes {
		expected, ok := byID[lane.ID]
		if !ok || lane.Project != expected.Project || lane.State != operation.LaneDispatched || lane.RunID != runByProject[expected.Project] || seenIDs[lane.ID] || seenProjects[lane.Project] || seenRuns[lane.RunID] {
			return false
		}
		seenIDs[lane.ID] = true
		seenProjects[lane.Project] = true
		seenRuns[lane.RunID] = true
	}
	return len(seenIDs) == len(byID) && len(seenProjects) == len(projects) && len(seenRuns) == len(runs)
}

// Pure fixture calibration, not a claimed runtime product RED. A complete
// healthy snapshot and the exact duplicate-left opposition share the same
// predicate as the real blocked-provider observation above.
func TestOpPublicationSavedBijectionCalibration(t *testing.T) {
	now := time.Now()
	want := []operation.Lane{
		{ID: "s0-l0", Project: "publicationleft"},
		{ID: "s0-l1", Project: "publicationright"},
	}
	runs := map[string]string{"publicationleft": "synthetic-left-run", "publicationright": "synthetic-right-run"}
	complete := operation.Stage{DispatchedAt: &now, Lanes: []operation.Lane{
		{ID: "s0-l0", Project: "publicationleft", State: operation.LaneDispatched, RunID: runs["publicationleft"]},
		{ID: "s0-l1", Project: "publicationright", State: operation.LaneDispatched, RunID: runs["publicationright"]},
	}}
	if !opPublicationSavedStageBijection(complete, want, runs) {
		t.Fatal("INVALID_BIJECTION_CALIBRATION: complete healthy snapshot refused")
	}
	duplicateLeft := complete
	duplicateLeft.Lanes = []operation.Lane{complete.Lanes[0], complete.Lanes[0]}
	if opPublicationSavedStageBijection(duplicateLeft, want, runs) {
		t.Fatal("INVALID_BIJECTION_CALIBRATION: duplicate left accepted with right missing")
	}
}

// Replace only the known private operation record by an empty directory.
// This causes EISDIR independently of uid/permission rules, leaving private
// AgentRun/settings/limit parents alone. The real stage API receives the
// already-authorized in-memory object, so its scheduler's earlier Load cannot
// accidentally satisfy this oracle by refusing before lane admission.
func TestOpPublicationWriteFailurePreventsProviderEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private directory-as-file fixture; Windows runtime unverified")
	}
	op := opPublicationFixture(t)
	if err := opCheckGateBindings(op, 0, time.Now()); err != nil {
		t.Fatalf("INVALID_FAILURE_GATE: %v", err)
	}
	if _, err := opCheckExperimentIntents(op, 0); err != nil {
		t.Fatalf("INVALID_FAILURE_STUDY: %v", err)
	}
	if err := opCheckRouteBindings(op, 0); err != nil {
		t.Fatalf("INVALID_FAILURE_ROUTE: %v", err)
	}
	support := os.Getenv("COMMANDEM_HOME")
	if support == "" || filepath.Clean(operation.DefaultDir()) != filepath.Join(support, "operations") {
		t.Fatal("INVALID_PRIVATE_OPERATION_ROOT")
	}
	if filepath.Dir(agents.StorePath()) != support {
		t.Fatal("INVALID_PRIVATE_AGENT_ROOT")
	}
	// A real write to the shared private support parent, not chmod assumptions.
	probe, err := os.CreateTemp(support, ".publication-writable-")
	if err != nil {
		t.Fatal("INVALID_PRIVATE_AGENT_LIMIT_PARENT_NOT_WRITABLE")
	}
	probeName := probe.Name()
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(probeName); err != nil {
		t.Fatal(err)
	}
	if _, err := agents.LoadStore(); err != nil {
		t.Fatal("INVALID_AGENT_STORE_LOAD")
	}
	record := filepath.Join(operation.DefaultDir(), op.ID+".json")
	original, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(record, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(record); err != nil {
			t.Errorf("INVALID_PRIVATE_RECORD_RESTORE: %v", err)
			return
		}
		if err := os.WriteFile(record, original, 0600); err != nil {
			t.Errorf("INVALID_PRIVATE_RECORD_RESTORE: %v", err)
		}
	})
	info, err := os.Stat(record)
	if err != nil || !info.IsDir() {
		t.Fatal("INVALID_DIRECTORY_TREATMENT")
	}
	if _, err := os.ReadFile(record); err == nil {
		t.Fatal("INVALID_DIRECTORY_READ_ORACLE")
	}
	if err := operation.Open().Update(op.ID, func(*operation.Operation) error { return nil }); err == nil {
		t.Fatal("INVALID_REAL_STORE_REFUSAL_ORACLE")
	}
	// Other runtime stores stay writable; no source-wide chmod/parent rename.
	afterProbe, err := os.CreateTemp(support, ".publication-still-writable-")
	if err != nil {
		t.Fatal("INVALID_UNRELATED_PRIVATE_STORE_PARENT")
	}
	afterName := afterProbe.Name()
	_ = afterProbe.Close()
	if err := os.Remove(afterName); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "provider-entered")
	fake := filepath.Join(t.TempDir(), "fake-publication-provider")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	script := "#!/bin/sh\nprintf entered > " + quote(marker) + "\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"AUTOPILOT_DONE\",\"session_id\":\"synthetic-publication-error\",\"total_cost_usd\":0}'\n"
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lanes, results, dispatchErr := opDispatchStage(ctx, op, 0)
	if ctx.Err() != nil {
		t.Fatal("INVALID_WRITE_FAILURE_STAGE_TIMEOUT")
	}
	entered := false
	if _, err := os.Stat(marker); err == nil {
		entered = true
	} else if !os.IsNotExist(err) {
		t.Fatal("INVALID_PROVIDER_MARKER_READ")
	}
	failureText := ""
	if dispatchErr != nil {
		failureText = dispatchErr.Error()
	}
	for _, r := range results {
		if r.Reason == "error" && r.Err != "" {
			failureText += " " + r.Err
		}
	}
	if entered {
		t.Error("PUBLICATION_FAILURE_LAUNCHED_PROVIDER: own record deterministically unreadable before real stage dispatch")
	}
	if strings.TrimSpace(failureText) == "" {
		t.Error("PUBLICATION_FAILURE_NOT_RETURNED_AS_ERROR: neither stage error nor lane error outcome")
	}
	if !entered && !strings.Contains(failureText, filepath.Base(record)) {
		t.Error("PUBLICATION_FAILURE_ERROR_NOT_SELF_DESCRIBING: missing owned operation record identity")
	}
	t.Logf("PREREQUISITES: private record directory/read+Update refusal delivered; support parent writable; dispatched_lane_count=%d result_count=%d provider_entered=%t", len(lanes), len(results), entered)
}
