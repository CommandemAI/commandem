package main

// Verify operation readers report consistent persisted lifecycle state.
// Old publication/completion tests remain byte-unchanged. The completed case
// invokes their exact healthy fake-gated fixture, then reads its private state.
import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/spf13/cobra"
)

func TestOpReaderSurfacesAfterCompletedOutcomeGatedRun(t *testing.T) {
	// Reuse exact completed fixture including all original raw Store.Load,
	// identity, integration, persisted-cache, status and nonmutation checks.
	TestOpCompletionCachesPersistAfterOutcomeGatedRun(t)
	if t.Failed() {
		t.Fatal("READER_FIXTURE_PREREQUISITE_FAILED: original completion checks did not pass")
	}
	records, err := operation.Open().List()
	if err != nil || len(records) != 1 || records[0].Status != operation.StatusFinished ||
		len(records[0].Stages) != 1 || len(records[0].Stages[0].Lanes) != 1 {
		t.Fatal("INVALID_READER_COMPLETED_STORE")
	}
	lane := records[0].Stages[0].Lanes[0]
	if lane.Project != "cachecomplete" || lane.MissionRef != "cachecomplete@m-0000000a" ||
		lane.RunID == "" || lane.State != operation.LaneIntegrated {
		t.Fatal("INVALID_READER_COMPLETED_BINDING")
	}
	opReaderRequireSurfaces(t, records[0].ID, operation.StatusFinished, operation.StageDone,
		"cachecomplete", "m-0000000a", lane.RunID, true)
}

