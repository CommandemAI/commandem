package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

const backlogFixtureStderrCanary = "RPC_BACKLOG_PRIVATE_STDERR_CANARY_NOT_FOR_OPERATOR"

const backlogFixtureFieldCanary = "RPC_BACKLOG_PRIVATE_CANDIDATE_CANARY_NOT_FOR_OPERATOR"

type backlogFixtureScenario struct {
	Phase          string `json:"phase"`
	Count          int    `json:"count"`
	Bytes          int    `json:"bytes"`
	MixedPayload   bool   `json:"mixed_payload"`
	Cumulative     bool   `json:"cumulative"`
	Observable     bool   `json:"observable"`
	PrivateFields  bool   `json:"private_fields"`
	Stderr         bool   `json:"stderr"`
	PauseRejection bool   `json:"pause_rejection"`
}

// The trace records delivery structure and isolated process identity, never
// prompts, padding, environment contents, or raw provider error payloads.
type backlogFixtureTrace struct {
	Kind         string `json:"kind"`
	Phase        string `json:"phase,omitempty"`
	Sequence     int    `json:"sequence,omitempty"`
	Bytes        int    `json:"bytes,omitempty"`
	ParamsBytes  int    `json:"params_bytes,omitempty"`
	ResultBytes  int    `json:"result_bytes,omitempty"`
	PID          int    `json:"pid,omitempty"`
	Home         string `json:"home,omitempty"`
	ProviderHome string `json:"provider_home,omitempty"`
	Support      string `json:"support,omitempty"`
}

