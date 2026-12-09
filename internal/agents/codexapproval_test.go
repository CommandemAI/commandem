package agents

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
)

// The test executable is the vendor: no network, model, or user credentials.
func TestCodexAppServerFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_CODEX_RPC_FIXTURE") != "1" {
		return
	}
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	elicitationCount := 0
	pendingDecision := ""
	requireElicitation := false
	complete := func() {
		if pendingDecision == "" {
			return
		}
		_ = enc.Encode(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "answer", "text": "decision=" + pendingDecision}}})
		_ = enc.Encode(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "owned-thread", "turn": map[string]string{"id": "turn", "status": "completed"}}})
		pendingDecision = ""
	}
	for {
		var m struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
			Result struct{ Decision string }
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		send := func(v any) {
			if enc.Encode(v) != nil {
				os.Exit(2)
			}
		}
		response := func(v any) { send(map[string]any{"id": m.ID, "result": v}) }
		note := func(method string, p any) { send(map[string]any{"method": method, "params": p}) }
		wantApprovalPolicy := "on-request"
		if os.Getenv("COMMANDEM_TEST_EXPECT_UNTRUSTED") == "1" || os.Getenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS") == "1" {
			wantApprovalPolicy = "untrusted"
		}
		switch m.Method {
		case "initialize":
			var p struct {
				Capabilities struct {
					ExperimentalAPI bool `json:"experimentalApi"`
				}
			}
			_ = json.Unmarshal(m.Params, &p)
			if !p.Capabilities.ExperimentalAPI {
				os.Exit(13)
			}
			response(map[string]any{"userAgent": "fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			var p struct{ ApprovalPolicy, Sandbox, ApprovalsReviewer, ThreadID string }
			_ = json.Unmarshal(m.Params, &p)
			wantSandbox := "workspace-write"
			if os.Getenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS") == "1" {
				wantSandbox = "danger-full-access"
			}
			if p.ApprovalPolicy != wantApprovalPolicy || p.Sandbox != wantSandbox || p.ApprovalsReviewer != "user" {
				os.Exit(3)
			}
			response(map[string]any{"thread": map[string]string{"id": "owned-thread"}})
		case "turn/start":
			var p struct {
				ApprovalPolicy string
				Effort         string
				Summary        string
				ThreadID       string
				SandboxPolicy  struct {
					Type                string
					NetworkAccess       bool
					ExcludeSlashTmp     bool
					ExcludeTmpdirEnvVar bool
				}
				Input []struct{ Type, Text, Path string }
			}
			_ = json.Unmarshal(m.Params, &p)
			wantPolicy := "workspaceWrite"
			if os.Getenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS") == "1" {
				wantPolicy = "dangerFullAccess"
			}
			// workspaceWrite must exclude /tmp and $TMPDIR (canary R3, 2026-11-12).
			if p.SandboxPolicy.Type == "workspaceWrite" && !(p.SandboxPolicy.ExcludeSlashTmp && p.SandboxPolicy.ExcludeTmpdirEnvVar) {
				os.Exit(10)
			}
			if p.ApprovalPolicy != wantApprovalPolicy || p.ThreadID != "owned-thread" || p.SandboxPolicy.Type != wantPolicy || p.SandboxPolicy.NetworkAccess || p.Summary != "detailed" {
				os.Exit(4)
			}
			if want := os.Getenv("COMMANDEM_TEST_EXPECT_EFFORT"); want != "" && p.Effort != want {
				os.Exit(9)
			}
			if want := os.Getenv("COMMANDEM_TEST_WATCHED_IMAGE"); want != "" {
				if len(p.Input) != 2 || p.Input[0].Type != "text" || p.Input[1].Type != "localImage" {
					os.Exit(41)
				}
				path := p.Input[1].Path
				data, err := os.ReadFile(path)
				if err != nil || !filepath.IsAbs(path) || base64.StdEncoding.EncodeToString(data) != want {
					os.Exit(42)
				}
				file, err := os.OpenFile(os.Getenv("COMMANDEM_TEST_WATCHED_IMAGE_PATH"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					os.Exit(43)
				}
				_, writeErr := file.WriteString(path + "\n")
				if closeErr := file.Close(); writeErr != nil || closeErr != nil {
					os.Exit(44)
				}
			}
			requireElicitation = p.Input[0].Text == "require-elicitation"
			response(map[string]any{"turn": map[string]string{"id": "turn"}})
			if p.Input[0].Text == "disconnect" {
				os.Exit(0)
			}
			if p.Input[0].Text == "summary-only" {
				note("item/completed", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "reasoning", "id": "reasoning", "summary": []string{"completed summary fallback"}}})
				note("item/completed", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "answer", "text": "done"}})
				note("turn/completed", map[string]any{"threadId": "owned-thread", "turn": map[string]string{"id": "turn", "status": "completed"}})
				continue
			}
			note("item/reasoning/summaryTextDelta", map[string]any{"threadId": "owned-thread", "turnId": "turn", "itemId": "reasoning", "delta": "fixture reasoning summary"})
			note("item/completed", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "reasoning", "id": "reasoning", "summary": []string{"fixture reasoning summary"}}})
			method := "item/commandExecution/requestApproval"
			params := map[string]any{"threadId": "owned-thread", "turnId": "turn", "itemId": "item", "command": "git push origin main", "cwd": "/fixture", "reason": "Publish changes"}
			if p.Input[0].Text == "hard-floor" {
				// A real HardFloor entry ("Bash(ssh:*)"), inside opts.WorkingDir
				// (COMMANDEM_SHARED_FIXTURE_ROOT below) so actions is non-empty --
				// isolates the hard-floor-bypass question from the separate
				// empty-actions/out-of-project question "out-of-project" covers.
				params["command"] = "ssh user@example.com"
			}
			if p.Input[0].Text == "network-expansion" {
				// A benign command whose request asks Codex's sandbox for
				// network access (a native expansion, audit 2026-12-09).
				params["command"] = "ls"
				params["cwd"] = os.Getenv("COMMANDEM_TEST_FIXTURE_CWD")
				params["networkApprovalContext"] = map[string]any{"host": "example.com", "protocol": "https"}
			}
			if p.Input[0].Text == "wrapped-deny" {
				// Codex reports commands as its executor runs them: wrapped
				// in a login shell. An explicit deny for the inner command
				// must still match.
				params["command"] = "/bin/zsh -lc 'touch denied-marker x'"
			}
			if p.Input[0].Text == "file" || p.Input[0].Text == "file-updated" || p.Input[0].Text == "file-grantroot" {
				method = "item/fileChange/requestApproval"
				delete(params, "command")
				note("item/started", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "fileChange", "id": "item", "changes": []any{map[string]any{"path": "/fixture/file", "diff": "-old\n+new"}}}})
			}
			if p.Input[0].Text == "file-updated" {
				note("item/fileChange/patchUpdated", map[string]any{"threadId": "owned-thread", "turnId": "turn", "itemId": "item", "changes": []any{map[string]any{"path": "/fixture/file", "diff": "-old\n+updated"}}})
			}
			if p.Input[0].Text == "file-grantroot" {
				// A lasting-root-grant file-change request. The 2026-10-13
				// audit's second finding: codexapproval.go used to decline
				// this outright for every tier, Full included.
				params["grantRoot"] = "/fixture"
			}
			if p.Input[0].Text == "child-unannounced-file" {
				// A sub-agent file change whose item was never announced:
				// no diff, so no path can be checked.
				method = "item/fileChange/requestApproval"
				delete(params, "command")
				params["threadId"], params["turnId"], params["itemId"] = "child-thread", "child-turn", "never-announced"
			}
			if p.Input[0].Text == "child-ssh" {
				// A sub-agent overwriting ~/.ssh (parity gap 8 for children).
				params["threadId"], params["turnId"], params["itemId"] = "child-thread", "child-turn", "child-item"
				params["command"] = "printf x > " + filepath.Join(os.Getenv("HOME"), ".ssh", "authorized_keys")
				params["cwd"] = os.Getenv("COMMANDEM_TEST_FIXTURE_CWD")
			}
			if p.Input[0].Text == "child-network" {
				// A sub-agent's request that widens the sandbox.
				params["threadId"], params["turnId"], params["itemId"] = "child-thread", "child-turn", "child-item"
				params["command"] = "ls"
				params["cwd"] = os.Getenv("COMMANDEM_TEST_FIXTURE_CWD")
				params["networkApprovalContext"] = map[string]any{"host": "example.com", "protocol": "https"}
			}
			if p.Input[0].Text == "child-read" || p.Input[0].Text == "child-deny" {
				// A spawned sub-agent's request: its own thread and turn ids.
				params["threadId"], params["turnId"], params["itemId"] = "child-thread", "child-turn", "child-item"
				params["command"] = "/bin/zsh -lc 'pwd'"
				if p.Input[0].Text == "child-deny" {
					params["command"] = "/bin/zsh -lc 'touch denied-marker x'"
				}
			}
			if root := os.Getenv("COMMANDEM_SHARED_FIXTURE_ROOT"); root != "" {
				params["cwd"] = root
				if p.Input[0].Text == "hard-floor" {
					params["command"] = "ssh user@example.com"
				} else if method == "item/commandExecution/requestApproval" {
					params["command"] = "go test ./..."
				}
			}
			send(map[string]any{"id": 17, "method": method, "params": params})
		case "thread/increment_elicitation":
			var p struct{ ThreadID string }
			_ = json.Unmarshal(m.Params, &p)
			if p.ThreadID != "owned-thread" {
				os.Exit(10)
			}
			elicitationCount++
			response(map[string]any{"count": elicitationCount, "paused": true})
		case "thread/decrement_elicitation":
			var p struct{ ThreadID string }
			_ = json.Unmarshal(m.Params, &p)
			if p.ThreadID != "owned-thread" || elicitationCount == 0 {
				os.Exit(11)
			}
			elicitationCount--
			response(map[string]any{"count": elicitationCount, "paused": elicitationCount > 0})
			complete()
		case "":
			if string(m.ID) != "17" {
				os.Exit(5)
			}
			if m.Result.Decision != "accept" && m.Result.Decision != "decline" {
				os.Exit(6)
			}
			if requireElicitation && elicitationCount == 0 {
				os.Exit(12)
			}
			pendingDecision = m.Result.Decision
			if elicitationCount == 0 {
				complete()
			}
		default:
			os.Exit(7)
		}
	}
}
func codexApprovalFixture(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A shell wrapper discards app-server argv and launches this test helper.
	wrapper := filepath.Join(home, "codex")
	body := "#!/bin/sh\nCOMMANDEM_CODEX_RPC_FIXTURE=1 exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexAppServerFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
}
func TestCodexApprovalAllowDenyFileAndStaleReply(t *testing.T) {
	for _, kind := range []string{"allow", "deny", "file", "file-updated"} {
		t.Run(kind, func(t *testing.T) {
			codexApprovalFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			decisions := make(chan decisionLine, 4)
			opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}
			var events []ChatEvent
			sid, err := runCodexApprovalTurn(ctx, opts, "owned-thread", kind, func(e ChatEvent) {
				events = append(events, e)
				if e.Event == "confirm" {
					if (kind == "file" && !strings.Contains(e.Diff, "+new")) || (kind == "file-updated" && !strings.Contains(e.Diff, "+updated")) {
						t.Error("missing concrete diff")
					}
					decisions <- decisionLine{ConfirmID: "stale", Decision: "allow"}
					d := "allow"
					if kind == "deny" {
						d = "deny"
					}
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: d}
				}
			})
			if err != nil || sid != "owned-thread" {
				t.Fatalf("%s %v %+v", sid, err, events)
			}
			joined := ""
			thinking := 0
			for _, e := range events {
				joined += e.Text + " " + e.Event + "\n"
				if e.Event == "thinking" {
					thinking++
				}
			}
			want := "decision=accept"
			if kind == "deny" {
				want = "decision=decline"
			}
			operatorNotice := "Codex approval allowed from chat."
			if kind == "deny" {
				operatorNotice = "Codex approval denied from chat."
			}
			if !strings.Contains(joined, want) || !strings.Contains(joined, "did not match") || !strings.Contains(joined, "confirm_resolved") || !strings.Contains(joined, operatorNotice) || thinking != 1 || !strings.Contains(joined, "fixture reasoning summary") {
				t.Fatal(joined)
			}
		})
	}
}

