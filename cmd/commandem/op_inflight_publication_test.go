package main

// Source-only proposal: current APIs, private registry/operations/git fixtures,
// existing COMMANDEM_CLAUDE_BIN seam. No owner operation or real provider.
import (
	"bytes"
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
	"github.com/spf13/cobra"
)

func opPublicationFixture(t *testing.T) *operation.Operation {
	t.Helper()
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	root := opGateFixtureProject(t, "publication", "m-0000000a", "Synthetic publication control", "")
	gate := opGateFixtureContract(t, root, "publication", "m-0000000a", "outcome.json", "test -f outcome.txt")
	fake, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, fake)
	}
	op := operation.New("Synthetic in-flight publication", "2026-W45", time.Now())
	op.Caps.Fanout, op.Caps.MaxTurns = 1, 1
	op.Stages = []operation.Stage{{Index: 0, Status: operation.StagePending, Lanes: []operation.Lane{{
		ID: "s0-l0", Project: "publication", MissionRef: "publication@m-0000000a",
		Task: "Synthetic publication control", Agent: "claude", Model: "sonnet", Account: "default",
		State: operation.LanePlanned, GateContract: &gate,
	}}}}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal(err)
	}
	// Authorization only: no --execute, no provider, private source only.
	code, out := execVerbStdout(t, "op", "start", op.ID, "--yes", "--json")
	if code != 0 {
		t.Fatalf("INVALID_AUTHORIZATION_FIXTURE: code=%d output=%s", code, out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("INVALID_AUTHORIZATION_FIXTURE: provider invoked")
	}
	stored, err := operation.Open().Load(op.ID)
	if err != nil || stored.Status != operation.StatusScheduled || len(stored.Stages) != 1 || len(stored.Stages[0].Lanes) != 1 {
		t.Fatalf("INVALID_STORED_FIXTURE: err=%v", err)
	}
	return stored
}

// Invoked only as the existing fake-provider executable's owned test subprocess.
// It emits no prompt/argv/body; the socket handshake is content-free.
func TestOpPublicationFakeChild(t *testing.T) {
	socket, nonce := "", ""
	for _, arg := range os.Args {
		if strings.HasPrefix(arg, "--op-publication-socket=") {
			socket = strings.TrimPrefix(arg, "--op-publication-socket=")
		}
		if strings.HasPrefix(arg, "--op-publication-nonce=") {
			nonce = strings.TrimPrefix(arg, "--op-publication-nonce=")
		}
	}
	if socket == "" && nonce == "" {
		t.Skip("owned fake-provider helper only")
	}
	if socket == "" || nonce == "" {
		os.Exit(97)
	}
	conn, err := net.DialTimeout("unix", socket, 10*time.Second)
	if err != nil {
		os.Exit(97)
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	if json.NewEncoder(conn).Encode(map[string]any{"phase": "entered", "nonce": nonce, "pid": os.Getpid()}) != nil {
		os.Exit(97)
	}
	var token [1]byte
	n, err := conn.Read(token[:])
	if err != nil || n != 1 || token[0] != 'g' {
		os.Exit(97)
	}
	_ = conn.Close()
	fmt.Fprintln(os.Stdout, `{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"synthetic-publication-session","total_cost_usd":0}`)
	os.Exit(0)
}

func TestOpInFlightPublicationBeforeProviderReturns(t *testing.T) {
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
	// Semantic RED on current source: publication is after batch return.
	if stage.DispatchedAt == nil || stage.Lanes[0].State != operation.LaneDispatched || stage.Lanes[0].RunID != rows[0].RunID || operation.DeriveStageStatus(&stage) != operation.StageRunning || operation.Derive(stored, time.Now()) != operation.StatusRunning {
		t.Error("IN_FLIGHT_OPERATION_NOT_PUBLISHED: actual owned provider entered, queue run executing, but saved operation lacks exact running lane/run binding")
	}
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

func TestOpPublicationSavedResultOracle(t *testing.T) {
	op := opPublicationFixture(t)
	before, err := operation.Open().Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Stages[0].DispatchedAt != nil || before.Stages[0].Lanes[0].RunID != "" || operation.DeriveStageStatus(&before.Stages[0]) != operation.StagePending || operation.Derive(before, time.Now()) != operation.StatusScheduled {
		t.Fatal("INVALID_HEALTHY_BASELINE: operation reports execution before dispatch")
	}
	lane := before.Stages[0].Lanes[0]
	if err := opApplyDispatchResults(op.ID, 0, []operation.Lane{lane}, []orchestrate.SubResult{{Reason: "sentinel", RunID: "synthetic-completed-run"}}); err != nil {
		t.Fatal(err)
	}
	after, err := operation.Open().Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stages[0].DispatchedAt == nil || after.Stages[0].Lanes[0].RunID != "synthetic-completed-run" || operation.DeriveStageStatus(&after.Stages[0]) != operation.StageRunning || operation.Derive(after, time.Now()) != operation.StatusRunning {
		t.Fatal("INVALID_ORACLE: explicit saved dispatch was not recognized")
	}
	runs, err := agents.LoadStore()
	if err != nil || len(runs.ListRuns()) != 0 {
		t.Fatal("INVALID_HEALTHY_CONTROL: pure store calibration spawned a run")
	}
}