// The compiled Go test executable is the entire vendor. EOF uses os.Exit so
// the testing PASS footer can never become app-server JSON. No network exists
// in this fixture, and its env-i launcher passes no account credentials.
func TestCodexRPCBacklogProviderFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_RPC_BACKLOG_FIXTURE") != "1" {
		return
	}
	var scenario backlogFixtureScenario
	if json.Unmarshal([]byte(os.Getenv("COMMANDEM_RPC_BACKLOG_SCENARIO")), &scenario) != nil {
		os.Exit(21)
	}
	trace, err := os.OpenFile(os.Getenv("COMMANDEM_RPC_BACKLOG_TRACE"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		os.Exit(22)
	}
	witness := func(event backlogFixtureTrace) {
		if json.NewEncoder(trace).Encode(event) != nil {
			os.Exit(23)
		}
	}
	witness(backlogFixtureTrace{Kind: "started", PID: os.Getpid(), Home: os.Getenv("HOME"),
		ProviderHome: os.Getenv("CODEX_HOME"), Support: os.Getenv("COMMANDEM_HOME")})
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	send := func(value any) {
		if enc.Encode(value) != nil {
			os.Exit(24)
		}
	}
	note := func(method string, params any) { send(map[string]any{"method": method, "params": params}) }
	flood := func(phase string, count, totalBytes int) {
		if scenario.Stderr {
			if _, err := fmt.Fprintln(os.Stderr, backlogFixtureStderrCanary); err != nil {
				os.Exit(25)
			}
		}
		for index := 0; index < count; index++ {
			var params, payloadResult json.RawMessage
			if totalBytes > 0 {
				// Multiple independent valid OBJECT params. Each encoded line
				// remains far below the scanner's separate 16 MiB token ceiling.
				size := totalBytes / count
				if index < totalBytes%count {
					size++
				}
				const objectOverhead = len(`{"padding":""}`)
				if size < objectOverhead || size > 5*1024*1024 {
					os.Exit(26)
				}
				if scenario.MixedPayload {
					paramsSize := size / 2
					resultSize := size - paramsSize
					if paramsSize < objectOverhead || resultSize < objectOverhead {
						os.Exit(32)
					}
					params = json.RawMessage(`{"padding":"` + strings.Repeat("x", paramsSize-objectOverhead) + `"}`)
					payloadResult = json.RawMessage(`{"padding":"` + strings.Repeat("r", resultSize-objectOverhead) + `"}`)
				} else {
					params = json.RawMessage(`{"padding":"` + strings.Repeat("x", size-objectOverhead) + `"}`)
				}
			} else {
				params = json.RawMessage(fmt.Sprintf(`{"sequence":%d}`, index))
			}
			method := "commandem/backlogFixture"
			if scenario.Observable {
				method = "item/agentMessage/delta"
				var err error
				params, err = json.Marshal(map[string]string{"threadId": "backlog-thread", "turnId": "backlog-turn",
					"itemId": "fifo", "delta": fmt.Sprintf("BACKLOG_FIFO:%s:%d", phase, index+1)})
				if err != nil {
					os.Exit(31)
				}
			}
			if scenario.PrivateFields && index == count-1 {
				params = json.RawMessage(fmt.Sprintf(`{"reason":%q}`, backlogFixtureFieldCanary+"_PARAMS"))
			}
			witness(backlogFixtureTrace{Kind: "candidate", Phase: phase, Sequence: index + 1, Bytes: len(params) + len(payloadResult), ParamsBytes: len(params), ResultBytes: len(payloadResult)})
			if scenario.PrivateFields && index == count-1 {
				// This candidate must fail admission before any field is dispatched.
				// IDs, method and Error.Message are deliberately outside the existing
				// Params+Result byte accounting; this does not change that contract.
				send(map[string]any{"id": backlogFixtureFieldCanary + "_ID", "method": backlogFixtureFieldCanary + "_METHOD",
					"params": params,
					"error":  map[string]string{"message": backlogFixtureFieldCanary + "_ERROR"}})
			} else if scenario.MixedPayload {
				send(map[string]any{"method": method, "params": params, "result": payloadResult})
			} else {
				note(method, params)
			}
			witness(backlogFixtureTrace{Kind: "sent", Phase: phase, Sequence: index + 1, Bytes: len(params) + len(payloadResult), ParamsBytes: len(params), ResultBytes: len(payloadResult)})
		}
	}
	complete := func() {
		note("item/completed", map[string]any{"threadId": "backlog-thread", "turnId": "backlog-turn",
			"item": map[string]string{"type": "agentMessage", "id": "answer", "text": "BACKLOG_FIXTURE_DONE"}})
		note("turn/completed", map[string]any{"threadId": "backlog-thread",
			"turn": map[string]string{"id": "backlog-turn", "status": "completed"}})
	}
	for {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if dec.Decode(&request) != nil {
			os.Exit(0)
		}
		witness(backlogFixtureTrace{Kind: "request", Phase: request.Method})
		reply := func(value any) { send(map[string]any{"id": request.ID, "result": value}) }
		if scenario.Cumulative && (request.Method == "initialize" || request.Method == "thread/start") {
			count := 32
			if request.Method == "thread/start" && scenario.Count != 0 {
				count = scenario.Count
			}
			flood(request.Method, count, 0)
		} else if request.Method == scenario.Phase && !scenario.PauseRejection {
			flood(request.Method, scenario.Count, scenario.Bytes)
		}
		switch request.Method {
		case "initialize":
			reply(map[string]string{"userAgent": "bounded-local-backlog-fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			reply(map[string]any{"thread": map[string]string{"id": "backlog-thread"}})
		case "turn/start":
			var params struct{ Input []struct{ Text string } }
			if json.Unmarshal(request.Params, &params) != nil || len(params.Input) != 1 || params.Input[0].Text != "BACKLOG_BASELINE" {
				os.Exit(27)
			}
			reply(map[string]any{"turn": map[string]string{"id": "backlog-turn"}})
			if scenario.Phase == "turn/steer" {
				note("item/agentMessage/delta", map[string]string{"threadId": "backlog-thread", "turnId": "backlog-turn", "itemId": "ready", "delta": "BACKLOG_READY"})
			} else if scenario.Phase == "thread/increment_elicitation" {
				send(map[string]any{"id": "pause-request", "method": "item/commandExecution/requestApproval",
					"params": map[string]string{"threadId": "backlog-thread", "turnId": "backlog-turn", "itemId": "approval",
						"command": "git push origin fixture", "cwd": os.Getenv("HOME")}})
			} else {
				complete()
			}
		case "turn/steer":
			var params struct {
				ThreadID       string `json:"threadId"`
				ExpectedTurnID string `json:"expectedTurnId"`
				ClientID       string `json:"clientUserMessageId"`
				Input          []struct{ Text string }
			}
			if json.Unmarshal(request.Params, &params) != nil || params.ThreadID != "backlog-thread" || params.ExpectedTurnID != "backlog-turn" ||
				params.ClientID != "backlog-correction" || len(params.Input) != 1 || params.Input[0].Text != "BACKLOG_CORRECTION" {
				os.Exit(28)
			}
			reply(map[string]string{"turnId": "backlog-turn"})
			complete()
		case "thread/increment_elicitation":
			if scenario.PauseRejection {
				if scenario.Stderr {
					if _, err := fmt.Fprintln(os.Stderr, backlogFixtureStderrCanary); err != nil {
						os.Exit(25)
					}
				}
				// Deliberately resembles the guard text but is an actual matching
				// provider rejection. A string-based fatal classification is wrong.
				send(map[string]any{"id": request.ID, "error": map[string]any{"code": -32000,
					"message": "Codex initialization event limit exceeded"}})
			} else {
				reply(map[string]bool{"paused": true})
			}
		case "":
			witness(backlogFixtureTrace{Kind: "approval_reply"})
			os.Exit(29) // No case authorizes an automatic approval response.
		default:
			os.Exit(30)
		}
	}
}

type backlogFixtureResult struct {
	err      error
	events   []ChatEvent
	trace    []backlogFixtureTrace
	steering *codexSteerResult
}

func runCodexBacklogFixture(t *testing.T, scenario backlogFixtureScenario) backlogFixtureResult {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("watched agent process-group transport is unsupported on Windows")
	}
	codexApprovalFixture(t) // Existing private HOME/support and journal flush.
	home := os.Getenv("HOME")
	providerHome := filepath.Join(home, "provider")
	if err := os.Mkdir(providerHome, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", providerHome)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", filepath.Join(home, "privacy"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_CHAT_AUTONOMY", "")
	tracePath := filepath.Join(home, "backlog-trace.jsonl")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(scenario)
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	wrapper := filepath.Join(home, "backlog-codex")
	body := "#!/bin/sh\nexec /usr/bin/env -i HOME=" + quote(home) + " COMMANDEM_HOME=" + quote(os.Getenv("COMMANDEM_HOME")) +
		" CODEX_HOME=" + quote(providerHome) + " TMPDIR=" + quote(home) + " PATH=/usr/bin:/bin COMMANDEM_RPC_BACKLOG_FIXTURE=1" +
		" COMMANDEM_RPC_BACKLOG_SCENARIO=" + quote(string(config)) + " COMMANDEM_RPC_BACKLOG_TRACE=" + quote(tracePath) +
		" " + quote(exe) + " -test.run=^TestCodexRPCBacklogProviderFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	if codexbin.Path() != wrapper {
		t.Fatal("fake executable override was not selected")
	}
	// This is only a generous harness bound. READY and explicit RPC replies,
	// not delays or this deadline, drive every successful protocol transition.
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	steers := make(chan codexSteerRequest, 1)
	steerReply := make(chan codexSteerResult, 1)
	opts := ChatOpts{Project: "rpc-backlog-fixture", WorkingDir: home, AgentHome: providerHome,
		Mode: "default", InteractiveApproval: true, codexSteers: steers}
	result := backlogFixtureResult{}
	ready := 0
	_, result.err = runCodexApprovalTurn(ctx, opts, "", "BACKLOG_BASELINE", func(event ChatEvent) {
		result.events = append(result.events, event)
		if event.Event == "delta" && event.Text == "BACKLOG_READY" {
			ready++
			if ready == 1 {
				steers <- codexSteerRequest{message: userTurn{ID: "backlog-correction", Text: "BACKLOG_CORRECTION"},
					sequence: 1, reply: steerReply}
			}
		}
		if event.Event == "confirm" && scenario.Phase == "thread/increment_elicitation" {
			// The bad baseline otherwise waits for a human after swallowing the
			// overflow. Finish that observed branch without supplying permission.
			cancel()
		}
	})
	if scenario.Phase == "turn/steer" {
		if ready != 1 {
			t.Fatalf("steer READY delivery count=%d, want 1", ready)
		}
		select {
		case reply := <-steerReply:
			result.steering = &reply
		default:
			t.Error("delivered steer did not produce a disposition")
		}
	}
	interactionevents.FlushApprovalJournal()
	data, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		var record backlogFixtureTrace
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		result.trace = append(result.trace, record)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	phase := "startup_sequence"
	switch scenario.Phase {
	case "initialize", "thread/start", "thread/resume", "turn/start", "turn/steer",
		"thread/increment_elicitation", "thread/decrement_elicitation":
		phase = scenario.Phase
	}
	selected, selectedBytes := backlogTraceCount(result, "candidate", "")
	sent, sentBytes := backlogTraceCount(result, "sent", "")
	requests, _ := backlogTraceCount(result, "request", "")
	t.Logf("delivery phase=%s requests=%d selected_events=%d selected_Params_Result_bytes=%d sent_events=%d sent_Params_Result_bytes=%d",
		phase, requests, selected, selectedBytes, sent, sentBytes)
	starts := 0
	for _, record := range result.trace {
		if record.Kind != "started" {
			continue
		}
		starts++
		if record.Home != home || record.Support != os.Getenv("COMMANDEM_HOME") || record.ProviderHome != providerHome {
			t.Error("fake provider did not receive the exact private roots")
		}
		process, err := os.FindProcess(record.PID)
		if err != nil {
			t.Fatal(err)
		}
		if err := process.Signal(syscall.Signal(0)); err == nil {
			t.Error("owned provider remains present after transport returned and waited")
		} else if !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
			t.Errorf("provider absence unproven: %v", err)
		}
		_ = process.Release()
	}
	if starts != 1 {
		t.Errorf("fake provider start count=%d, want 1", starts)
	}
	return result
}

func backlogTraceCount(result backlogFixtureResult, kind, phase string) (count, bytes int) {
	for _, record := range result.trace {
		if record.Kind == kind && (phase == "" || record.Phase == phase) {
			count++
			bytes += record.Bytes
		}
	}
	return
}

func requireBacklogHealthy(t *testing.T, result backlogFixtureResult) {
	t.Helper()
	if result.err != nil {
		t.Fatalf("healthy boundary failed: %v", result.err)
	}
	answers := 0
	for _, event := range result.events {
		if event.Text == "BACKLOG_FIXTURE_DONE" {
			answers++
		}
	}
	if answers != 1 {
		t.Errorf("completion count=%d, want exactly 1", answers)
	}
	if count, _ := backlogTraceCount(result, "request", "turn/start"); count != 1 {
		t.Errorf("turn/start count=%d, want exactly 1", count)
	}
}

func TestCodexRPCBacklogCountAndMatchingAckBoundaries(t *testing.T) {
	for _, phase := range []string{"initialize", "turn/start", "turn/steer"} {
		for _, count := range []int{64, 65} {
			t.Run(fmt.Sprintf("%s/%d", phase, count), func(t *testing.T) {
				result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: phase, Count: count, Observable: true})
				if actual, _ := backlogTraceCount(result, "candidate", phase); actual != count {
					t.Fatalf("fixture selected %d candidates, want %d", actual, count)
				}
				if count == 64 {
					requireBacklogHealthy(t, result) // Matching ACK at a full backlog must still win.
					requireBacklogFIFO(t, result)
					if actual, _ := backlogTraceCount(result, "sent", phase); actual != 64 {
						t.Errorf("full-capacity delivery count=%d", actual)
					}
					if phase == "turn/steer" && (result.steering == nil || result.steering.disposition != codexSteerAccepted) {
						t.Error("matching steer acknowledgement was not accepted at capacity")
					}
				} else {
					_, bytes := backlogTraceCount(result, "candidate", phase)
					requireBacklogTypedGuard(t, result, phase, 65, bytes)
					if result.err == nil || !strings.Contains(result.err.Error(), "event limit exceeded") {
						t.Errorf("candidate 65 must terminate at guard, got %v", result.err)
					}
					if phase == "turn/steer" {
						if result.err == nil || !strings.Contains(result.err.Error(), phase) || strings.Contains(result.err.Error(), "initialization") {
							t.Errorf("steering overflow must name its actual phase, got %v", result.err)
						}
						if result.steering == nil || result.steering.disposition != codexSteerHeld {
							t.Error("unacknowledged steer must be held, never accepted or queued for retry")
						}
					}
				}
			})
		}
	}
}