func TestCodexApprovalPausesProviderTimeoutForExternalDecision(t *testing.T) {
	codexApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	var answer string
	_, err := runCodexApprovalTurn(ctx, ChatOpts{
		WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true,
		approvalDecisions: decisions,
	}, "owned-thread", "require-elicitation", func(e ChatEvent) {
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Source: "web_api"}
		}
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || answer != "decision=decline" {
		t.Fatalf("external approval did not survive elicitation pause: answer=%q err=%v", answer, err)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 {
		t.Fatalf("Codex approval lifecycle stats=%+v events=%+v", stats, evidence)
	}
	if got := evidence[2]; got.Stage != "resolved" || got.Outcome != "deny" || got.Source != "web_api" || got.Scope != "once" || got.Provider != "codex" || got.SessionID != "owned-thread" {
		t.Fatalf("Codex web resolution evidence=%+v", got)
	}
}

func TestCodexApprovalCompletedReasoningFallback(t *testing.T) {
	codexApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var thoughts []string
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, "owned-thread", "summary-only", func(e ChatEvent) {
		if e.Event == "thinking" {
			thoughts = append(thoughts, e.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(thoughts) != 1 || thoughts[0] != "completed summary fallback" {
		t.Fatalf("thinking fallback = %q", thoughts)
	}
}
func TestCodexApprovalCancelAndDisconnect(t *testing.T) {
	for _, prompt := range []string{"cancel", "disconnect"} {
		t.Run(prompt, func(t *testing.T) {
			codexApprovalFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, "owned-thread", prompt, func(e ChatEvent) {
				if e.Event == "confirm" {
					cancel()
				}
			})
			if err == nil {
				t.Fatal("incomplete turn reported success")
			}
		})
	}
}
func TestCodexApprovalProxyDisconnectFailsClosed(t *testing.T) {
	codexApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	inputR, inputW := io.Pipe()
	outputR, outputW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- ChatViaAgent(ctx, codexAgent{}, ChatOpts{WorkingDir: t.TempDir(), Project: "fixture", Mode: "default", InteractiveApproval: true}, inputR, outputW)
		_ = outputW.Close()
	}()
	go func() { _, _ = io.WriteString(inputW, "{\"text\":\"approve\"}\n") }()
	dec := json.NewDecoder(outputR)
	confirmed := false
	failed := false
	for {
		var e ChatEvent
		if dec.Decode(&e) != nil {
			break
		}
		if e.Event == "confirm" {
			confirmed = true
			_ = inputW.Close()
		}
		if e.Event == "error" {
			failed = true
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !confirmed || !failed {
		t.Fatal("disconnect failed to cancel pending approval")
	}
}

func TestCodexApprovalSharedRegistryDecisionResolvesEverySurface(t *testing.T) {
	codexApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	inputR, inputW := io.Pipe()
	outputR, outputW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- ChatViaAgent(ctx, codexAgent{}, ChatOpts{
			WorkingDir: t.TempDir(), Project: "fixture", Mode: "default",
			InteractiveApproval: true,
		}, inputR, outputW)
		_ = outputW.Close()
	}()
	writeErr := make(chan error, 1)
	go func() {
		_, err := io.WriteString(inputW, "{\"text\":\"approve\"}\n")
		writeErr <- err
	}()
	dec := json.NewDecoder(outputR)
	var confirmID string
	var sawResolved, sawDecline, sawSharedSource, sawResult bool
	for !sawResult {
		var event ChatEvent
		if err := dec.Decode(&event); err != nil {
			t.Fatalf("decode event: %v", err)
		}
		switch event.Event {
		case "confirm":
			confirmID = event.ConfirmID
			entry := waitForApprovalEntry(t, confirmID)
			if entry.Project != "fixture" || entry.Tool != "Bash" ||
				!strings.Contains(entry.Preview, "git push") || entry.Socket == "" || entry.Nonce == "" {
				t.Fatalf("shared approval entry = %+v", entry)
			}
			if attemptProviderDecision(t, entry, "allow", "wrong-nonce") {
				t.Fatal("provider bridge accepted an unauthenticated allow")
			}
			deliverProviderDecision(t, entry, "deny")
		case "confirm_resolved":
			sawResolved = event.ConfirmID == confirmID
		case "message":
			sawDecline = strings.Contains(event.Text, "decision=decline")
		case "notice":
			sawSharedSource = strings.Contains(event.Text, "denied from web_api")
		case "result":
			sawResult = true
		}
	}
	if err := <-writeErr; err != nil {
		t.Fatal(err)
	}
	waitForApprovalRemoval(t, confirmID)
	if confirmID == "" || !sawResolved || !sawDecline || !sawSharedSource {
		t.Fatalf("mobile decision lifecycle: id=%q resolved=%v declined=%v shared_source=%v", confirmID, sawResolved, sawDecline, sawSharedSource)
	}

	// The reverse direction uses the existing in-pane channel. Its resulting
	// confirm_resolved event must retire the same registry card, proving the
	// bridge is additive and both surfaces converge on one lifecycle.
	secondWrite := make(chan error, 1)
	go func() {
		_, err := io.WriteString(inputW, "{\"text\":\"approve again\"}\n")
		secondWrite <- err
	}()
	var secondID string
	var secondResolved, sawAccept, secondResult bool
	decisionWrite := make(chan error, 1)
	for !secondResult {
		var event ChatEvent
		if err := dec.Decode(&event); err != nil {
			t.Fatalf("decode second event: %v", err)
		}
		switch event.Event {
		case "confirm":
			secondID = event.ConfirmID
			_ = waitForApprovalEntry(t, secondID)
			go func(id string) {
				decisionWrite <- json.NewEncoder(inputW).Encode(decisionLine{
					ConfirmID: id, Decision: "allow",
				})
			}(secondID)
		case "confirm_resolved":
			secondResolved = event.ConfirmID == secondID
		case "message":
			sawAccept = strings.Contains(event.Text, "decision=accept")
		case "result":
			secondResult = true
		}
	}
	if err := <-secondWrite; err != nil {
		t.Fatal(err)
	}
	if err := <-decisionWrite; err != nil {
		t.Fatal(err)
	}
	waitForApprovalRemoval(t, secondID)
	if secondID == "" || !secondResolved || !sawAccept {
		t.Fatalf("in-pane decision lifecycle: id=%q resolved=%v accepted=%v", secondID, secondResolved, sawAccept)
	}

	_ = inputW.Close()
	for {
		var event ChatEvent
		if dec.Decode(&event) != nil {
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func waitForApprovalEntry(t *testing.T, id string) approvals.Entry {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		entry, ok, err := approvals.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return entry
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("approval %q never reached shared registry", id)
	return approvals.Entry{}
}

func waitForApprovalRemoval(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, ok, err := approvals.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("resolved approval %q remained in shared registry", id)
}

func deliverProviderDecision(t *testing.T, entry approvals.Entry, decision string) {
	t.Helper()
	if !attemptProviderDecision(t, entry, decision, entry.Nonce) {
		t.Fatal("provider bridge refused authenticated decision")
	}
}

func attemptProviderDecision(t *testing.T, entry approvals.Entry, decision, nonce string) bool {
	t.Helper()
	conn, err := net.DialTimeout("unix", entry.Socket, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	request := map[string]string{
		"type": "decision", "id": entry.ID, "decision": decision, "nonce": nonce,
		"source": "web_api",
	}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		t.Fatal(err)
	}
	var ack struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(conn).Decode(&ack); err != nil {
		t.Fatalf("provider approval ack = %+v, %v", ack, err)
	}
	return ack.OK
}
func TestCodexApprovalModeBoundary(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if !CodexApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) {
		t.Fatal("watched default disabled")
	}
	if !CodexApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyGuarded}) {
		t.Fatal("guarded disabled")
	}
	// CORRECTED 2026-10-13 (owner report: "mid-turn steering isn't working for
	// codex"): CodexApprovalEnabled gates BOTH whether a card can show AND
	// whether the watched/steerable transport is used at all -- those are
	// different questions, and full auto answering "no cards" does not mean
	// "no watched transport". Full now reaches the watched transport (so
	// ActiveSteering works), same as Guarded; codexGuardedAllows' fullAuto
	// branch is the separate, finer-grained guarantee that doing so adds zero
	// new prompts (TestCodexGuardedAllowsFullAutoApprovesWithoutPrompting).
	if !CodexApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}) {
		t.Fatal("full auto lost the watched transport (and therefore ActiveSteering)")
	}
	// Standard is the one tier that correctly stays on the unwatched
	// transport under bypassPermissions: it has no scoped auto-approve path
	// at all (codexGuardedAllows requires isBypassTier() or fullAuto), so
	// turning the watched transport on for it would show a wave of brand-new
	// prompts that never existed on the native danger-full-access sandbox.
	if CodexApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyStandard}) {
		t.Fatal("standard bypass gained the watched transport (would add new prompts)")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if CodexApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) {
		t.Fatal("unattended gained permission gate")
	}
}