func opReaderRequireSurfaces(t *testing.T, id string, want operation.Status, wantStage operation.StageStatus,
	project, missionID, runID string, completed bool) {
	t.Helper()
	saved, err := operation.Open().Load(id)
	if err != nil || saved.ID != id || len(saved.Stages) != 1 || len(saved.Stages[0].Lanes) != 1 ||
		saved.Stages[0].Lanes[0].RunID != runID {
		t.Fatal("INVALID_READER_EXACT_SAVED_BINDING")
	}
	if saved.Status != want || saved.Stages[0].Status != wantStage ||
		operation.Derive(saved, time.Now()) != want || len(operation.ReadyStages(saved)) != 0 {
		t.Errorf("READER_RAW_CACHE_OR_DERIVATION: status=%s stage=%s want=%s/%s",
			saved.Status, saved.Stages[0].Status, want, wantStage)
	}
	path := filepath.Join(operation.DefaultDir(), id+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("INVALID_READER_RAW_BYTES")
	}

	for _, verb := range []string{"show", "report"} {
		code, raw := execVerbStdout(t, "op", verb, id, "--json")
		if code != 0 {
			t.Fatalf("INVALID_READER_JSON: verb=%s code=%d", verb, code)
		}
		var envelope map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &envelope) != nil {
			t.Fatal("INVALID_READER_JSON_SHAPE")
		}
		key := "operation"
		if verb == "report" {
			key = "report"
		}
		var value operation.Operation
		if json.Unmarshal(envelope[key], &value) != nil || value.ID != id ||
			len(value.Stages) != 1 || len(value.Stages[0].Lanes) != 1 || value.Stages[0].Lanes[0].RunID != runID {
			t.Fatal("INVALID_READER_JSON_IDENTITY")
		}
		if value.Status != want || value.Stages[0].Status != wantStage {
			t.Errorf("READER_JSON_STATUS: verb=%s got=%s/%s want=%s/%s", verb,
				value.Status, value.Stages[0].Status, want, wantStage)
		}
		code, text := execVerbStdout(t, "op", verb, id)
		if code != 0 {
			t.Fatalf("INVALID_READER_TEXT: verb=%s code=%d", verb, code)
		}
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if len(lines) == 0 || !strings.Contains(lines[0], "("+string(want)+";") ||
			!strings.Contains(text, "Stage 0 ("+string(wantStage)+"):") {
			t.Errorf("READER_TEXT_STATUS: verb=%s expected exact header/stage %s/%s", verb, want, wantStage)
		}
	}
	code, raw := execVerbStdout(t, "op", "status", id, "--json")
	if code != 0 {
		t.Fatal("INVALID_READER_STATUS_JSON")
	}
	var status struct {
		Status struct {
			ID     string                  `json:"id"`
			Status operation.Status        `json:"status"`
			Stages []operation.StageStatus `json:"stages"`
			Ready  []int                   `json:"ready_stages"`
		} `json:"status"`
	}
	if json.Unmarshal([]byte(raw), &status) != nil || status.Status.ID != id || len(status.Status.Stages) != 1 {
		t.Fatal("INVALID_READER_STATUS_SHAPE")
	}
	if status.Status.Status != want || status.Status.Stages[0] != wantStage || len(status.Status.Ready) != 0 {
		t.Error("READER_STATUS_JSON_STALE_OR_READY")
	}
	code, text := execVerbStdout(t, "op", "status", id)
	if code != 0 {
		t.Fatal("INVALID_READER_STATUS_TEXT")
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) == 0 || lines[0] != id+": "+string(want) ||
		!strings.Contains(text, "stage 0: "+string(wantStage)) {
		t.Error("READER_STATUS_TEXT_STALE_OR_READY")
	}
	code, raw = execVerbStdout(t, "op", "ls", "--json")
	if code != 0 {
		t.Fatal("INVALID_READER_LIST_JSON")
	}
	var list struct {
		Operations []struct {
			ID         string           `json:"id"`
			Status     operation.Status `json:"status"`
			StagesDone int              `json:"stages_done"`
		} `json:"operations"`
	}
	if json.Unmarshal([]byte(raw), &list) != nil {
		t.Fatal("INVALID_READER_LIST_SHAPE")
	}
	matched := 0
	for _, row := range list.Operations {
		if row.ID != id {
			continue
		}
		matched++
		if row.Status != want || (completed && row.StagesDone != 1) || (!completed && row.StagesDone != 0) {
			t.Error("READER_LIST_JSON_STALE")
		}
	}
	if matched != 1 {
		t.Fatal("INVALID_READER_LIST_IDENTITY")
	}
	code, text = execVerbStdout(t, "op", "ls")
	if code != 0 {
		t.Fatal("INVALID_READER_LIST_TEXT")
	}
	matched = 0
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, id+"\t") {
			continue
		}
		matched++
		columns := strings.Split(line, "\t")
		if len(columns) < 4 || columns[3] != string(want) {
			t.Error("READER_LIST_TEXT_STALE")
		}
	}
	if matched != 1 {
		t.Fatal("INVALID_READER_LIST_TEXT_IDENTITY")
	}

	// Actual Go board verb, not a hand-built projection or a fake Swift view.
	code, raw = execVerbStdout(t, "roadmap", "--board", "--json")
	if code != 0 {
		t.Fatal("INVALID_READER_BOARD_COMMAND")
	}
	var board struct {
		Missions []missionCardStep `json:"missions"`
	}
	if json.Unmarshal([]byte(raw), &board) != nil {
		t.Fatal("INVALID_READER_BOARD_SHAPE")
	}
	matched = 0
	for _, card := range board.Missions {
		if card.Project != project || card.ID != missionID {
			continue
		}
		matched++
		if card.Step == nil || card.Step.RunRef != runID {
			t.Error("READER_BOARD_MISSING_EXACT_RUN_EVIDENCE")
			continue
		}
		if completed {
			// A real lane whose check failed on the base and passed on the
			// branch reads verified from the gate, with no approval on record
			// and so no approved mark (owner decision 2026-11-13: "Verified =
			// fails on base, passes on work; approval optional").
			if card.Step.StepIndex < missionstep.Index(missionstep.StepVerify) ||
				card.Step.Trust != missionstep.TrustVerified || card.Step.CheckApproved ||
				card.Step.TrustState != "verified" || card.Step.Source != missionstep.SourceGate ||
				card.Step.GateResult == nil || card.Step.GateResult.Status != "passed" {
				t.Error("READER_BOARD_COMPLETION_EVIDENCE_STALE")
			}
		} else if card.Step.Step != missionstep.StepBuild {
			t.Error("READER_BOARD_INFLIGHT_EVIDENCE_NOT_BUILD")
		}
	}
	if matched != 1 {
		t.Fatal("INVALID_READER_BOARD_IDENTITY")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Error("READER_QUERIES_MUTATED_SAVED_OPERATION")
	}
}