func TestCodexRPCBacklogExactPayloadBytes(t *testing.T) {
	for _, phase := range []string{"initialize", "turn/steer"} {
		for _, extra := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/plus_%d", phase, extra), func(t *testing.T) {
				want := 16*1024*1024 + extra
				result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: phase, Count: 4, Bytes: want})
				if count, bytes := backlogTraceCount(result, "candidate", phase); count != 4 || bytes != want {
					t.Fatalf("payload selection count=%d bytes=%d, want 4/%d", count, bytes, want)
				}
				if extra == 0 {
					requireBacklogHealthy(t, result)
				} else {
					requireBacklogTypedGuard(t, result, phase, 4, want)
					if result.err == nil || !strings.Contains(result.err.Error(), "event limit exceeded") {
						t.Errorf("over-budget aggregate must terminate, got %v", result.err)
					}
				}
			})
		}
	}
}

func requireBacklogFIFO(t *testing.T, result backlogFixtureResult) {
	t.Helper()
	var want, actual []string
	for _, record := range result.trace {
		if record.Kind == "sent" {
			want = append(want, fmt.Sprintf("BACKLOG_FIFO:%s:%d", record.Phase, record.Sequence))
		}
	}
	for _, event := range result.events {
		if event.Event == "delta" && strings.HasPrefix(event.Text, "BACKLOG_FIFO:") {
			actual = append(actual, event.Text)
		}
	}
	if len(want) == 0 || strings.Join(actual, "\n") != strings.Join(want, "\n") {
		t.Errorf("observable backlog was lost, duplicated or reordered: got %d events, want %d in exact sent order", len(actual), len(want))
	}
}