// TestCodexGuardedAllowsFullAutoApprovesWithoutPrompting is the companion
// guarantee TestCodexApprovalModeBoundary's full-auto case depends on: now
// that AutonomyFull reaches the watched transport, this proves it still adds
// ZERO new prompts -- every request class (plain, hard-floor-shaped, and a
// native sandbox expansion) auto-accepts, exactly like the pre-fix unwatched
// exec transport's danger-full-access sandbox did. An explicit policy "ask"
// rule, by contrast, must still win even under full auto (never a silent
// escalation past the user's own standing rule).
func TestCodexGuardedAllowsFullAutoApprovesWithoutPrompting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: t.TempDir()}
	actions := []policy.GrantAction{{Kind: "command", Resource: "rm -rf /tmp/whatever"}}
	if !codexGuardedAllows(opts, "Bash", "rm -rf /tmp/whatever", actions, false) {
		t.Fatal("full auto did not auto-approve a hard-floor-shaped command")
	}
	// Since 2026-12-09 a native expansion is auto-approved only with the
	// owner's explicit lift; the watched handler declines it for a sandboxed Full thread, no card.
	if codexGuardedAllows(opts, "Bash", "curl https://example.com", actions, true /* expanded: native network amendment */) {
		t.Fatal("full auto without the lift auto-approved a native sandbox/network expansion")
	}
	writeCodexSandboxLift(t)
	if !codexGuardedAllows(opts, "Bash", "curl https://example.com", actions, true) {
		t.Fatal("full auto with the explicit lift did not auto-approve a native expansion")
	}
	if unattended := opts; true {
		unattended.Unattended = true
		if codexGuardedAllows(unattended, "Bash", "curl https://example.com", actions, true) {
			t.Fatal("an unattended Full turn honored the lift for a native expansion")
		}
	}
	// Guarded (not Full) must still deny the same expansion -- proves the
	// fullAuto branch didn't accidentally loosen the existing tier.
	guarded := opts
	guarded.Autonomy = AutonomyGuarded
	if codexGuardedAllows(guarded, "Bash", "curl https://example.com", actions, true) {
		t.Fatal("guarded auto-approved a native sandbox/network expansion; fullAuto leaked into the guarded path")
	}
}