func TestOpReaderSurfacesWhileProviderIsBlocked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private Unix-IPC fixture; no Windows runtime claim")
	}
	op := opPublicationFixture(t)
	base := "/tmp"
	if runtime.GOOS == "darwin" {
		base = "/private/var/tmp"
	}
	ipc, err := os.MkdirTemp(base, "cm-op-publication-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(ipc) })
	socket := filepath.Join(ipc, "gate.sock")
	if len(socket) > 100 {
		t.Fatal("INVALID_IPC_FIXTURE: Unix socket path exceeds100 bytes")
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatalf("INVALID_IPC_FIXTURE: %v", err)
	}
	defer listener.Close()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	fake := filepath.Join(ipc, "fake-claude")
	nonce := filepath.Base(ipc)
	script := "#!/bin/sh\nexec " + quote(executable) + " -test.run='^TestOpPublicationFakeChild$' -- " + quote("--op-publication-socket="+socket) + " " + quote("--op-publication-nonce="+nonce) + " \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := &cobra.Command{Use: "synthetic-op-execute"}
	cmd.Flags().Bool("json", true, "fixture output")
	var output, diagnostics bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&diagnostics)
	done := make(chan int, 1)
	go func() {
		done <- opDispatchExecuteWithSignalContext(cmd, op, nil,
			func(context.Context, ...os.Signal) (context.Context, context.CancelFunc) { return ctx, func() {} })
	}()
	joined := false
	var conn *net.UnixConn
	release := func() {
		if conn != nil {
			_, _ = conn.Write([]byte{'g'})
			_ = conn.Close()
			conn = nil
		}
	}
	t.Cleanup(func() {
		release()
		cancel()
		if !joined {
			select {
			case <-done:
				joined = true
			case <-time.After(10 * time.Second):
				t.Error("INVALID_FIXTURE: scheduler did not join after owned cancellation")
			}
		}
	})
	_ = listener.SetDeadline(time.Now().Add(15 * time.Second))
	conn, err = listener.AcceptUnix()
	if err != nil {
		t.Fatalf("INVALID_PROVIDER_PREREQUISITE: no owned fake-provider entry: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	var event struct {
		Phase string `json:"phase"`
		Nonce string `json:"nonce"`
		PID   int    `json:"pid"`
	}
	if err := json.NewDecoder(conn).Decode(&event); err != nil || event.Phase != "entered" || event.Nonce != nonce || event.PID <= 0 {
		t.Fatalf("INVALID_PROVIDER_PREREQUISITE: wrong content-free handshake: %v", err)
	}
	select {
	case code := <-done:
		joined = true
		t.Fatalf("INVALID_FIXTURE: scheduler returned%d before fake release", code)
	default:
	}
	runs, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	rows := runs.ListRuns()
	if len(rows) != 1 || rows[0].Project != "publication" || rows[0].Phase != agents.Executing || rows[0].RunID == "" {
		t.Fatal("INVALID_QUEUE_PREREQUISITE: exact owned executing run absent while fake is blocked")
	}
	stored, err := operation.Open().Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	stage := stored.Stages[0]
	// Assert read surfaces while the owned provider is blocked.
	if stage.DispatchedAt == nil || stage.Lanes[0].State != operation.LaneDispatched || stage.Lanes[0].RunID != rows[0].RunID || operation.DeriveStageStatus(&stage) != operation.StageRunning || operation.Derive(stored, time.Now()) != operation.StatusRunning {
		t.Error("IN_FLIGHT_OPERATION_NOT_PUBLISHED: actual owned provider entered, queue run executing, but saved operation lacks exact running lane/run binding")
	}
	opReaderRequireSurfaces(t, op.ID, operation.StatusRunning, operation.StageRunning,
		"publication", "m-0000000a", rows[0].RunID, false)
	t.Log("PREREQUISITES: content-free owned fake entered and blocked; one executing queue run; saved operation read completed")
	release()
	select {
	case code := <-done:
		joined = true
		if code != 0 {
			t.Fatalf("INVALID_TERMINAL_FIXTURE: scheduler code%d after graceful fake release", code)
		}
	case <-ctx.Done():
		t.Fatal("INVALID_FIXTURE: scheduler failed bounded natural completion")
	}
}