func TestCodexRPCBacklogAccumulatesAcrossInitializationRequests(t *testing.T) {
	t.Run("32_plus_32_ack_and_fifo", func(t *testing.T) {
		result := runCodexBacklogFixture(t, backlogFixtureScenario{Cumulative: true, Observable: true})
		requireBacklogHealthy(t, result)
		requireBacklogFIFO(t, result)
		for _, phase := range []string{"initialize", "thread/start"} {
			if count, _ := backlogTraceCount(result, "sent", phase); count != 32 {
				t.Errorf("%s delivered=%d, want 32", phase, count)
			}
		}
	})
	t.Run("32_plus_33_refused_before_turn", func(t *testing.T) {
		result := runCodexBacklogFixture(t, backlogFixtureScenario{Cumulative: true, Count: 33, Observable: true})
		if count, _ := backlogTraceCount(result, "candidate", "initialize"); count != 32 {
			t.Fatalf("initialize selected=%d, want 32", count)
		}
		if count, _ := backlogTraceCount(result, "candidate", "thread/start"); count != 33 {
			t.Fatalf("thread/start selected=%d, want 33", count)
		}
		if result.err == nil || !strings.Contains(result.err.Error(), "event limit exceeded") {
			t.Error("cumulative candidate 65 must terminate at the guard")
		}
		if count, _ := backlogTraceCount(result, "request", "turn/start"); count != 0 {
			t.Errorf("cumulative overflow reached turn/start %d times, want 0", count)
		}
	})
}