// TestCodexGuardedAllowsFullAutoKeepsTheProtectedFloor: Full keeps the former
// hard-floor entries enforced (Mission m-f3cedb8a) -- a real entry (ssh) does
// not auto-approve -- until the OWNER lifts it in their own policy.
func TestCodexGuardedAllowsFullAutoKeepsTheProtectedFloor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	policy.UnpinGlobal()
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: t.TempDir()}
	actions := []policy.GrantAction{{Kind: "command", Resource: "ssh user@example.com"}}
	if codexGuardedAllows(opts, "Bash", "ssh user@example.com", actions, false) {
		t.Fatal("full auto approved a protected floor command (ssh) without an owner lift")
	}
	if err := os.MkdirAll(filepath.Dir(policy.GlobalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policy.GlobalPath(), []byte("unsafe_allow = [\"ssh\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !codexGuardedAllows(opts, "Bash", "ssh user@example.com", actions, false) {
		t.Fatal("full auto did not honor the owner's ssh lift")
	}
	guarded := opts
	guarded.Autonomy = AutonomyGuarded
	if codexGuardedAllows(guarded, "Bash", "ssh user@example.com", actions, false) {
		t.Fatal("guarded auto-approved a lifted floor command through the guarded path")
	}
}

// TestCodexGuardedAllowsFullAutoApprovesEmptyActionsOutOfProject is the unit
// half of audit finding 1: policy.GrantCommand/GrantFiles return (nil, err)
// -- actions discarded to empty by the call site -- for ANY path outside
// opts.WorkingDir (policy.LocalResource's "outside-project access requires a
// one-time approval"). Before the fix, codexGuardedAllows returned false
// unconditionally on len(actions)==0, even under fullAuto, so an
// out-of-project command fell through to an approval card -- a silent new
// prompt under the one tier that promises none.
func TestCodexGuardedAllowsFullAutoApprovesEmptyActionsOutOfProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: t.TempDir()}
	if !codexGuardedAllows(opts, "Bash", "git push origin main", nil, false) {
		t.Fatal("full auto did not auto-approve an out-of-project command (empty actions)")
	}
	// Guarded (not Full) must still refuse: it has nothing concrete to scope
	// its narrower allowlist against.
	guarded := opts
	guarded.Autonomy = AutonomyGuarded
	if codexGuardedAllows(guarded, "Bash", "git push origin main", nil, false) {
		t.Fatal("guarded auto-approved with empty actions; fullAuto's empty-actions exemption leaked into the guarded path")
	}
}

