package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/codexbin"
)

const capacityAdmissionContradictoryDiagnostic = "server_overloaded: Selected model is at capacity."
const capacityAdmissionContradictoryTurn = "contradictory-turn-canary"

const capacityAdmissionMixedQuotaDiagnostic = "quota exhausted; server_overloaded"

const capacityAdmissionExpectedContinuation = "The model was temporarily unavailable. Please continue the previously accepted request from where you left off."

// Self-executing fixture; no real Codex, network, account or credentials.
func TestCodexCapacityAdmissionProviderFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_CAPACITY_ADMISSION_FIXTURE") != "1" {
		return
	}
	dir, scenario := os.Getenv("COMMANDEM_CAPACITY_ADMISSION_DIR"), os.Getenv("COMMANDEM_CAPACITY_ADMISSION_SCENARIO")
	countPath := filepath.Join(dir, "attempt")
	old, _ := os.ReadFile(countPath)
	prior, _ := strconv.Atoi(string(old))
	attempt := prior + 1
	if os.WriteFile(countPath, []byte(strconv.Itoa(attempt)), 0600) != nil {
		os.Exit(3)
	}
	trace, err := os.OpenFile(filepath.Join(dir, "rpc.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(4)
	}
	defer trace.Close()
	fixtureExecutable, err := os.Executable()
	if err != nil {
		os.Exit(12)
	}
	if json.NewEncoder(trace).Encode(map[string]any{"witness": "fixture_started", "attempt": attempt, "executable": fixtureExecutable, "providerHome": os.Getenv("CODEX_HOME"), "home": os.Getenv("HOME"), "support": os.Getenv("COMMANDEM_HOME")}) != nil {
		os.Exit(11)
	}
	witness := func(kind, prompt string) {
		if json.NewEncoder(trace).Encode(map[string]any{"witness": kind, "attempt": attempt, "prompt": prompt}) != nil {
			os.Exit(11)
		}
	}
	activeTurnID := ""
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	send := func(v any) {
		// Record response selection before write for normal-run retention, without
		// any fsync/crash-durability claim. Receipt is independently
		// established by matching client error/reconnect/terminal observations.
		if json.NewEncoder(trace).Encode(map[string]any{"witness": "response_selected", "attempt": attempt, "response": v}) != nil {
			os.Exit(11)
		}
		if enc.Encode(v) != nil {
			os.Exit(5)
		}
	}
	note := func(method string, params any) { send(map[string]any{"method": method, "params": params}) }
	for {
		var req struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if dec.Decode(&req) != nil {
			os.Exit(0) // Never leak the Go testing PASS footer onto vendor JSON stdout.
		}
		if json.NewEncoder(trace).Encode(map[string]any{"attempt": attempt, "argv": os.Args, "request": req}) != nil {
			os.Exit(6)
		}
		reply := func(v any) { send(map[string]any{"id": req.ID, "result": v}) }
		switch req.Method {
		case "initialize":
			reply(map[string]string{"userAgent": "capacity-admission-local-fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			var params struct{ ThreadID string }
			if json.Unmarshal(req.Params, &params) != nil {
				os.Exit(7)
			}
			if attempt > 1 && (req.Method != "thread/resume" || params.ThreadID != "capacity-thread") {
				os.Exit(8)
			}
			if scenario == "c5-wrong-resumed-thread" {
				witness("c5_foreign_resumed_thread_selected", "foreign-thread-canary")
				reply(map[string]any{"thread": map[string]string{"id": "foreign-thread-canary"}})
				continue
			}
			reply(map[string]any{"thread": map[string]string{"id": "capacity-thread"}})
		case "turn/start":
			var params struct {
				ThreadID, Model, Effort string
				Input                   []struct{ Text string }
			}
			if scenario == "c5-wrong-resumed-thread" {
				if json.Unmarshal(req.Params, &params) != nil || params.ThreadID != "foreign-thread-canary" || len(params.Input) != 1 {
					os.Exit(14)
				}
				witness("c5_foreign_thread_start_received", params.Input[0].Text)
				reply(map[string]any{"turn": map[string]string{"id": "foreign-start-canary"}})
				note("turn/completed", map[string]any{"threadId": "foreign-thread-canary", "turn": map[string]string{"id": "foreign-start-canary", "status": "completed"}})
				continue
			}
			if json.Unmarshal(req.Params, &params) != nil || params.ThreadID != "capacity-thread" || len(params.Input) != 1 {
				os.Exit(9)
			}
			prompt := params.Input[0].Text
			if scenario == "c5-start-timeout" {
				witness("c5_start_ack_withheld", prompt)
				continue // Keep stdin open. Only the actual production start RPC timer may finish this arm.
			}
			if (attempt == 1 && (scenario == "rejected-start" || scenario == "cancel-backoff" || scenario == "steer-backoff")) || (attempt <= 2 && scenario == "twice-rejected") || (attempt == 2 && scenario == "accepted-then-rejected") || scenario == "always-rejected" {
				// The original is OBSERVED but NOT ADMITTED: no turn ID/ACK/item/completed.
				// Persist the selected arm before writing; the parent checks the resulting
				// reconnect/terminal as the independent response-delivery witness.
				witness("turn_rejected", prompt)
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": "server_overloaded: Selected model is at capacity."}})
				continue
			}
			if scenario == "contradictory-start" {
				witness("turn_contradictory_start_selected", prompt)
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": capacityAdmissionContradictoryDiagnostic}, "result": map[string]any{"turn": map[string]string{"id": capacityAdmissionContradictoryTurn}}})
				continue
			}
			if scenario == "unknown-start" {
				witness("turn_disconnected_after_write", prompt)
				os.Exit(0)
			}
			if scenario == "malformed-start" {
				witness("turn_malformed_ack_selected", prompt)
				reply(map[string]any{"turn": map[string]string{}})
				continue
			}
			if scenario == "auth-rejection" || scenario == "quota-rejection" || scenario == "mixed-quota-rejection" {
				message := "authentication invalid"
				if scenario == "quota-rejection" {
					message = "quota exhausted"
				}
				if scenario == "mixed-quota-rejection" {
					message = capacityAdmissionMixedQuotaDiagnostic
				}
				witness("turn_"+scenario, prompt)
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": message}})
				continue
			}
			turnID := fmt.Sprintf("accepted-%d", attempt)
			activeTurnID = turnID
			witness("turn_admitted", prompt)
			reply(map[string]any{"turn": map[string]string{"id": turnID}})
			if attempt == 1 && (scenario == "accepted-failure" || scenario == "accepted-then-rejected") {
				note("turn/completed", map[string]any{"threadId": "capacity-thread", "turn": map[string]any{"id": turnID, "status": "failed", "error": map[string]string{"message": "server_overloaded: Selected model is at capacity."}}})
				continue
			}
			if scenario == "c5-foreign-thread-completion" || scenario == "c5-foreign-turn-completion" {
				foreignThread, foreignTurn := "capacity-thread", turnID
				if scenario == "c5-foreign-thread-completion" {
					foreignThread = "foreign-thread-canary"
				} else {
					foreignTurn = "foreign-turn-canary"
				}
				witness("c5_foreign_capacity_completion_selected", prompt)
				note("turn/completed", map[string]any{"threadId": foreignThread, "turn": map[string]any{"id": foreignTurn, "status": "failed", "error": map[string]string{"message": capacityAdmissionContradictoryDiagnostic}}})
				note("item/completed", map[string]any{"threadId": "capacity-thread", "turnId": turnID, "item": map[string]string{"type": "agentMessage", "id": "owned-c5-answer", "text": "C5_OWNED_COMPLETION"}})
				note("turn/completed", map[string]any{"threadId": "capacity-thread", "turn": map[string]string{"id": turnID, "status": "completed"}})
				continue
			}
			if scenario == "steer-backoff" {
				note("item/agentMessage/delta", map[string]string{"threadId": "capacity-thread", "turnId": turnID, "itemId": "waiting", "delta": "BACKOFF_TURN_READY"})
				continue // Hold this admitted turn until the actual public correction arrives.
			}
			marker := "WRONG_INPUT"
			if ((scenario == "rejected-start" || scenario == "twice-rejected" || scenario == "healthy") && prompt == "ORIGINAL_ADMISSION_CANARY") || ((scenario == "accepted-failure" || scenario == "accepted-then-rejected") && prompt == capacityAdmissionExpectedContinuation) {
				marker = "EXPECTED_INPUT_ADMITTED"
			}
			note("item/completed", map[string]any{"threadId": "capacity-thread", "turnId": turnID, "item": map[string]string{"type": "agentMessage", "id": "answer", "text": marker}})
			note("turn/completed", map[string]any{"threadId": "capacity-thread", "turn": map[string]string{"id": turnID, "status": "completed"}})
		case "turn/steer":
			var params struct {
				ThreadID, ExpectedTurnID, ClientUserMessageID string
				Input                                         []struct{ Text string }
			}
			if json.Unmarshal(req.Params, &params) != nil || scenario != "steer-backoff" || activeTurnID == "" || params.ThreadID != "capacity-thread" || params.ExpectedTurnID != activeTurnID || params.ClientUserMessageID != "backoff-correction" || len(params.Input) != 1 || params.Input[0].Text != "BACKOFF_CORRECTION_CANARY" {
				os.Exit(13)
			}
			witness("steer_admitted", params.Input[0].Text)
			reply(map[string]string{"turnId": activeTurnID})
			note("item/completed", map[string]any{"threadId": "capacity-thread", "turnId": activeTurnID, "item": map[string]string{"type": "agentMessage", "id": "answer", "text": "BACKOFF_CORRECTION_ADMITTED"}})
			note("turn/completed", map[string]any{"threadId": "capacity-thread", "turn": map[string]string{"id": activeTurnID, "status": "completed"}})
		default:
			os.Exit(10)
		}
	}
}

// This runs the public owner-loop callsite, not a printf-only TurnAgent fake.
func TestCodexCapacityRetryPreservesTurnAdmission(t *testing.T) {
	for _, scenario := range []string{"rejected-start", "accepted-failure", "twice-rejected", "accepted-then-rejected", "healthy", "always-rejected", "cancel-backoff", "steer-backoff", "unknown-start", "malformed-start", "auth-rejection", "quota-rejection", "mixed-quota-rejection", "contradictory-start"} {
		t.Run(scenario, func(t *testing.T) {
			codexApprovalFixture(t) // Private HOME/support root, no unattended env.
			fastReconnectEnv(t, 2)
			if scenario == "cancel-backoff" || scenario == "steer-backoff" {
				// Deliberately long backoff exposes a real public input interval.
				// It measures routing/closure, not latency on this machine.
				t.Setenv("COMMANDEM_CHAT_RECONNECT_BASE_MS", "5000")
				t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_MS", "5000")
			}
			dir := t.TempDir()
			t.Setenv("COMMANDEM_CAPACITY_ADMISSION_DIR", dir)
			t.Setenv("COMMANDEM_CAPACITY_ADMISSION_SCENARIO", scenario)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			wrapper := filepath.Join(dir, "codex")
			providerHome := filepath.Join(dir, "provider-home")
			if err := os.Mkdir(providerHome, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CODEX_HOME", providerHome)
			shellQuote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'" }
			body := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$COMMANDEM_CAPACITY_ADMISSION_DIR/provider-argv.txt\"\nexec /usr/bin/env -i HOME=" + shellQuote(os.Getenv("HOME")) + " COMMANDEM_HOME=" + shellQuote(os.Getenv("COMMANDEM_HOME")) + " CODEX_HOME=" + shellQuote(providerHome) + " TMPDIR=" + shellQuote(dir) + " PATH=/usr/bin:/bin COMMANDEM_CAPACITY_ADMISSION_FIXTURE=1 COMMANDEM_CAPACITY_ADMISSION_DIR=" + shellQuote(dir) + " COMMANDEM_CAPACITY_ADMISSION_SCENARIO=" + shellQuote(scenario) + " " + shellQuote(exe) + " -test.run=^TestCodexCapacityAdmissionProviderFixture$\n"
			if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
			if got := codexbin.Path(); got != wrapper {
				t.Fatalf("fixture override not pinned: %q", got)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			input, writer := io.Pipe()
			output, receiver := io.Pipe()
			defer input.Close()
			defer writer.Close()
			defer output.Close()
			defer receiver.Close()
			done := make(chan error, 1)
			workingDir := t.TempDir()
			go func() {
				done <- ChatViaAgent(ctx, codexAgent{}, ChatOpts{WorkingDir: workingDir, Project: "capacity-admission", AgentHome: providerHome, Mode: "default", InteractiveApproval: true, Model: "gpt-6.1-sol", Effort: "high"}, input, receiver)
				receiver.Close()
			}()
			var events []ChatEvent
			var clientActions []map[string]string
			sendInput := func(kind, phase, line, text string) {
				clientActions = append(clientActions, map[string]string{"kind": kind, "phase": phase, "text": text})
				if _, err := io.WriteString(writer, line+"\n"); err != nil {
					t.Fatal(err)
				}
			}
			actionSent := false
			scan := bufio.NewScanner(output)
			for scan.Scan() {
				var event ChatEvent
				if err := json.Unmarshal(scan.Bytes(), &event); err != nil {
					t.Fatal(err)
				}
				events = append(events, event)
				if event.Event == "ready" {
					sendInput("original", "ready", `{"id":"original-request","text":"ORIGINAL_ADMISSION_CANARY"}`, "ORIGINAL_ADMISSION_CANARY")
				}
				if event.Event == "reconnecting" && !actionSent {
					switch scenario {
					case "cancel-backoff":
						actionSent = true
						sendInput("interrupt", "reconnecting", `{"interrupt":true}`, "")
					case "steer-backoff":
						actionSent = true
						sendInput("steer", "reconnecting", `{"type":"steer","id":"backoff-correction","text":"BACKOFF_CORRECTION_CANARY"}`, "BACKOFF_CORRECTION_CANARY")
					}
				}
				if event.Event == "result" || event.Event == "error" {
					// Cancel the persistent proxy, then drain through EOF so duplicate terminals cannot be hidden.
					cancel()
				}
			}
			if err := scan.Err(); err != nil {
				t.Fatalf("event stream malformed: %v", err)
			}
			// A local cancellation closes the persistent proxy after the observed terminal.
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("own fixture/proxy did not close")
			}
			trace, err := os.ReadFile(filepath.Join(dir, "rpc.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			argv, err := os.ReadFile(filepath.Join(dir, "provider-argv.txt"))
			if err != nil {
				t.Fatal(err)
			}
			wantStarts, wantRejected, wantAdmitted, wantReconnecting := 2, 1, 1, 1
			expectSuccess := true
			switch scenario {
			case "accepted-failure":
				wantRejected, wantAdmitted = 0, 2
			case "twice-rejected":
				wantStarts, wantRejected, wantAdmitted, wantReconnecting = 3, 2, 1, 2
			case "accepted-then-rejected":
				wantStarts, wantRejected, wantAdmitted, wantReconnecting = 3, 1, 2, 2
			case "healthy":
				wantStarts, wantRejected, wantAdmitted, wantReconnecting = 1, 0, 1, 0
			case "steer-backoff": // Same original recovery; the correction is a steer, not a new user turn.
			case "cancel-backoff":
				wantStarts, wantRejected, wantAdmitted, wantReconnecting = 1, 1, 0, 1
				expectSuccess = false
			case "always-rejected":
				wantStarts, wantRejected, wantAdmitted, wantReconnecting = 3, 3, 0, 2
				expectSuccess = false
			case "unknown-start", "malformed-start", "auth-rejection", "quota-rejection", "mixed-quota-rejection", "contradictory-start":
				wantStarts, wantRejected, wantAdmitted, wantReconnecting = 1, 0, 0, 0
				expectSuccess = false
			}
			// Retain the synthetic delivered requests and arm witnesses in go test -json
			// before any assertion. t.TempDir cleanup would otherwise erase them.
			t.Logf("capacity_fixture_rpc=%s", trace)
			t.Logf("capacity_fixture_argv=%q", argv)
			eventEvidence, err := json.Marshal(events)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("capacity_fixture_events=%s", eventEvidence)
			actionEvidence, err := json.Marshal(clientActions)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("capacity_fixture_client_actions=%s", actionEvidence)
			originalWrites, steerWrites, interruptWrites := 0, 0, 0
			for _, a := range clientActions {
				switch a["kind"] {
				case "original":
					originalWrites++
				case "steer":
					steerWrites++
				case "interrupt":
					interruptWrites++
				}
			}
			wantSteer, wantInterrupt := 0, 0
			if scenario == "steer-backoff" {
				wantSteer = 1
			}
			if scenario == "cancel-backoff" {
				wantInterrupt = 1
			}
			if originalWrites != 1 || steerWrites != wantSteer || interruptWrites != wantInterrupt {
				t.Fatalf("public prompt/control duplicated or dropped: %+v", clientActions)
			}
			actualStarts := strings.Count(string(argv), "app-server\n--listen\nstdio://\n")
			if actualStarts != wantStarts {
				t.Fatalf("watched transport attempts=%d want=%d; actual argv=%q", actualStarts, wantStarts, argv)
			}
			var starts []struct {
				Attempt                         int
				ThreadID, Prompt, Model, Effort string
			}
			rejected, admitted, originalAdmissions := 0, 0, 0
			fixtureStarts := 0
			arms := map[string]int{}
			threadMethods := map[int]string{}
			startIDs := map[int]string{}
			var rawErrorResponses []struct {
				Attempt        int
				ID, Diagnostic string
				Result         json.RawMessage
			}
			var steerRequests []struct {
				ThreadID, ExpectedTurnID, ClientUserMessageID string
				Input                                         []struct{ Text string }
			}
			sc := bufio.NewScanner(strings.NewReader(string(trace)))
			for sc.Scan() {
				var record struct {
					Attempt                                                  int
					Witness, Prompt, Executable, ProviderHome, Home, Support string
					Request                                                  struct {
						ID     json.RawMessage
						Method string
						Params json.RawMessage
					}
					Response struct {
						ID     json.RawMessage
						Error  *struct{ Message string }
						Result json.RawMessage
					}
				}
				if err := json.Unmarshal(sc.Bytes(), &record); err != nil {
					t.Fatal(err)
				}
				if record.Witness == "fixture_started" {
					fixtureStarts++
					expectedExe, gotExe := exe, record.Executable
					expectInfo, eerr := os.Stat(expectedExe)
					gotInfo, gerr := os.Stat(gotExe)
					if eerr != nil || gerr != nil || !os.SameFile(expectInfo, gotInfo) || record.ProviderHome != providerHome || record.Home != os.Getenv("HOME") || record.Support != os.Getenv("COMMANDEM_HOME") {
						t.Fatal("fixture executable/private roots changed")
					}
				}
				if record.Witness != "" {
					arms[record.Witness]++
				}
				if record.Response.Error != nil {
					rawErrorResponses = append(rawErrorResponses, struct {
						Attempt        int
						ID, Diagnostic string
						Result         json.RawMessage
					}{record.Attempt, string(record.Response.ID), record.Response.Error.Message, record.Response.Result})
				}
				if record.Request.Method == "thread/start" || record.Request.Method == "thread/resume" {
					threadMethods[record.Attempt] = record.Request.Method
				}
				if record.Witness == "turn_rejected" {
					rejected++
				}
				if record.Witness == "turn_admitted" {
					admitted++
					if record.Prompt == "ORIGINAL_ADMISSION_CANARY" {
						originalAdmissions++
					}
				}
				if record.Request.Method == "turn/steer" {
					var params struct {
						ThreadID, ExpectedTurnID, ClientUserMessageID string
						Input                                         []struct{ Text string }
					}
					if json.Unmarshal(record.Request.Params, &params) != nil {
						t.Fatal("malformed actual steer")
					}
					steerRequests = append(steerRequests, params)
				}
				if record.Request.Method != "turn/start" {
					continue
				}
				startIDs[record.Attempt] = string(record.Request.ID)
				var params struct {
					ThreadID, Model, Effort string
					Input                   []struct{ Text string }
				}
				if err := json.Unmarshal(record.Request.Params, &params); err != nil || len(params.Input) != 1 {
					t.Fatal("invalid fixture input")
				}
				starts = append(starts, struct {
					Attempt                         int
					ThreadID, Prompt, Model, Effort string
				}{record.Attempt, params.ThreadID, params.Input[0].Text, params.Model, params.Effort})
			}
			if err := sc.Err(); err != nil {
				t.Fatalf("RPC trace malformed: %v", err)
			}
			if fixtureStarts != wantStarts {
				t.Fatalf("fake executable starts=%d want=%d", fixtureStarts, wantStarts)
			}
			for i := 1; i <= wantStarts; i++ {
				want := "thread/start"
				if i > 1 {
					want = "thread/resume"
				}
				if threadMethods[i] != want {
					t.Fatalf("thread method attempt%d=%q want%q", i, threadMethods[i], want)
				}
			}
			for arm, wantScenario := range map[string]string{"turn_disconnected_after_write": "unknown-start", "turn_malformed_ack_selected": "malformed-start", "turn_auth-rejection": "auth-rejection", "turn_quota-rejection": "quota-rejection", "turn_mixed-quota-rejection": "mixed-quota-rejection", "turn_contradictory_start_selected": "contradictory-start"} {
				want := 0
				if scenario == wantScenario {
					want = 1
				}
				if arms[arm] != want {
					t.Fatalf("fixture arm %s delivered%d want%d", arm, arms[arm], want)
				}
			}
			if scenario == "mixed-quota-rejection" {
				if len(rawErrorResponses) != 1 || rawErrorResponses[0].ID != startIDs[1] || rawErrorResponses[0].Diagnostic != capacityAdmissionMixedQuotaDiagnostic {
					t.Fatalf("raw quota treatment not delivered through matching RPC: %+v", rawErrorResponses)
				}
			}
			if scenario == "contradictory-start" {
				if len(rawErrorResponses) != 1 || rawErrorResponses[0].ID != startIDs[1] || rawErrorResponses[0].Diagnostic != capacityAdmissionContradictoryDiagnostic {
					t.Fatalf("contradictory matching RPC not delivered: %+v", rawErrorResponses)
				}
				var returned struct{ Turn struct{ ID string } }
				if json.Unmarshal(rawErrorResponses[0].Result, &returned) != nil || returned.Turn.ID != capacityAdmissionContradictoryTurn {
					t.Fatalf("non-null contradictory turn result missing: %+v", rawErrorResponses)
				}
			}
			if len(starts) != wantStarts {
				t.Fatalf("want %d witnessed turn/start calls; got %+v events=%+v", wantStarts, starts, events)
			}
			expected := "ORIGINAL_ADMISSION_CANARY"
			if scenario == "accepted-failure" || scenario == "accepted-then-rejected" {
				expected = capacityAdmissionExpectedContinuation
			}
			if starts[0].Prompt != "ORIGINAL_ADMISSION_CANARY" {
				t.Fatalf("original input missing: %+v", starts)
			}
			for _, s := range starts[1:] {
				if s.Prompt != expected {
					t.Fatalf("admission-dependent retry input wrong: %+v", starts)
				}
			}
			wantOriginals := 0
			if expectSuccess {
				wantOriginals = 1
			}
			if rejected != wantRejected || admitted != wantAdmitted || originalAdmissions != wantOriginals {
				t.Fatalf("admission witnesses wrong rejected=%d admitted=%d originals=%d", rejected, admitted, originalAdmissions)
			}
			for _, s := range starts {
				if s.ThreadID != "capacity-thread" || s.Model != "gpt-6.1-sol" || s.Effort != "high" {
					t.Fatalf("selection changed: %+v", starts)
				}
			}
			if len(steerRequests) != wantSteer || arms["steer_admitted"] != wantSteer {
				t.Fatalf("actual correction duplicated/dropped: requests=%+v arms=%+v", steerRequests, arms)
			}
			if wantSteer == 1 {
				q := steerRequests[0]
				if q.ThreadID != "capacity-thread" || q.ExpectedTurnID != "accepted-2" || q.ClientUserMessageID != "backoff-correction" || len(q.Input) != 1 || q.Input[0].Text != "BACKOFF_CORRECTION_CANARY" {
					t.Fatalf("correction rebound silently: %+v", q)
				}
			}
			reconnects, results, errors, expectedMarker := 0, 0, 0, false
			acceptedSteers := 0
			inputStarts := 0
			steerIndex, resultIndex := -1, -1
			for i, e := range events {
				switch e.Event {
				case "input_started":
					inputStarts++
					if e.UserMessageID != "original-request" {
						t.Fatalf("a correction became an undisclosed new prompt: %+v", e)
					}
				case "reconnecting":
					reconnects++
				case "accepted_mid_turn":
					acceptedSteers++
					steerIndex = i
					if e.Session != "capacity-thread" || e.TurnID != "accepted-2" || e.UserMessageID != "backoff-correction" {
						t.Fatalf("public steering identity does not match actual RPC: %+v", e)
					}
				case "result":
					results++
					resultIndex = i
				case "error":
					errors++
				case "message":
					if e.Text == "EXPECTED_INPUT_ADMITTED" || (scenario == "steer-backoff" && e.Text == "BACKOFF_CORRECTION_ADMITTED") {
						expectedMarker = true
					}
				}
			}
			if inputStarts != 1 {
				t.Fatalf("public original start duplicated/dropped: starts=%d events=%+v", inputStarts, events)
			}
			if acceptedSteers != wantSteer || (wantSteer == 1 && (steerIndex < 0 || resultIndex <= steerIndex)) {
				t.Fatalf("public correction acceptance/terminal duplicated, dropped or misordered: %+v", events)
			}
			if expectSuccess {
				if reconnects != wantReconnecting || results != 1 || errors != 0 || !expectedMarker {
					t.Fatalf("recovery delivery/terminal mismatch: %+v", events)
				}
			} else {
				if reconnects != wantReconnecting || results != 0 || errors != 1 || expectedMarker {
					t.Fatalf("refusal or exhaustion mismatch: %+v", events)
				}
				if scenario != "always-rejected" {
					wantDiagnostic := map[string]string{"unknown-start": "disconnected during turn/start", "malformed-start": "turn/start returned no turn ID", "auth-rejection": "authentication invalid", "quota-rejection": "quota exhausted", "cancel-backoff": "turn interrupted", "mixed-quota-rejection": capacityAdmissionMixedQuotaDiagnostic, "contradictory-start": "turn/start returned contradictory result and error"}[scenario]
					terminal := events[len(events)-1]
					if wantDiagnostic == "" || !strings.Contains(terminal.Message, wantDiagnostic) {
						t.Fatalf("refusal came from wrong mechanism: %+v", terminal)
					}
				}
				if scenario == "contradictory-start" {
					terminal := events[len(events)-1]
					if terminal.Capacity || terminal.Transient {
						t.Fatalf("unknown admission mislabeled as retryable capacity: %+v", terminal)
					}
				}
				if scenario == "cancel-backoff" {
					terminal := events[len(events)-1]
					if terminal.Capacity || terminal.Transient {
						t.Fatalf("interruption mislabeled as capacity: %+v", terminal)
					}
				}
				if scenario == "always-rejected" {
					terminal := events[len(events)-1]
					if !terminal.Capacity || !terminal.Transient || !strings.Contains(terminal.Message, "gave up after 2 reconnect attempts") {
						t.Fatalf("exhaustion must name capacity and retry bound: %+v", terminal)
					}
				}
			}
		})
	}
}

// C5 adds start/completion identity and the actual production start-RPC timer.
// Existing steering/card timeouts do not qualify these distinct boundaries.
func TestCodexCapacityRetryFailsClosedOnAdmissionIdentity(t *testing.T) {
	for _, scenario := range []string{"c5-wrong-resumed-thread", "c5-foreign-thread-completion", "c5-foreign-turn-completion", "c5-start-timeout"} {
		t.Run(scenario, func(t *testing.T) {
			codexApprovalFixture(t)
			fastReconnectEnv(t, 1) // Bounds the deliberate private timeout countercontrol to two starts.
			dir := t.TempDir()
			t.Setenv("COMMANDEM_CAPACITY_ADMISSION_DIR", dir)
			t.Setenv("COMMANDEM_CAPACITY_ADMISSION_SCENARIO", scenario)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			providerHome := filepath.Join(dir, "provider-home")
			if err := os.Mkdir(providerHome, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CODEX_HOME", providerHome)
			quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'" }
			wrapper := filepath.Join(dir, "codex")
			body := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$COMMANDEM_CAPACITY_ADMISSION_DIR/provider-argv.txt\"\nexec /usr/bin/env -i HOME=" + quote(os.Getenv("HOME")) + " COMMANDEM_HOME=" + quote(os.Getenv("COMMANDEM_HOME")) + " CODEX_HOME=" + quote(providerHome) + " TMPDIR=" + quote(dir) + " PATH=/usr/bin:/bin COMMANDEM_CAPACITY_ADMISSION_FIXTURE=1 COMMANDEM_CAPACITY_ADMISSION_DIR=" + quote(dir) + " COMMANDEM_CAPACITY_ADMISSION_SCENARIO=" + quote(scenario) + " " + quote(exe) + " -test.run=^TestCodexCapacityAdmissionProviderFixture$\n"
			if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
			if got := codexbin.Path(); got != wrapper {
				t.Fatalf("C5 provider override not pinned: %q", got)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
			defer cancel()
			input, writer := io.Pipe()
			output, receiver := io.Pipe()
			defer input.Close()
			defer writer.Close()
			defer output.Close()
			defer receiver.Close()
			done := make(chan error, 1)
			opts := ChatOpts{WorkingDir: t.TempDir(), Project: "capacity-c5", AgentHome: providerHome, Mode: "default", InteractiveApproval: true, Model: "gpt-6.1-sol", Effort: "high"}
			if scenario == "c5-wrong-resumed-thread" {
				opts.ResumeID = "capacity-thread"
			}
			began := time.Now()
			go func() {
				done <- ChatViaAgent(ctx, codexAgent{}, opts, input, receiver)
				receiver.Close()
			}()
			var events []ChatEvent
			writes := 0
			sc := bufio.NewScanner(output)
			for sc.Scan() {
				var event ChatEvent
				if err := json.Unmarshal(sc.Bytes(), &event); err != nil {
					t.Fatal(err)
				}
				events = append(events, event)
				if event.Event == "ready" {
					writes++
					if _, err := io.WriteString(writer, "{\"id\":\"c5-original-request\",\"text\":\"ORIGINAL_ADMISSION_CANARY\"}\n"); err != nil {
						t.Fatal(err)
					}
				}
				if event.Event == "error" || event.Event == "result" {
					cancel() // Drain through EOF, so duplicate terminals cannot be hidden.
				}
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(began)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("C5 owned proxy did not close")
			}
			trace, err := os.ReadFile(filepath.Join(dir, "rpc.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			argv, err := os.ReadFile(filepath.Join(dir, "provider-argv.txt"))
			if err != nil {
				t.Fatal(err)
			}
			eventEvidence, err := json.Marshal(events)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("capacity_c5_rpc=%s", trace)
			t.Logf("capacity_c5_argv=%q", argv)
			t.Logf("capacity_c5_events=%s", eventEvidence)
			t.Logf("capacity_c5_public_writes=%d elapsed_seconds=%.6f", writes, elapsed.Seconds())
			var requests, responses []struct {
				ID     json.RawMessage
				Method string
				Params json.RawMessage
				Result json.RawMessage
			}
			witnesses := map[string]int{}
			traceScan := bufio.NewScanner(strings.NewReader(string(trace)))
			for traceScan.Scan() {
				var record struct {
					Witness, Prompt, Executable, Home, Support, ProviderHome string
					Request, Response                                        struct {
						ID     json.RawMessage
						Method string
						Params json.RawMessage
						Result json.RawMessage
					}
				}
				if err := json.Unmarshal(traceScan.Bytes(), &record); err != nil {
					t.Fatal(err)
				}
				if record.Witness != "" {
					witnesses[record.Witness]++
				}
				if record.Witness == "fixture_started" {
					a, aerr := os.Stat(exe)
					b, berr := os.Stat(record.Executable)
					if aerr != nil || berr != nil || !os.SameFile(a, b) || record.Home != os.Getenv("HOME") || record.Support != os.Getenv("COMMANDEM_HOME") || record.ProviderHome != providerHome {
						t.Fatal("C5 executable/private roots changed")
					}
				}
				if record.Request.Method != "" {
					requests = append(requests, record.Request)
				}
				if record.Witness == "response_selected" {
					responses = append(responses, record.Response)
				}
			}
			if err := traceScan.Err(); err != nil {
				t.Fatal(err)
			}
			starts, threadRequests := 0, 0
			var threadRequestID, startRequestID json.RawMessage
			for _, request := range requests {
				if request.Method == "thread/start" || request.Method == "thread/resume" {
					threadRequests++
					threadRequestID = request.ID
					if scenario == "c5-wrong-resumed-thread" {
						var params struct{ ThreadID string }
						if json.Unmarshal(request.Params, &params) != nil || request.Method != "thread/resume" || params.ThreadID != "capacity-thread" {
							t.Fatal("C5 known thread resume not delivered")
						}
					}
				}
				if request.Method == "turn/start" {
					startRequestID = request.ID
					starts++
					var params struct {
						ThreadID, Model, Effort string
						Input                   []struct{ Text string }
					}
					if json.Unmarshal(request.Params, &params) != nil || len(params.Input) != 1 || params.Input[0].Text != "ORIGINAL_ADMISSION_CANARY" || params.ThreadID != "capacity-thread" || params.Model != "gpt-6.1-sol" || params.Effort != "high" {
						t.Fatal("C5 original start/request selection changed")
					}
				}
			}
			wantStarts := 1
			if scenario == "c5-wrong-resumed-thread" {
				wantStarts = 0
			}
			if starts != wantStarts || threadRequests != 1 || witnesses["fixture_started"] != 1 || strings.Count(string(argv), "app-server\n--listen\nstdio://\n") != 1 {
				t.Fatalf("C5 unknown/foreign observation replayed: starts%d want%d threadRequests%d witnesses%+v argv%q", starts, wantStarts, threadRequests, witnesses, argv)
			}
			inputs, reconnects, results, errors, ownedAnswer := 0, 0, 0, 0, false
			var terminal ChatEvent
			for _, event := range events {
				switch event.Event {
				case "input_started":
					inputs++
					if event.UserMessageID != "c5-original-request" {
						t.Fatal("C5 public input identity changed")
					}
				case "reconnecting":
					reconnects++
				case "result":
					results++
					terminal = event
				case "error":
					errors++
					terminal = event
				case "message":
					ownedAnswer = ownedAnswer || event.Text == "C5_OWNED_COMPLETION"
				case "session":
					if event.Session != "capacity-thread" {
						t.Fatal("C5 published foreign session success")
					}
				}
			}
			if writes != 1 || inputs != 1 || reconnects != 0 || results+errors != 1 || terminal.Capacity || terminal.Transient {
				t.Fatalf("C5 public input/terminal boundary changed: writes%d inputs%d reconnects%d results%d errors%d terminal%+v", writes, inputs, reconnects, results, errors, terminal)
			}
			switch scenario {
			case "c5-wrong-resumed-thread":
				if witnesses["c5_foreign_resumed_thread_selected"] != 1 || starts != 0 || witnesses["turn_admitted"] != 0 || errors != 1 || !strings.Contains(terminal.Message, "Codex resumed an unexpected thread") {
					t.Fatalf("C5 foreign resume refusal not qualified: %+v", events)
				}
				matched := false
				for _, response := range responses {
					var returned struct{ Thread struct{ ID string } }
					if string(response.ID) == string(threadRequestID) && json.Unmarshal(response.Result, &returned) == nil && returned.Thread.ID == "foreign-thread-canary" {
						matched = true
					}
				}
				if !matched {
					t.Fatal("C5 matching foreign resume response missing")
				}
			case "c5-start-timeout":
				for _, response := range responses {
					if string(response.ID) == string(startRequestID) {
						t.Fatal("C5 withheld ACK arm selected a matching response")
					}
				}
				if witnesses["c5_start_ack_withheld"] != 1 || witnesses["turn_admitted"] != 0 || errors != 1 || terminal.Message != "Codex turn/start timed out" || elapsed < 20*time.Second || elapsed >= 65*time.Second {
					t.Fatalf("C5 timeout INCONCLUSIVE unless actual production RPC timer: elapsed%s terminal%+v witnesses%+v", elapsed, terminal, witnesses)
				}
			default:
				if witnesses["c5_foreign_capacity_completion_selected"] != 1 || witnesses["turn_admitted"] != 1 || results != 1 || errors != 0 || terminal.Session != "capacity-thread" || !ownedAnswer {
					t.Fatalf("C5 foreign completion disturbed owned result: %+v", events)
				}
				foreignSelected, ownedSelected, startAcknowledged := false, false, false
				for _, response := range responses {
					var ack struct{ Turn struct{ ID string } }
					if string(response.ID) == string(startRequestID) && json.Unmarshal(response.Result, &ack) == nil && ack.Turn.ID == "accepted-1" {
						startAcknowledged = true
					}
					if response.Method != "turn/completed" {
						continue
					}
					var params struct {
						ThreadID string
						Turn     struct {
							ID, Status string
							Error      *struct{ Message string }
						}
					}
					if json.Unmarshal(response.Params, &params) != nil {
						t.Fatal("C5 completion payload malformed")
					}
					if params.Turn.Status == "failed" && params.Turn.Error != nil && params.Turn.Error.Message == capacityAdmissionContradictoryDiagnostic {
						foreignSelected = (scenario == "c5-foreign-thread-completion" && params.ThreadID == "foreign-thread-canary" && params.Turn.ID == "accepted-1") || (scenario == "c5-foreign-turn-completion" && params.ThreadID == "capacity-thread" && params.Turn.ID == "foreign-turn-canary")
					}
					ownedSelected = ownedSelected || (params.ThreadID == "capacity-thread" && params.Turn.ID == "accepted-1" && params.Turn.Status == "completed")
				}
				if !foreignSelected || !ownedSelected || !startAcknowledged {
					t.Fatal("C5 foreign observation and subsequent owned completion not both selected")
				}
			}
		})
	}
}