func TestCodexRPCBacklogGuardDoesNotEchoCandidateFields(t *testing.T) {
	result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: "initialize", Count: 65, PrivateFields: true})
	if result.err == nil || !strings.Contains(result.err.Error(), "event limit exceeded") {
		t.Fatal("private-field candidate did not reach the guard")
	}
	if strings.Contains(result.err.Error(), backlogFixtureFieldCanary) {
		t.Error("guard error disclosed a private candidate field")
	}
	for _, event := range result.events {
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), backlogFixtureFieldCanary) {
			t.Error("guard event disclosed a private candidate field")
		}
	}
}

func TestCodexRPCBacklogGuardDoesNotExposePrivateStderr(t *testing.T) {
	result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: "initialize", Count: 65, Stderr: true})
	if result.err == nil || !strings.Contains(result.err.Error(), "event limit exceeded") {
		t.Fatalf("guard not delivered: %v", result.err)
	}
	if strings.Contains(result.err.Error(), backlogFixtureStderrCanary) {
		t.Error("guard error disclosed raw provider stderr canary")
	}
	for _, event := range result.events {
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), backlogFixtureStderrCanary) {
			t.Error("public event disclosed raw provider stderr canary")
		}
	}
}

func TestCodexRPCPauseOverflowIsTerminalBeforePresentingApproval(t *testing.T) {
	result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: "thread/increment_elicitation", Count: 65})
	if count, _ := backlogTraceCount(result, "candidate", "thread/increment_elicitation"); count != 65 {
		t.Fatalf("pause RPC did not deliver candidate 65: %d", count)
	}
	_, bytes := backlogTraceCount(result, "candidate", "thread/increment_elicitation")
	requireBacklogTypedGuard(t, result, "thread/increment_elicitation", 65, bytes)
	if result.err == nil || !strings.Contains(result.err.Error(), "event limit exceeded") ||
		!strings.Contains(result.err.Error(), "thread/increment_elicitation") {
		t.Errorf("pause guard must terminate with its actual phase, got %v", result.err)
	}
	for _, event := range result.events {
		if event.Event == "confirm" || event.Event == "confirm_resolved" {
			t.Errorf("never-presented approval produced %s", event.Event)
		}
	}
	if count, _ := backlogTraceCount(result, "approval_reply", ""); count != 0 {
		t.Error("pause overflow automatically replied to approval")
	}
	if count, _ := backlogTraceCount(result, "request", "turn/start"); count != 1 {
		t.Errorf("pause failure resent the turn: starts=%d", count)
	}
	// Read raw lines: the approval reducer can deduplicate stages and would
	// hide duplicate lifecycle emissions. Flush above joined the async writer.
	data, err := os.ReadFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	requested, resolved, presented := 0, 0, 0
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		var event interactionevents.Event
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event.Family != "approval" || event.ProjectID != contentFreeToken("rpc-backlog-fixture") {
			continue
		}
		switch event.Stage {
		case "requested":
			requested++
		case "presented":
			presented++
		case "resolved":
			resolved++
			if event.Outcome != "cancelled" || event.Source != "session_end" || event.Surface != "provider" || event.Scope != "" {
				t.Errorf("early terminal lifecycle has wrong fields: outcome=%s source=%s surface=%s scope=%s",
					event.Outcome, event.Source, event.Surface, event.Scope)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if requested != 1 || resolved != 1 || presented != 0 {
		t.Errorf("never-presented lifecycle requested/resolved/presented=%d/%d/%d, want 1/1/0", requested, resolved, presented)
	}
}

func TestCodexRPCPauseMatchingRejectionThatLooksLikeGuardStillPresentsCard(t *testing.T) {
	result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: "thread/increment_elicitation", PauseRejection: true})
	if !errors.Is(result.err, context.Canceled) {
		t.Errorf("harness should cancel only after ordinary card delivery, got %v", result.err)
	}
	cards := 0
	for _, event := range result.events {
		if event.Event == "confirm" {
			cards++
		}
	}
	if cards != 1 {
		t.Errorf("matching provider rejection was mistaken for local guard overflow: cards=%d", cards)
	}
	if count, _ := backlogTraceCount(result, "approval_reply", ""); count != 0 {
		t.Error("lookalike rejection caused automatic permission")
	}
}