// TestCodexApprovalFullAutoAcceptsOutOfProjectCommandWithoutACard is the
// end-to-end half of finding 1, through the REAL runCodexApprovalTurn call
// site rather than codexGuardedAllows in isolation (the pre-fix test's own
// blind spot, per the audit: "None of the tests covers an out-of-project
// path"). The fixture's default command approval already uses cwd=/fixture,
// which is never inside a t.TempDir() WorkingDir.
func TestCodexApprovalFullAutoAcceptsOutOfProjectCommandWithoutACard(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
	var events []ChatEvent
	sid, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "allow", func(e ChatEvent) {
		events = append(events, e)
	})
	if err != nil || sid != "owned-thread" {
		t.Fatalf("sid=%q err=%v events=%+v", sid, err, events)
	}
	joined := ""
	noticedFullAutonomyAllow := false
	for _, e := range events {
		joined += e.Text + " " + e.Event + "\n"
		if e.Event == "confirm" {
			t.Fatalf("Full autonomy showed an approval card for an out-of-project command: %+v", events)
		}
		if e.Event == "notice" && (strings.Contains(e.Text, "Full autonomy auto-approved") || strings.Contains(e.Text, "Allowed this request by Full autonomy")) {
			noticedFullAutonomyAllow = true
		}
	}
	if !strings.Contains(joined, "decision=accept") {
		t.Fatalf("turn did not auto-accept: %s", joined)
	}
	if noticedFullAutonomyAllow {
		t.Fatalf("Full autonomy emitted a count or per-request allow notice: %s", joined)
	}
	interactionevents.FlushApprovalJournal()
	evidence, _ := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	foundFullAutonomy := false
	for _, e := range evidence {
		if e.Stage == "resolved" && e.Outcome == "allow" {
			foundFullAutonomy = true
		}
	}
	if !foundFullAutonomy {
		t.Fatalf("no resolved/allow evidence recorded: %+v", evidence)
	}
}

// TestCodexApprovalFullAutoWideningNeedsTheLift: a sandboxed Full thread
// must not widen its own sandbox (Opus review 2026-12-09,
// blocking 1). A lasting root grant (GrantRoot) and a network expansion
// (networkApprovalContext) are auto-accepted only while the owner's explicit
// lift is on; without it both are declined with a one-line reason and no
// card (owner 2026-12-09: no built-in cards outside Ask mode). Guarded
// refuses the root grant as before.
func TestCodexApprovalFullAutoWideningNeedsTheLift(t *testing.T) {
	codexApprovalFixture(t)
	for _, tc := range []struct {
		name       string
		autonomy   AutonomyTier
		lift       bool
		prompt     string
		want       string // "accept", "decline" or "widen-declined" (no card either way)
		approveAll bool
	}{
		{"full-grantroot", AutonomyFull, false, "file-grantroot", "decline", false},
		{"full-lifted-grantroot", AutonomyFull, true, "file-grantroot", "accept", false},
		{"guarded-grantroot", AutonomyGuarded, false, "file-grantroot", "decline", false},
		{"full-network", AutonomyFull, false, "network-expansion", "widen-declined", false},
		{"full-lifted-network", AutonomyFull, true, "network-expansion", "accept", false},
		// Approve-all must not accept a widening before the decline runs
		// (second review, 2026-12-09).
		{"full-approveall-network", AutonomyFull, false, "network-expansion", "widen-declined", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pol := filepath.Join(os.Getenv("COMMANDEM_HOME"), "policy.toml")
			_ = os.Remove(pol)
			if tc.lift {
				writeCodexSandboxLift(t)
				defer os.Remove(pol)
				t.Setenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS", "1")
			} else if tc.autonomy == AutonomyFull {
				t.Setenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS", "")
				t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			root := t.TempDir()
			t.Setenv("COMMANDEM_TEST_FIXTURE_CWD", root)
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{WorkingDir: root, Mode: "bypassPermissions", Autonomy: tc.autonomy, InteractiveApproval: true, approvalDecisions: decisions, ApproveAll: tc.approveAll}
			var joined string
			sid, err := runCodexApprovalTurn(ctx, opts, "owned-thread", tc.prompt, func(e ChatEvent) {
				joined += e.Event + " " + e.Text + "\n"
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
				}
			})
			if err != nil || sid != "owned-thread" {
				t.Fatalf("sid=%q err=%v\n%s", sid, err, joined)
			}
			carded := strings.Contains(joined, "confirm ")
			switch tc.want {
			case "accept":
				if carded || !strings.Contains(joined, "decision=accept") {
					t.Fatalf("lifted Full did not auto-accept the widening request:\n%s", joined)
				}
				if strings.Contains(joined, "Full autonomy auto-approved") || strings.Contains(joined, "Allowed this request by Full autonomy") {
					t.Fatalf("lifted Full showed a per-request allow notice:\n%s", joined)
				}
			case "decline":
				if carded || !strings.Contains(joined, "decision=decline") || !(strings.Contains(joined, "lasting root grant") || strings.Contains(joined, "asked to widen its sandbox")) {
					t.Fatalf("a lasting root grant was not declined:\n%s", joined)
				}
			case "widen-declined":
				if carded || !strings.Contains(joined, "decision=decline") || !strings.Contains(joined, "asked to widen its sandbox") {
					t.Fatalf("a sandboxed Full thread's widening request was not declined without a card:\n%s", joined)
				}
			}
		})
	}
}