// This examines the error returned by the real transport, including cleanup's
// wrapping. A formatted lookalike cannot satisfy this typed identity check.
func requireBacklogTypedGuard(t *testing.T, result backlogFixtureResult, phase string, count, bytes int) {
	t.Helper()
	var guard *codexRPCBacklogLimitError
	if !errors.As(result.err, &guard) {
		t.Fatal("real overflow did not preserve its typed local guard identity")
	}
	if guard.method != phase || guard.proposedCount != count || guard.proposedBytes != bytes {
		t.Errorf("typed guard context differs: phase_match=%t count=%d/%d bytes=%d/%d",
			guard.method == phase, guard.proposedCount, count, guard.proposedBytes, bytes)
	}
	if !strings.Contains(guard.Error(), "Codex "+phase+" event limit exceeded") {
		t.Error("typed guard did not render its closed known phase")
	}
	cause := "payload_bytes"
	if count > 64 {
		cause = "events"
		if bytes > 16*1024*1024 {
			cause = "events_and_payload_bytes"
		}
	}
	if !strings.Contains(guard.Error(), "limit: "+cause+")") {
		t.Error("typed guard did not render the closed cause for its observed crossing")
	}
}

func TestCodexRPCBacklogMixedParamsAndResultBytes(t *testing.T) {
	for _, phase := range []string{"initialize", "turn/steer"} {
		for _, extra := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/plus_%d", phase, extra), func(t *testing.T) {
				want := 16*1024*1024 + extra
				result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: phase, Count: 4, Bytes: want, MixedPayload: true})
				if count, bytes := backlogTraceCount(result, "candidate", phase); count != 4 || bytes != want {
					t.Fatalf("mixed payload selection count=%d bytes=%d, want 4/%d", count, bytes, want)
				}
				paramsBytes, resultBytes := 0, 0
				for _, record := range result.trace {
					if record.Kind == "candidate" && record.Phase == phase {
						if record.ParamsBytes == 0 || record.ResultBytes == 0 {
							t.Error("mixed candidate did not contain both counted fields")
						}
						paramsBytes += record.ParamsBytes
						resultBytes += record.ResultBytes
					}
				}
				if paramsBytes+resultBytes != want || paramsBytes >= 16*1024*1024 || resultBytes >= 16*1024*1024 {
					t.Error("mixed crossing must require the sum, not either individual field")
				}
				if extra == 0 {
					requireBacklogHealthy(t, result)
				} else {
					requireBacklogTypedGuard(t, result, phase, 4, want)
					if !strings.Contains(result.err.Error(), "limit: payload_bytes") {
						t.Error("mixed byte overflow did not name the payload-bytes cause")
					}
				}
			})
		}
	}
}