func TestCodexApprovalTimeoutDenies(t *testing.T) {
	codexApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var answer string
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalTimeout: time.Millisecond}, "owned-thread", "timeout", func(e ChatEvent) {
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || answer != "decision=decline" {
		t.Fatalf("timeout result %q %v", answer, err)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[2].Stage != "expired" || evidence[2].Outcome != "timeout" || evidence[2].Source != "timeout" {
		t.Fatalf("Codex timeout evidence=%+v stats=%+v", evidence, stats)
	}
}

// TestCodexApprovalFullAutoUsesUntrustedApprovals: under Full the watched
// app-server turn asks "untrusted", so commands route through the request
// handler where the owner's deny rules apply. Since the 2026-12-05 sandbox
// decision Full keeps workspace-write unless the owner lifted the sandbox
// explicitly (TestCodexFullAutoKeepsSandboxWithoutExplicitLift). Every other
// tier keeps on-request + workspace-write.
func TestCodexApprovalFullAutoUsesUntrustedApprovals(t *testing.T) {
	codexApprovalFixture(t)
	for _, tc := range []struct {
		name     string
		autonomy AutonomyTier
		full     bool
	}{
		{"full", AutonomyFull, true},
		{"guarded", AutonomyGuarded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.full {
				t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: tc.autonomy, InteractiveApproval: true}
			sid, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "summary-only", func(ChatEvent) {})
			if err != nil || sid != "owned-thread" {
				t.Fatalf("%s: codex was started with the wrong sandbox/approval policy (fixture rejected it): sid=%q err=%v", tc.name, sid, err)
			}
		})
	}
}