func TestCodexRPCBacklogUnknownPhaseErrorIsBoundedAndContentFree(t *testing.T) {
	guard := &codexRPCBacklogLimitError{method: strings.Repeat(backlogFixtureFieldCanary, 128),
		proposedCount: 65, proposedBytes: 16*1024*1024 + 1}
	text := guard.Error()
	if len(text) > 512 || strings.Contains(text, backlogFixtureFieldCanary) {
		t.Error("unknown phase made the fixed error verbose or disclosed its input")
	}
	if !strings.HasPrefix(text, "Codex rpc event limit exceeded") || !strings.Contains(text, "limit: events_and_payload_bytes") {
		t.Error("unknown phase must render the fixed rpc fallback and both crossed limits")
	}
}

func TestCodexRPCOrdinaryPauseErrorRetainsStderrDecoration(t *testing.T) {
	result := runCodexBacklogFixture(t, backlogFixtureScenario{Phase: "thread/increment_elicitation", PauseRejection: true, Stderr: true})
	if !errors.Is(result.err, context.Canceled) {
		t.Error("ordinary rejection did not reach the card-driven harness cancellation")
	}
	var guard *codexRPCBacklogLimitError
	if errors.As(result.err, &guard) {
		t.Error("matching provider rejection acquired a local guard identity")
	}
	if result.err == nil || !strings.Contains(result.err.Error(), backlogFixtureStderrCanary) {
		t.Error("ordinary non-guard terminal error lost the existing stderr decoration")
	}
	cards := 0
	for _, event := range result.events {
		if event.Event == "confirm" {
			cards++
		}
	}
	if cards != 1 {
		t.Errorf("ordinary provider rejection must still present exactly one card, got %d", cards)
	}
	if count, _ := backlogTraceCount(result, "approval_reply", ""); count != 0 {
		t.Error("ordinary pause failure caused an automatic approval reply")
	}
}