// TestCodexApprovalDeniesShellWrappedCommandUnderFull pins the 2026-10-13
// live finding: under Full a real codex sent `/bin/zsh -lc 'touch
// denied-marker x'`, the deny rule "touch denied-marker" was tested against
// that literal string only, and the command ran. The wrapped command must be
// declined under Full and Guarded alike, with no card.
func TestCodexApprovalDeniesShellWrappedCommandUnderFull(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	if err := os.MkdirAll(os.Getenv("COMMANDEM_HOME"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "policy.toml"), []byte("deny = [\"Bash(touch denied-marker:*)\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		autonomy AutonomyTier
	}{
		{"full", AutonomyFull},
		{"guarded", AutonomyGuarded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.autonomy == AutonomyFull {
				t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: tc.autonomy, InteractiveApproval: true}
			var joined string
			if _, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "wrapped-deny", func(e ChatEvent) {
				joined += e.Event + " " + e.Text + "\n"
			}); err != nil {
				t.Fatalf("turn failed: %v\n%s", err, joined)
			}
			if strings.Contains(joined, "confirm ") {
				t.Fatalf("a denied command produced an approval card:\n%s", joined)
			}
			if !strings.Contains(joined, "decision=decline") || !strings.Contains(joined, "explicit project/global policy rule") {
				t.Fatalf("wrapped deny-rule command was not declined by policy:\n%s", joined)
			}
		})
	}
}

func TestCodexDenyCandidatesUnwrapsShells(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{`/bin/zsh -lc 'touch denied-marker x'`, []string{"touch denied-marker x"}},
		{`bash -c "git push origin main"`, []string{"git push origin main"}},
		{`sh -c 'cd sub && curl https://x'`, []string{"cd sub", "curl https://x"}},
		{`/bin/zsh -lc 'echo '\''hi'\'''`, []string{"echo 'hi'"}},
		{"ls -la", []string{"ls -la"}},
	} {
		got := codexDenyCandidates(tc.in)
		found := map[string]bool{}
		for _, g := range got {
			found[g] = true
		}
		for _, w := range tc.want {
			if !found[w] {
				t.Errorf("codexDenyCandidates(%q) = %q, missing %q", tc.in, got, w)
			}
		}
	}
	if _, ok := unwrapShellCommand("python3 -c 'print(1)'"); ok {
		t.Error("only sh/bash/zsh wrappers are unwrapped")
	}
}

// TestCodexApprovalSubAgentRequestsUnderFull pins the 2026-10-13 sub-agent
// regression: with Full asking "untrusted", every command a codex sub-agent
// runs arrives on a foreign thread id, and the handler declined all of them
// (even pwd). Under Full a sub-agent read is accepted with no card and a
// deny-rule command is still declined; Guarded keeps declining foreign-thread
// requests, unchanged.
func TestCodexApprovalSubAgentRequestsUnderFull(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	if err := os.MkdirAll(os.Getenv("COMMANDEM_HOME"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "policy.toml"), []byte("deny = [\"Bash(touch denied-marker:*)\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		autonomy AutonomyTier
		input    string
		want     string
	}{
		{"full-read", AutonomyFull, "child-read", "decision=accept"},
		{"full-deny", AutonomyFull, "child-deny", "decision=decline"},
		{"guarded-read", AutonomyGuarded, "child-read", "decision=decline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.autonomy == AutonomyFull {
				t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: tc.autonomy, InteractiveApproval: true}
			var joined string
			if _, err := runCodexApprovalTurn(ctx, opts, "owned-thread", tc.input, func(e ChatEvent) {
				joined += e.Event + " " + e.Text + "\n"
			}); err != nil {
				t.Fatalf("turn failed: %v\n%s", err, joined)
			}
			if strings.Contains(joined, "confirm ") {
				t.Fatalf("a sub-agent request produced an approval card:\n%s", joined)
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("want %s:\n%s", tc.want, joined)
			}
		})
	}
}

// TestCodexFullAutoOmitsCountAndPerRequestNotices pins the owner request
// (2026-10-26): remove the Full autonomy count banner as well as the already
// suppressed per-request allow notices. Existing approval journal evidence
// remains the history source; the accepted action is not changed.
func TestCodexFullAutoOmitsCountAndPerRequestNotices(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
	var notices []string
	if _, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "allow", func(e ChatEvent) {
		if e.Event == "notice" {
			notices = append(notices, e.Text)
		}
	}); err != nil {
		t.Fatalf("turn failed: %v", err)
	}
	for _, n := range notices {
		if strings.Contains(n, "Allowed this request") {
			t.Fatalf("per-request allow notice still emitted: %q (all: %q)", n, notices)
		}
		if strings.Contains(n, "Full autonomy auto-approved") {
			t.Fatalf("Full autonomy count notice still emitted: %q (all: %q)", n, notices)
		}
	}
}
