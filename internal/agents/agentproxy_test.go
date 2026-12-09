package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestCaptureInteractiveContextUsesStableCommandemOwner(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	opts := ChatOpts{Project: "P", Account: "work", Model: "fixture",
		approvalConversation: "conversation-stable"}
	captureInteractiveContext(opts, "codex", "ship it", "provider-session", 2)
	m, _, err := contextmanifest.Read("conversation-stable", 2)
	if err != nil {
		t.Fatal(err)
	}
	if m.RunID != "conversation-stable" || m.SessionID != "provider-session" {
		t.Fatalf("manifest identity = run %q session %q", m.RunID, m.SessionID)
	}
}

func TestCaptureDeniedContextRecordsBoundaryWithoutRetainingPrompt(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	opts := ChatOpts{Project: "P", Account: "work", Model: "fixture",
		approvalConversation: "conversation-denied"}
	captureDeniedContext(opts, "codex", opts.approvalConversation, ResumeLatest, "private payload", 1)
	m, path, err := contextmanifest.Read("conversation-denied", 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private payload") || m.SessionID != "" || len(m.Entries) != 1 ||
		m.Entries[0].State != "considered" || m.Entries[0].Permission != "denied" ||
		m.Entries[0].Exclusion != "denied" || m.Entries[0].Content != "" ||
		len(m.Limits) != 1 || m.Limits[0].Code != "privacy_gate_blocked" {
		t.Fatalf("denied manifest = %+v", m)
	}
}

func TestSessionHandoffRecorderWritesOnceAfterDestinationExists(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	recorder := newSessionHandoffRecorder(ChatOpts{
		Project: "P", HandoffFromSession: "claude-parent", HandoffFromAgent: "claude",
	}, "codex")
	recorder.record("codex-child")
	recorder.record("later-child")

	got, err := sessiongraph.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("recorded handoffs = %d, want 1: %+v", len(got), got)
	}
	b := got[0]
	if b.Project != "P" || b.Parent != "claude-parent" || b.Child != "codex-child" ||
		b.Kind != "handoff" || b.ParentSource != "claude" || b.ChildSource != "codex" {
		t.Fatalf("handoff = %+v", b)
	}
}

func TestSessionRoadmapRecorderPairsSuccessfulTurnsInOrder(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	r := newSessionRoadmapRecorder("P", "claude", "work")
	r.enqueue("P#1")
	r.enqueue("P#2")
	r.complete("failed-session", false)
	r.complete("successful-session", true)

	got, err := sessiongraph.LoadAnchors()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Session != "successful-session" || got[0].MissionRef != "P#2" || got[0].Account != "work" {
		t.Fatalf("roadmap turn pairing = %+v", got)
	}
}

func TestCodexFailureDiagnosticSurvivesExitOne(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, event := range []string{
		`{"type":"error","message":"You've hit your usage limit. No credits remaining; resets at 01:30."}`,
		`{"type":"turn.failed","error":{"message":"You've hit your usage limit. No credits remaining; resets at 01:30."}}`,
	} {
		bin := filepath.Join(t.TempDir(), "codex-fixture")
		// No stderr: the provider diagnostic exists ONLY in the JSON stream.
		if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat <<'EVENT'\n"+event+"\nEVENT\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_CODEX_BIN", bin)
		_, err := runAgentTurn(context.Background(), codexAgent{}, ChatOpts{WorkingDir: t.TempDir(), Project: "capacity-fixture"}, "", "probe", func(ChatEvent) {})
		if err == nil || !strings.Contains(err.Error(), "No credits remaining") || !strings.Contains(err.Error(), "01:30") {
			t.Fatalf("lost provider diagnostic: %v", err)
		}
	}
}

func TestAgentTurnWaitsForSameProjectProviderHandoff(t *testing.T) {
	now := time.Now().UTC()
	attempts := 0
	waits := 0
	var notices []ChatEvent
	released := false
	release, err := acquireAgentTurnSlotWith(t.Context(), "antigravity",
		func() (func(), error) {
			attempts++
			if attempts == 1 {
				return nil, &ErrBusy{
					Project: "Commandem", Limit: 2, Task: "chat", Since: now,
					Active: []BusyRun{
						{Task: "chat", Since: now},
						{Task: "chat:codex", Since: now},
					},
				}
			}
			return func() { released = true }, nil
		},
		func(context.Context) bool { waits++; return true },
		func(e ChatEvent) { notices = append(notices, e) })
	if err != nil {
		t.Fatalf("short same-project handoff should recover: %v", err)
	}
	if attempts != 2 || waits != 1 {
		t.Fatalf("handoff attempts=%d waits=%d, want 2/1", attempts, waits)
	}
	if len(notices) != 1 || notices[0].Event != "notice" ||
		!strings.Contains(notices[0].Text, "release its slot") {
		t.Fatalf("handoff notice = %+v", notices)
	}
	release()
	if !released {
		t.Fatal("successful handoff release was not returned")
	}
}

// Real codex-cli 0.135 `exec --json` output lines (captured; see the multi-agent
// proxy memory). The adapter must map these to the shared ChatEvent protocol.
func TestCodexMapEvent(t *testing.T) {
	now := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	a := codexAgent{}

	// thread.started -> no visible event, returns the session id to resume.
	evts, sid := a.MapEvent([]byte(`{"type":"thread.started","thread_id":"019f4a46-e6ca-7620-9c65-67e504f10a4f"}`), now)
	if len(evts) != 0 || sid != "019f4a46-e6ca-7620-9c65-67e504f10a4f" {
		t.Fatalf("thread.started: events=%d sid=%q, want 0 events + the thread id", len(evts), sid)
	}

	// turn.started -> nothing.
	if evts, _ := a.MapEvent([]byte(`{"type":"turn.started"}`), now); len(evts) != 0 {
		t.Errorf("turn.started: got %d events, want 0", len(evts))
	}

	// item.completed / agent_message -> an assistant message.
	evts, _ = a.MapEvent([]byte(`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"pong"}}`), now)
	if len(evts) != 1 || evts[0].Event != "message" || evts[0].Role != "assistant" || evts[0].Text != "pong" {
		t.Fatalf("agent_message mapped wrong: %+v", evts)
	}

	// turn.completed -> a result carrying the token usage.
	evts, _ = a.MapEvent([]byte(`{"type":"turn.completed","usage":{"input_tokens":12357,"cached_input_tokens":9600,"output_tokens":5,"reasoning_output_tokens":0}}`), now)
	if len(evts) != 1 || evts[0].Event != "result" || evts[0].PromptTokens != 12357 || evts[0].OutputTokens != 5 {
		t.Fatalf("turn.completed mapped wrong: %+v", evts)
	}

	// An unknown item type still surfaces as a tool row (nothing dropped).
	evts, _ = a.MapEvent([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"go test ./..."}}`), now)
	if len(evts) != 1 || evts[0].Event != "tool" || evts[0].Tool != "command_execution" || evts[0].ToolInput != "go test ./..." {
		t.Fatalf("command_execution mapped wrong: %+v", evts)
	}

	// A malformed line degrades to nothing, never a panic.
	if evts, _ := a.MapEvent([]byte(`{not json`), now); len(evts) != 0 {
		t.Errorf("malformed line: got %d events, want 0", len(evts))
	}
}

func TestCodexModelOverrideOnFirstAndResumedTurns(t *testing.T) {
	for _, resume := range []string{"", "thread-1"} {
		cmd := (codexAgent{}).Command(t.Context(), "/repo", resume, "hello", "test-model", "default", "")
		if !hasSeq(cmd.Args, "-m", "test-model") {
			t.Fatalf("resume=%q: selected model lost: %v", resume, cmd.Args)
		}
		if resume != "" && contains(cmd.Args, "-s") {
			t.Fatal("resume does not accept the exec-only -s flag")
		}
	}
}

func TestCodexCommandShape(t *testing.T) {
	// The harness may grant toolchain caches. Start with no operator extras
	// for the primary/linked assertions; exercise explicit grants below.
	t.Setenv(CodexWritableRootsEnv, "")
	a := codexAgent{}
	// Default mode => the FLOOR: workspace-write sandbox (edits+commit, network
	// blocked), NOT danger-full-access -- the guardrail-parity default.
	first := a.Command(t.Context(), "/repo", "", "do the thing", "", "", "")
	args := first.Args
	if !hasSeq(args, "exec", "--json") || !contains(args, "workspace-write") || contains(args, "danger-full-access") || args[len(args)-1] != "do the thing" {
		t.Errorf("default must be the workspace-write floor, got: %v", args)
	}
	if first.Dir != "/repo" {
		t.Errorf("cmd.Dir = %q, want /repo", first.Dir)
	}
	// plan mode => read-only.
	plan := a.Command(t.Context(), "/repo", "", "look only", "", "plan", "")
	if !contains(plan.Args, "read-only") || contains(plan.Args, "danger-full-access") {
		t.Errorf("plan mode must run read-only, got: %v", plan.Args)
	}
	// bypassPermissions keeps workspace-write unless the owner's explicit
	// lift is on (owner decision 2026-12-05); with it, danger-full-access.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	full := a.Command(t.Context(), "/repo", "", "everything", "", "bypassPermissions", "")
	if contains(full.Args, "danger-full-access") || !contains(full.Args, "workspace-write") {
		t.Errorf("bypassPermissions without the lift must keep workspace-write, got: %v", full.Args)
	}
	writeCodexSandboxLift(t)
	lifted := a.Command(t.Context(), "/repo", "", "everything", "", "bypassPermissions", "")
	if !contains(lifted.Args, "danger-full-access") {
		t.Errorf("bypassPermissions with the explicit lift must use danger-full-access, got: %v", lifted.Args)
	}
	// Resume uses the config override for sandbox policy (-s is exec-only).
	res := a.Command(t.Context(), "/repo", "sess-1", "keep going", "", "", "")
	if !hasSeq(res.Args, "exec", "resume", "--json") || !contains(res.Args, "sess-1") {
		t.Errorf("resume args wrong: %v", res.Args)
	}
	if contains(res.Args, "-s") || contains(res.Args, "danger-full-access") {
		t.Errorf("resume must not carry -s/sandbox (exec-only): %v", res.Args)
	}
	// The prompt is arbitrary text and MUST sit after a "--" terminator: the
	// seeded autopilot prompt opens with "--- PROJECT STATE ---", which codex
	// rejected as an unexpected flag (the first codex autopilot run, 2026-09-17).
	dash := a.Command(t.Context(), "/repo", "", "--- PROJECT STATE ---\ngo", "", "", "")
	if n := len(dash.Args); dash.Args[n-2] != "--" || dash.Args[n-1] != "--- PROJECT STATE ---\ngo" {
		t.Errorf("first turn must pass the prompt after --: %v", dash.Args)
	}
	// A LINKED worktree (workbench / --worktree) keeps its git metadata in the
	// primary repo, outside codex's workspace-write sandbox: the adapter must
	// grant that common dir as a writable root or `git commit` is denied (the
	// AUTOPILOT_BLOCKED stop of 2026-09-17). A primary checkout gets no grant.
	primary := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run(primary, "init", "-q")
	run(primary, "commit", "-q", "--allow-empty", "-m", "base")
	linked := filepath.Join(t.TempDir(), "wt")
	run(primary, "worktree", "add", "-q", "-b", "agent/x", linked)
	if got := codexWritableRootsArg(primary); got != nil {
		t.Errorf("primary checkout must get no writable-roots grant, got %v", got)
	}
	got := codexWritableRootsArg(linked)
	if len(got) != 2 || got[0] != "-c" || !strings.HasPrefix(got[1], "sandbox_workspace_write.writable_roots=[") {
		t.Errorf("linked worktree must grant its git dirs, got %v", got)
	}
	// NARROW grant: this worktree's own gitdir + objects + refs/heads, never the
	// whole common .git (config/hooks/other worktrees' gitdirs stay read-only).
	if len(got) == 2 {
		realPrimary, _ := filepath.EvalSymlinks(primary)
		for _, must := range []string{
			filepath.Join(realPrimary, ".git", "worktrees", "wt"),
			filepath.Join(realPrimary, ".git", "objects"),
			filepath.Join(realPrimary, ".git", "refs", "heads"),
		} {
			if !strings.Contains(got[1], fmt.Sprintf("%q", must)) {
				t.Errorf("grant must name %s: %s", must, got[1])
			}
		}
		if strings.Contains(got[1], fmt.Sprintf("%q", filepath.Join(realPrimary, ".git"))) {
			t.Errorf("grant must not name the whole common .git dir: %s", got[1])
		}
	}
	wt := a.Command(t.Context(), linked, "", "go", "", "", "")
	if !contains(wt.Args, got[1]) {
		t.Errorf("workspace-write turn in a linked worktree must carry the grant: %v", wt.Args)
	}
	// Operator-granted extra roots (tool caches outside the workspace) ride the
	// same option; a primary checkout with extras gets only the extras.
	t.Setenv(CodexWritableRootsEnv, "/tmp/gocache:/tmp/other")
	extra := codexWritableRootsArg(primary)
	if len(extra) != 2 || !strings.Contains(extra[1], `"/tmp/gocache","/tmp/other"`) || strings.Contains(extra[1], ".git") {
		t.Errorf("primary + extras must grant exactly the extras: %v", extra)
	}
	both := codexWritableRootsArg(linked)
	if len(both) != 2 || !strings.Contains(both[1], "refs") || !strings.Contains(both[1], `"/tmp/gocache"`) {
		t.Errorf("linked + extras must grant the git dir AND the extras: %v", both)
	}
	t.Setenv(CodexWritableRootsEnv, "")
	ro := a.Command(t.Context(), linked, "", "look", "", "plan", "")
	if contains(ro.Args, got[1]) {
		t.Errorf("read-only turn must not widen the sandbox: %v", ro.Args)
	}
	dres := a.Command(t.Context(), "/repo", "sess-1", "--- state ---", "", "", "")
	if n := len(dres.Args); dres.Args[n-3] != "--" || dres.Args[n-2] != "sess-1" || dres.Args[n-1] != "--- state ---" {
		t.Errorf("resume must pass session id + prompt after --: %v", dres.Args)
	}
}

func TestCodexResumeCarriesCurrentSandbox(t *testing.T) {
	for _, mode := range []string{"plan", "default", "bypassPermissions"} {
		cmd := (codexAgent{}).Command(t.Context(), "/repo", "saved-thread", "continue", "", mode, "")
		if !hasSeq(cmd.Args, "-c", "sandbox_mode="+codexSandbox(capUnattendedMode(mode), "/repo")) {
			t.Fatalf("resumed mode %s was not propagated: %v", mode, cmd.Args)
		}
	}
}

func TestGeminiCommandShape(t *testing.T) {
	a := geminiAgent{}
	// Default mode => the FLOOR: sandbox (-s) + auto-approve within it, NOT bare
	// --yolo. stream-json, no model.
	def := a.Command(t.Context(), "/repo", "", "go", "", "", "")
	if !contains(def.Args, "-s") || !hasSeq(def.Args, "--approval-mode", "yolo") || !hasSeq(def.Args, "-o", "stream-json") || contains(def.Args, "-m") {
		t.Errorf("default gemini must be sandboxed floor, got: %v", def.Args)
	}
	plan := a.Command(t.Context(), "/repo", "", "look", "", "plan", "")
	if plan.Err != ErrGeminiPlanUnavailable {
		t.Errorf("Gemini Plan must refuse before spawn: %v", plan.Err)
	}
	// bypassPermissions => bare --yolo, NO sandbox (the full-access opt-out).
	full := a.Command(t.Context(), "/repo", "", "everything", "", "bypassPermissions", "")
	if !contains(full.Args, "--yolo") || contains(full.Args, "-s") {
		t.Errorf("bypassPermissions must be --yolo with no sandbox, got: %v", full.Args)
	}
	// Resume the exact owned session, independent of another recent session.
	res := a.Command(t.Context(), "/repo", "some-uuid", "more", "", "", "")
	if !hasSeq(res.Args, "--resume", "some-uuid") {
		t.Errorf("gemini resume must use the exact ID, got: %v", res.Args)
	}
	// The adapter maps GOOGLE_AI_STUDIO_API_KEY -> GEMINI_API_KEY without
	// overriding an explicit GEMINI_API_KEY.
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "studio-key")
	env := a.Command(t.Context(), "/repo", "", "go", "", "", "").Environ()
	if !containsPrefix(env, "GEMINI_API_KEY=studio-key") {
		t.Errorf("GOOGLE_AI_STUDIO_API_KEY not mapped to GEMINI_API_KEY: %v", filterEnv(env, "GEMINI_API_KEY"))
	}
}

// fakeAgent drives ChatViaAgent without a real CLI: its Command emits two
// canned JSONL lines via printf, and it records the resumeID it was given each
// turn so the test can assert resume threading.
type fakeAgent struct {
	seenResume []string
	commands   int
}

func (*fakeAgent) Name() string { return "fake" }
func (f *fakeAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	f.commands++
	f.seenResume = append(f.seenResume, resumeID)
	return exec.CommandContext(ctx, "printf", "%s", "MSG\nDONE\n")
}

func TestAgentPrivacyRefusalHappensBeforeCommandCreation(t *testing.T) {
	f := &fakeAgent{}
	secret := "AKIA" + strings.Repeat("8", 16)
	_, err := runAgentTurn(t.Context(), f, ChatOpts{Project: "fixture", WorkingDir: t.TempDir(), Unattended: true}, "", "token="+secret, func(ChatEvent) {})
	if err == nil || !strings.Contains(err.Error(), "privacy gate blocked launch") {
		t.Fatalf("expected privacy refusal, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("privacy refusal leaked the matched value")
	}
	if f.commands != 0 {
		t.Fatalf("provider command was created %d time(s) after refusal", f.commands)
	}
}

func TestResumePerTurnAgentsRefuseIncognitoWithoutVerifiedAdapter(t *testing.T) {
	f := &fakeAgent{}
	err := ChatViaAgent(t.Context(), f, ChatOpts{Project: "fixture", WorkingDir: t.TempDir(), Incognito: true}, strings.NewReader(""), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "incognito unavailable for fake") {
		t.Fatalf("expected explicit unsupported result, got %v", err)
	}
	if f.commands != 0 {
		t.Fatalf("unsupported Incognito provider created %d command(s)", f.commands)
	}
}
func (*fakeAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	switch string(line) {
	case "MSG":
		return []ChatEvent{{Event: "message", Role: "assistant", Text: "hi"}}, "S1"
	case "DONE":
		return []ChatEvent{{Event: "result"}}, "" // session stamped by the proxy
	}
	return nil, ""
}

func TestChatViaAgentLoop(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // the single-flight Acquire lock lives under HOME
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	f := &fakeAgent{}
	in := strings.NewReader("{\"text\":\"one\",\"roadmap_ref\":\"p#505\"}\n{\"text\":\"two\"}\n")
	var out strings.Builder
	if err := ChatViaAgent(context.Background(), f, ChatOpts{Project: "p", WorkingDir: t.TempDir()}, in, &out); err != nil {
		t.Fatalf("ChatViaAgent: %v", err)
	}

	var events []ChatEvent
	for _, ln := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var e ChatEvent
		if json.Unmarshal([]byte(ln), &e) == nil {
			events = append(events, e)
		}
	}
	if len(events) == 0 || events[0].Event != "hello" || events[0].Mode != "fake" {
		t.Fatalf("first event must be hello for the agent, got %+v", events)
	}
	// Each of the two turns emits a message + a result; the result carries the
	// session id the proxy stamped from MapEvent's returned "S1".
	var gotMsg, gotResultWithSession int
	for _, e := range events {
		if e.Event == "message" && e.Text == "hi" {
			gotMsg++
		}
		if e.Event == "result" && e.Session == "S1" {
			gotResultWithSession++
		}
	}
	if gotMsg != 2 || gotResultWithSession != 2 {
		t.Errorf("want 2 messages + 2 session-stamped results, got msg=%d result=%d", gotMsg, gotResultWithSession)
	}
	// Turn 1 starts fresh (resume ""); turn 2 resumes the captured session "S1".
	if len(f.seenResume) != 2 || f.seenResume[0] != "" || f.seenResume[1] != "S1" {
		t.Errorf("resume threading wrong: %v (want [\"\", \"S1\"])", f.seenResume)
	}
	anchors, err := sessiongraph.LoadAnchors()
	if err != nil {
		t.Fatal(err)
	}
	if len(anchors) != 1 || anchors[0].Project != "p" || anchors[0].Session != "S1" ||
		anchors[0].Source != "fake" || anchors[0].MissionRef != "p#505" {
		t.Fatalf("roadmap anchor = %+v", anchors)
	}
}

func TestGeminiKeyReady(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	if GeminiKeyReady() {
		t.Error("no key -> not ready")
	}
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "k")
	if !GeminiKeyReady() {
		t.Error("GOOGLE_AI_STUDIO_API_KEY should satisfy readiness")
	}
}

func containsPrefix(ss []string, p string) bool {
	for _, s := range ss {
		if s == p {
			return true
		}
	}
	return false
}

func filterEnv(ss []string, k string) []string {
	var out []string
	for _, s := range ss {
		if len(s) >= len(k) && s[:len(k)] == k {
			out = append(out, s)
		}
	}
	return out
}

func TestLookupTurnAgent(t *testing.T) {
	for _, name := range []string{"codex", "CODEX", "gemini", "Gemini"} {
		if _, ok := LookupTurnAgent(name); !ok {
			t.Errorf("%q should resolve (case-insensitive)", name)
		}
	}
	if _, ok := LookupTurnAgent("nope"); ok {
		t.Error("unknown agent should not resolve")
	}
}

// TestGeminiMapEvent covers the docs-grounded gemini stream-json schema
// (init/message/tool_use/tool_result/result), incl. the two lines really
// captured from gemini-cli 0.44 (init + user message).
func TestGeminiMapEvent(t *testing.T) {
	// A "result"/status:success event unconditionally calls
	// RecordGeminiQuotaObservation, which writes under the support dir.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	a := geminiAgent{}

	// init (REAL capture) -> session id, no visible event.
	evts, sid := a.MapEvent([]byte(`{"type":"init","timestamp":"t","session_id":"b64614bd-d7c1","model":"gemini-2.5-flash"}`), now)
	if len(evts) != 0 || sid != "b64614bd-d7c1" {
		t.Fatalf("init: events=%d sid=%q", len(evts), sid)
	}
	// user message (REAL capture) -> skipped (client already showed it).
	if evts, _ := a.MapEvent([]byte(`{"type":"message","role":"user","content":"hi"}`), now); len(evts) != 0 {
		t.Errorf("user message should be skipped, got %+v", evts)
	}
	// assistant delta -> a streaming delta.
	evts, _ = a.MapEvent([]byte(`{"type":"message","role":"assistant","content":"po","delta":true}`), now)
	if len(evts) != 1 || evts[0].Event != "delta" || evts[0].Text != "po" {
		t.Fatalf("assistant delta mapped wrong: %+v", evts)
	}
	// assistant non-delta -> a complete message.
	evts, _ = a.MapEvent([]byte(`{"type":"message","role":"assistant","content":"pong"}`), now)
	if len(evts) != 1 || evts[0].Event != "message" || evts[0].Text != "pong" {
		t.Fatalf("assistant message mapped wrong: %+v", evts)
	}
	// tool_use + tool_result.
	evts, _ = a.MapEvent([]byte(`{"type":"tool_use","tool_name":"Bash","tool_id":"b1","parameters":{"command":"ls"}}`), now)
	if len(evts) != 1 || evts[0].Event != "tool" || evts[0].Tool != "Bash" || evts[0].ToolID != "b1" {
		t.Fatalf("tool_use mapped wrong: %+v", evts)
	}
	evts, _ = a.MapEvent([]byte(`{"type":"tool_result","tool_id":"b1","status":"error","output":"boom"}`), now)
	if len(evts) != 1 || evts[0].Event != "tool_result" || !evts[0].ToolError || evts[0].Text != "boom" {
		t.Fatalf("tool_result mapped wrong: %+v", evts)
	}
	// result{stats} -> a result with tokens.
	evts, _ = a.MapEvent([]byte(`{"type":"result","status":"success","stats":{"input_tokens":50,"output_tokens":5,"total_tokens":55}}`), now)
	if len(evts) != 1 || evts[0].Event != "result" || evts[0].PromptTokens != 50 || evts[0].OutputTokens != 5 {
		t.Fatalf("result mapped wrong: %+v", evts)
	}
}

// TestGeminiMapEventRecordsIneligibleTierObservation pins the wiring that
// lets `commandem clis`/doctor surface a live "IneligibleTierError" (Google
// rejecting a consumer OAuth login for the CLI's free tier, observed
// 2026-10-13) without spending quota: both the bare "error" event and a
// non-success "result" event's error message flow into
// RecordGeminiIneligibleObservation, same as they already do for
// RecordGeminiQuotaObservation's 429 signal.
func TestGeminiMapEventRecordsIneligibleTierObservation(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
	a := geminiAgent{}

	if ineligible, _ := GeminiIneligibleObservation(); ineligible {
		t.Fatal("observation set before any error event was mapped")
	}

	a.MapEvent([]byte(`{"type":"error","message":"IneligibleTierError: account not eligible for this CLI's free tier","severity":"error"}`), now)
	ineligible, at := GeminiIneligibleObservation()
	if !ineligible || !at.Equal(now) {
		t.Fatalf("error event did not record the observation: ineligible=%v at=%v", ineligible, at)
	}
}

func hasSeq(ss []string, seq ...string) bool {
	for i := 0; i+len(seq) <= len(ss); i++ {
		ok := true
		for j, w := range seq {
			if ss[i+j] != w {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// TestCapUnattendedModeDeniesFullAccess pins the runtime-agnostic floor: an
// UNATTENDED codex/gemini run can never reach the sandbox-removing mode, so its
// kernel sandbox (the only floor those agents have) holds by construction.
func TestCapUnattendedModeDeniesFullAccess(t *testing.T) {
	cases := []struct {
		mode       string
		unattended bool
		want       string
	}{
		{"bypassPermissions", true, "acceptEdits"},        // capped: no human -> no full-access
		{"bypassPermissions", false, "bypassPermissions"}, // interactive human may opt in
		{"acceptEdits", true, "acceptEdits"},              // unchanged
		{"plan", true, "plan"},                            // unchanged
		{"", true, ""},                                    // unchanged
	}
	for _, c := range cases {
		if got := capUnattendedModeFor(c.mode, c.unattended); got != c.want {
			t.Errorf("capUnattendedModeFor(%q, %v) = %q, want %q", c.mode, c.unattended, got, c.want)
		}
	}
	// The cap keeps codex's kernel sandbox ON (network denied, writes confined),
	// never danger-full-access.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	writeCodexSandboxLift(t)
	if s := codexSandbox(capUnattendedModeFor("bypassPermissions", true), "/repo"); s != "workspace-write" {
		t.Errorf("unattended codex sandbox = %q, want workspace-write even with the lift (sandbox stays on)", s)
	}
	if s := codexSandbox(capUnattendedModeFor("bypassPermissions", false), "/repo"); s != "danger-full-access" {
		t.Errorf("interactive codex bypass with the explicit lift = %q, want danger-full-access", s)
	}
}

// TestEgressSandboxOptInDefaultOff pins the safe rollout: with the opt-in unset,
// the spawn is untouched (no sandbox, no proxy) -- so enabling the mechanism can
// never silently break existing unattended runs.
func TestEgressSandboxOptInDefaultOff(t *testing.T) {
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	name, args, env, closeFn, err := setupEgressSandbox(context.Background(), "claude", []string{"-p", "x"})
	defer closeFn()
	if err != nil || name != "claude" || len(args) != 2 || env != nil {
		t.Fatalf("opt-in off should be a no-op: name=%q args=%v env=%v err=%v", name, args, env, err)
	}
}

func TestEgressAllowedHostsIncludesAPIAndExtras(t *testing.T) {
	t.Setenv("COMMANDEM_EGRESS_ALLOW", "internal.corp, gw.example ")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	hosts := egressAllowedHosts()
	want := map[string]bool{"api.anthropic.com": false, "internal.corp": false, "gw.example": false}
	for _, h := range hosts {
		if _, ok := want[h]; ok {
			want[h] = true
		}
	}
	for h, seen := range want {
		if !seen {
			t.Errorf("allow-list missing %q (got %v)", h, hosts)
		}
	}
}

// TestGooseAgentRouting pins that --agent goose resolves to the goose adapter
// and builds a run/resume command pinned to the 1.51.0 contract (live-verified
// 2026-09-17; fixtures in testdata/goose_1.51.0).
func TestGooseAgentRouting(t *testing.T) {
	stubGooseVersion(t, "1.51.0\n")
	a, ok := LookupTurnAgent("goose")
	if !ok || a.Name() != "goose" {
		t.Fatalf("goose not routed: ok=%v name=%q", ok, a.Name())
	}
	fresh := a.Command(context.Background(), "/tmp", "", "hi", "", "acceptEdits", "")
	if fresh.Args[0] != "goose" || fresh.Args[1] != "run" {
		t.Errorf("fresh goose cmd = %v", fresh.Args)
	}
	// The stream never states a session id, so the adapter returns the --name
	// it chose on the terminal complete record; the proxy threads that into
	// --resume --name on the next turn (the resume handle comes from OUR side).
	var chosen string
	for i, x := range fresh.Args {
		if x == "--name" {
			chosen = fresh.Args[i+1]
		}
	}
	if !strings.HasPrefix(chosen, "commandem-") {
		t.Fatalf("fresh turn must name its session: %v", fresh.Args)
	}
	evs, sess := a.MapEvent([]byte(`{"type":"complete","total_tokens":3,"input_tokens":2,"output_tokens":1}`), time.Now())
	if len(evs) != 1 || evs[0].Event != "result" || sess != chosen {
		t.Errorf("complete must return the chosen name: evs=%v sess=%q want %q", evs, sess, chosen)
	}
	resume := a.Command(context.Background(), "/tmp", sess, "next", "", "acceptEdits", "")
	if !strings.Contains(strings.Join(resume.Args, " "), "--resume --name "+chosen) {
		t.Errorf("resume goose cmd must target the chosen session: %v", resume.Args)
	}
	if _, sess2 := a.MapEvent([]byte(`{"type":"complete"}`), time.Now()); sess2 != chosen {
		t.Errorf("resumed turn keeps the name: %q", sess2)
	}
}

// TestGeminiToolResultCapped pins audit #5: a gemini tool_result of many KB is
// bounded to toolResultCap Swift never sees the full multi-MB string (a
// read/IO cap is not a render cap). Codex/gemini share cappedToolText.
func TestGeminiToolResultCapped(t *testing.T) {
	huge := strings.Repeat("x", toolResultCap*4)
	line, _ := json.Marshal(map[string]any{
		"type": "tool_result", "tool_id": "t1", "output": huge, "status": "success",
	})
	evts, _ := geminiAgent{}.MapEvent(line, time.Now())
	if len(evts) != 1 || evts[0].Event != "tool_result" {
		t.Fatalf("expected one tool_result event, got %v", evts)
	}
	got := evts[0].Text
	if len(got) > toolResultCap+120 { // cap + the truncation trailer
		t.Errorf("tool_result text not capped: len=%d, want <= %d", len(got), toolResultCap+120)
	}
	if !strings.Contains(got, "truncated") {
		t.Errorf("capped tool_result missing truncation trailer: %q", got[max(0, len(got)-60):])
	}
	// A small result is untouched (no trailer).
	small, _ := json.Marshal(map[string]any{"type": "tool_result", "tool_id": "t2", "output": "ok", "status": "success"})
	evts2, _ := geminiAgent{}.MapEvent(small, time.Now())
	if len(evts2) != 1 || evts2[0].Text != "ok" {
		t.Errorf("small tool_result altered: %v", evts2)
	}
}

// TestGeminiLiveContract058 pins the gemini-cli event shapes captured from a
// REAL 0.58 turn on 2026-09-07 -- the first live verification of this adapter
// (the 0.44 attempt was blocked by a 429, so the mapping shipped docs-grounded
// but unconfirmed, a caveat CLAUDE.md recorded).
//
// The load-bearing observation: gemini emits assistant text ONLY as
// delta:true and NEVER sends the consolidated non-delta message that claude
// ends a turn with. The transcript cleared its stream buffer at `result`, so a
// gemini turn streamed its reply and then lost it. If a future gemini version
// starts sending a final message, TestGeminiTurnIsAllDeltas fails and the
// result-time salvage in CommandemChat must be revisited for double-posting.
func TestGeminiLiveContract058(t *testing.T) {
	// A "result"/status:success case below unconditionally calls
	// RecordGeminiQuotaObservation, which writes under the support dir.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now()
	cases := []struct {
		name string
		line string
		want func(t *testing.T, evs []ChatEvent, sid string)
	}{
		{"init carries the session id and paints nothing",
			`{"type":"init","timestamp":"2026-09-07T12:20:58.065Z","session_id":"0fe25e1d-1865-4310-97aa-33c617223ea5","model":"auto"}`,
			func(t *testing.T, evs []ChatEvent, sid string) {
				if len(evs) != 0 {
					t.Fatalf("init should emit no visible event, got %d", len(evs))
				}
				if sid != "0fe25e1d-1865-4310-97aa-33c617223ea5" {
					t.Fatalf("session id = %q", sid)
				}
			}},
		{"the echoed user turn is skipped",
			`{"type":"message","timestamp":"t","role":"user","content":"Reply with exactly: HELLO"}`,
			func(t *testing.T, evs []ChatEvent, _ string) {
				if len(evs) != 0 {
					t.Fatalf("user echo must not render, got %+v", evs)
				}
			}},
		{"assistant content arrives as a delta",
			`{"type":"message","timestamp":"t","role":"assistant","content":"HELLO","delta":true}`,
			func(t *testing.T, evs []ChatEvent, _ string) {
				if len(evs) != 1 || evs[0].Event != "delta" || evs[0].Text != "HELLO" {
					t.Fatalf("want one delta HELLO, got %+v", evs)
				}
			}},
		{"result carries 0.58's stats field names",
			`{"type":"result","timestamp":"t","status":"success","stats":{"total_tokens":12720,"input_tokens":11661,"output_tokens":36,"cached":0,"duration_ms":8447,"tool_calls":0}}`,
			func(t *testing.T, evs []ChatEvent, _ string) {
				if len(evs) != 1 || evs[0].Event != "result" {
					t.Fatalf("want one result, got %+v", evs)
				}
				if evs[0].PromptTokens != 11661 || evs[0].OutputTokens != 36 {
					t.Fatalf("stats mismapped: prompt=%d output=%d", evs[0].PromptTokens, evs[0].OutputTokens)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evs, sid := geminiAgent{}.MapEvent([]byte(tc.line), now)
			tc.want(t, evs, sid)
		})
	}
}

// TestGeminiTurnIsAllDeltas asserts the whole-turn shape: deltas, no
// consolidated assistant message. This is the premise the transcript's
// result-time stream salvage depends on.
func TestGeminiTurnIsAllDeltas(t *testing.T) {
	// The terminal "result"/status:success line unconditionally calls
	// RecordGeminiQuotaObservation, which writes under the support dir.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	turn := []string{
		`{"type":"init","session_id":"s","model":"auto"}`,
		`{"type":"message","role":"user","content":"Count from 1 to 12"}`,
		`{"type":"message","role":"assistant","content":"1\n2\n3\n","delta":true}`,
		`{"type":"message","role":"assistant","content":"4\n5\n","delta":true}`,
		`{"type":"result","status":"success","stats":{"input_tokens":10,"output_tokens":4}}`,
	}
	var deltas, msgs, results int
	for _, l := range turn {
		evs, _ := geminiAgent{}.MapEvent([]byte(l), time.Now())
		for _, e := range evs {
			switch e.Event {
			case "delta":
				deltas++
			case "message":
				msgs++
			case "result":
				results++
			}
		}
	}
	if deltas != 2 {
		t.Fatalf("want 2 deltas, got %d", deltas)
	}
	if results != 1 {
		t.Fatalf("want 1 result, got %d", results)
	}
	if msgs != 0 {
		t.Fatalf("gemini emitted %d consolidated message(s) -- the transcript's "+
			"result-time salvage may now double-post; re-check CommandemChat", msgs)
	}
}

// A model-switch client withholds its message until ready. Use live pipes,
// rather than prefilled stdin, so omitting ready reproduces the real deadlock.
func TestChatViaAgentReadyUnblocksModelSwitch(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, tc := range []struct{ name, model, resume string }{
		{"initial", "first-model", ""}, {"switched", "next-model", "S1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Private support dir per case: the "initial" turn leaves a kept chat
			// copy for S1 that the "switched" case must not replay.
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			input, send := io.Pipe()
			receive, output := io.Pipe()
			closePipes := func() { input.Close(); send.Close(); receive.Close(); output.Close() }
			defer closePipes()
			stopTimeout := context.AfterFunc(ctx, closePipes)
			defer stopTimeout()
			agent := &modelSwitchAgent{}
			workingDir := t.TempDir()
			done := make(chan error, 1)
			go func() {
				err := ChatViaAgent(ctx, agent, ChatOpts{Project: "fixture", WorkingDir: workingDir, Model: tc.model, ResumeID: tc.resume}, input, output)
				output.Close()
				done <- err
			}()
			decoder := json.NewDecoder(receive)
			for _, kind := range []string{"hello", "ready"} {
				var event ChatEvent
				if err := decoder.Decode(&event); err != nil {
					t.Fatalf("waiting for %s before sending queued message: %v", kind, err)
				}
				if event.Event != kind {
					t.Fatalf("got %q, want %q", event.Event, kind)
				}
			}
			if err := json.NewEncoder(send).Encode(map[string]string{"text": "queued message"}); err != nil {
				t.Fatal(err)
			}
			send.Close()
			var messages, results, sessions int
			for {
				var event ChatEvent
				err := decoder.Decode(&event)
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				switch event.Event {
				case "session":
					sessions++
					if event.Session != "S1" {
						t.Errorf("session event = %q", event.Session)
					}
				case "message":
					messages++
				case "result":
					results++
					if event.Session != "S1" {
						t.Errorf("session = %q", event.Session)
					}
				case "error":
					t.Errorf("proxy error: %s", event.Message)
				case "ready":
					t.Error("ready must occur once per proxy start")
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if messages != 1 || results != 1 || sessions != 1 {
				t.Fatalf("session/message/results = %d/%d/%d", sessions, messages, results)
			}
			if len(agent.seenModels) != 1 || agent.seenModels[0] != tc.model {
				t.Fatalf("model lost: %v", agent.seenModels)
			}
			if len(agent.seenResume) != 1 || agent.seenResume[0] != tc.resume {
				t.Fatalf("resume lost: %v", agent.seenResume)
			}
		})
	}
}

type modelSwitchAgent struct {
	fakeAgent
	seenModels []string
}

func (a *modelSwitchAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	a.seenModels = append(a.seenModels, model)
	return a.fakeAgent.Command(ctx, workingDir, resumeID, prompt, model, mode, "")
}

func TestGeminiErrorOutcomes(t *testing.T) {
	a := geminiAgent{}
	events, _ := a.MapEvent([]byte(`{"type":"result","status":"error","error":{"message":"quota exhausted"}}`), time.Now())
	if len(events) != 1 || events[0].Event != "error" || events[0].Message != "quota exhausted" {
		t.Fatalf("%+v", events)
	}
	events, _ = a.MapEvent([]byte(`{"type":"error","severity":"warning","message":"retrying"}`), time.Now())
	if len(events) != 1 || events[0].Event != "notice" {
		t.Fatalf("warning terminated turn: %+v", events)
	}
}

// rejectingAgent mirrors the real gemini adapter's shape for the owner-
// reported "resume missing transcript" bug (ledger item, mission m-681d24a6):
// the vendor CLI announces a provisional session id via an "init"-equivalent
// line (no visible event, sid returned), then the turn's own terminal line
// reports failure (e.g. gemini's `{"type":"result","status":"error"}`, which
// geminiAgent.MapEvent turns into an Event:"error" with sid ""). Gemini never
// archives a transcript for a session it rejected, so persisting that
// provisional id as "last chat session" orphans the resume pointer -- exactly
// the "saved Gemini ID exists in app preferences but is absent from scanned
// Gemini transcripts" evidence recorded against that mission.
type rejectingAgent struct{ fakeAgent }

func (*rejectingAgent) Name() string { return "rejecting" }
func (f *rejectingAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	f.commands++
	f.seenResume = append(f.seenResume, resumeID)
	return exec.CommandContext(ctx, "printf", "%s", "INIT\nFAIL\n")
}
func (*rejectingAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	switch string(line) {
	case "INIT":
		return nil, "provisional-only-id" // announced, never archived
	case "FAIL":
		return []ChatEvent{{Event: "error", Message: "turn rejected"}}, ""
	}
	return nil, ""
}

// TestChatViaAgentNeverPersistsAProvisionalSessionOnFailure pins the fix
// behind mission m-681d24a6: a session id announced mid-turn must only become
// the durable "last chat session" pointer when the turn's OWN terminal event
// is a success ("result"), never on "error". Before that fix shipped, the
// proxy persisted whatever id had most recently been announced regardless of
// how the turn ended, which is exactly how a provisional, never-archived
// Gemini id became the stuck resume pointer the owner hit on 2026-09-13.
func TestChatViaAgentNeverPersistsAProvisionalSessionOnFailure(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	f := &rejectingAgent{}
	in := strings.NewReader("{\"text\":\"hello\"}\n")
	var out strings.Builder
	if err := ChatViaAgent(context.Background(), f, ChatOpts{Project: "p-gemini-repro", WorkingDir: t.TempDir()}, in, &out); err != nil {
		t.Fatalf("ChatViaAgent: %v", err)
	}

	var sawError bool
	for _, ln := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var e ChatEvent
		if json.Unmarshal([]byte(ln), &e) == nil && e.Event == "error" {
			sawError = true
		}
	}
	if !sawError {
		t.Fatal("expected the rejected turn's error to reach the client")
	}

	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := st.LastChatSession(ChatSessionStoreKey("p-gemini-repro", "rejecting", "")); ok {
		t.Fatalf("a provisional id from a FAILED turn must never be persisted as the resume pointer; got %q", id)
	}
}

// Codex effort and user-visible reasoning summaries ride BOTH exec branches.
func TestCodexReasoningOptionsForwardedOnFirstTurnAndResume(t *testing.T) {
	has := func(cmd *exec.Cmd, want string) bool {
		for _, a := range cmd.Args {
			if a == want {
				return true
			}
		}
		return false
	}
	first := (codexAgent{}).Command(t.Context(), "/repo", "", "go", "", "", "high")
	if !has(first, "model_reasoning_effort=high") {
		t.Fatalf("first turn missing effort: %v", first.Args)
	}
	if !has(first, "model_reasoning_summary=detailed") {
		t.Fatalf("first turn missing reasoning summary: %v", first.Args)
	}
	res := (codexAgent{}).Command(t.Context(), "/repo", "sess", "go", "", "", "minimal")
	if !has(res, "model_reasoning_effort=minimal") {
		t.Fatalf("resume missing effort: %v", res.Args)
	}
	if !has(res, "model_reasoning_summary=detailed") {
		t.Fatalf("resume missing reasoning summary: %v", res.Args)
	}
	for _, invalid := range []string{"", "default", "invalid"} {
		c := (codexAgent{}).Command(t.Context(), "/repo", "", "go", "", "", invalid)
		for _, a := range c.Args {
			if strings.HasPrefix(a, "model_reasoning_effort=") {
				t.Fatalf("effort %q leaked into argv: %v", invalid, c.Args)
			}
		}
	}
}

func stubGooseVersion(t *testing.T, out string) {
	t.Helper()
	prev := gooseVersionProbe
	gooseVersionProbe = func() (string, error) { return out, nil }
	t.Cleanup(func() { gooseVersionProbe = prev })
}

// pressly/goose (a database migration tool) shares the binary name with
// Block's agent and prints "goose version v3.28.0"; Block's prints a bare
// semver. The adapter must refuse the former outright (2026-09-17: the
// maintainer session installed the wrong one by accident).
func TestGooseIdentityProbeRejectsPresslyGoose(t *testing.T) {
	if !GooseVersionIsBlock("1.51.0\n") || !GooseVersionIsBlock("1.50.1") {
		t.Fatal("Block's bare semver must pass")
	}
	for _, bad := range []string{"goose version v3.28.0", "", "v3.28.0", "1.51"} {
		if GooseVersionIsBlock(bad) {
			t.Errorf("%q must not pass as Block's goose", bad)
		}
	}
	stubGooseVersion(t, "goose version v3.28.0\n")
	a, _ := LookupTurnAgent("goose")
	cmd := a.Command(context.Background(), "/tmp", "", "hi", "", "acceptEdits", "")
	if cmd.Args[0] == "goose" {
		t.Fatalf("a non-Block goose must never be exec'd; got %v", cmd.Args)
	}
	if !strings.Contains(strings.Join(cmd.Args, " "), "block-goose-cli") {
		t.Errorf("the refusal must name the correct install: %v", cmd.Args)
	}
}

// The command shape pinned against goose 1.51.0 (testdata/goose_1.51.0/help.txt):
// stream-json output, a NAMED session so resume targets ours, provider/model
// split on '/', and the claude-code provider as the subscription route.
func TestGooseCommandShape(t *testing.T) {
	stubGooseVersion(t, "1.51.0\n")
	a, _ := LookupTurnAgent("goose")
	fresh := a.Command(context.Background(), "/repo", "", "do it", "claude-code/sonnet", "acceptEdits", "")
	args := strings.Join(fresh.Args, " ")
	for _, want := range []string{"goose run", "--output-format stream-json", "--name commandem-", "--provider claude-code", "--model sonnet", "--text do it"} {
		if !strings.Contains(args, want) {
			t.Errorf("fresh turn missing %q: %v", want, fresh.Args)
		}
	}
	if fresh.Dir != "/repo" {
		t.Errorf("cmd.Dir = %q", fresh.Dir)
	}
	res := a.Command(context.Background(), "/repo", "commandem-20260917-120000", "more", "", "acceptEdits", "")
	rargs := strings.Join(res.Args, " ")
	if !strings.Contains(rargs, "--resume --name commandem-20260917-120000") {
		t.Errorf("resume must target OUR named session, got %v", res.Args)
	}
	if strings.Contains(rargs, "--provider") {
		t.Errorf("no model given: goose's configured provider must be left alone: %v", res.Args)
	}
}

// The stream-json contract, replayed from the captured fixture: text deltas
// become deltas, toolRequest/toolResponse become tool/tool_result, and the
// terminal complete record becomes the result with token counts; the
// non-JSON banner lines map to nothing.
func TestGooseMapEventFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "goose_1.51.0", "stream1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	a := &gooseAgent{}
	counts := map[string]int{}
	var text strings.Builder
	var tools []string
	var result ChatEvent
	for _, line := range bytes.Split(raw, []byte("\n")) {
		evs, _ := a.MapEvent(line, time.Unix(0, 0))
		for _, e := range evs {
			counts[e.Event]++
			switch e.Event {
			case "delta":
				text.WriteString(e.Text)
			case "tool":
				tools = append(tools, e.Tool)
			case "result":
				result = e
			}
		}
	}
	if counts["delta"] == 0 || counts["tool"] == 0 || counts["tool_result"] == 0 || counts["result"] != 1 {
		t.Fatalf("unexpected event mix from the fixture: %v", counts)
	}
	if !strings.Contains(text.String(), "impl.py") {
		t.Errorf("assistant text did not reassemble from deltas: %q", text.String()[:80])
	}
	if tools[0] != "tree" {
		t.Errorf("first tool call in the fixture is tree, got %v", tools)
	}
	if result.OutputTokens == 0 || result.PromptTokens == 0 {
		t.Errorf("complete must carry token counts: %+v", result)
	}
	if evs, _ := a.MapEvent([]byte("    __( O)>  ● new session · ollama qwen3-coder:30b"), time.Unix(0, 0)); len(evs) != 0 {
		t.Errorf("banner lines must map to nothing, got %+v", evs)
	}
}

// recordLastChatSessionForAgent is the resume-per-turn proxy's analog of
// chat.go's inline SetLastChatSession calls (mission 607 task 8): `commandem
// nudge --agent codex|gemini|local` needs to resolve the right owned session,
// which requires a non-claude chat to actually record one first.
func TestRecordLastChatSessionForAgent(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	recordLastChatSessionForAgent("proj", "codex", "work", "codex-sess-1", PrivacyStandard)

	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	id, ok := st.LastChatSession(ChatSessionStoreKey("proj", "codex", "work"))
	if !ok || id != "codex-sess-1" {
		t.Fatalf("LastChatSession(codex key) = %q,%v; want codex-sess-1,true", id, ok)
	}

	// A claude session recorded under the ORIGINAL bare-project key (as
	// chat.go still writes it) must remain independently resolvable -- the
	// two agents must never collide on one project's last-chat pointer.
	if err := st.SetLastChatSession("proj", "claude-sess-1"); err != nil {
		t.Fatal(err)
	}
	if id, ok := st.LastChatSession("proj"); !ok || id != "claude-sess-1" {
		t.Fatalf("claude's own key was disturbed: %q,%v", id, ok)
	}
	if id, ok := st.LastChatSession(ChatSessionStoreKey("proj", "codex", "work")); !ok || id != "codex-sess-1" {
		t.Fatalf("codex's key was disturbed by claude's write: %q,%v", id, ok)
	}

	// An empty session id (a turn that never produced one) is a no-op, not a
	// recorded empty string -- mirrors SetLastChatSession's own "" = clear
	// contract not being invoked by accident.
	recordLastChatSessionForAgent("proj2", "gemini", "", "", "")
	st2, _ := LoadStore()
	if st2.Get(ChatSessionStoreKey("proj2", "gemini", "")) != nil {
		t.Error("an empty session id must not create a State record")
	}
}

// Canary R3 (2026-11-12): codex workspace-write defaults leave /tmp and
// $TMPDIR writable. Every workspace-write turn (first and resume, unattended
// or chat) must carry both exclusions; read-only and the explicit
// danger-full-access opt-out must not grow sandbox_workspace_write keys.
func TestCodexWorkspaceWriteExcludesTmpRoots(t *testing.T) {
	want := []string{"sandbox_workspace_write.exclude_slash_tmp=true", "sandbox_workspace_write.exclude_tmpdir_env_var=true"}
	for _, resume := range []string{"", "saved-thread"} {
		for _, mode := range []string{"default", "acceptEdits"} {
			cmd := (codexAgent{}).Command(t.Context(), "/repo", resume, "go", "", mode, "")
			for _, w := range want {
				if !hasSeq(cmd.Args, "-c", w) {
					t.Errorf("resume=%q mode=%s missing -c %s: %v", resume, mode, w, cmd.Args)
				}
			}
		}
		// Unattended bypass is capped back to the sandbox, so it carries them too.
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		cmd := (codexAgent{}).Command(t.Context(), "/repo", resume, "go", "", "bypassPermissions", "")
		for _, w := range want {
			if !hasSeq(cmd.Args, "-c", w) {
				t.Errorf("unattended bypass resume=%q missing %s: %v", resume, w, cmd.Args)
			}
		}
		t.Setenv("COMMANDEM_AGENT_RUN", "")
		for _, mode := range []string{"plan", "bypassPermissions"} {
			cmd := (codexAgent{}).Command(t.Context(), "/repo", resume, "go", "", mode, "")
			if containsPrefix(cmd.Args, "sandbox_workspace_write.") {
				t.Errorf("mode %s must not carry workspace-write keys: %v", mode, cmd.Args)
			}
		}
	}
}

func TestGeminiPlanRefusesBeforeNativePolicyCanPermitWrite(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	bin := filepath.Join(dir, "gemini")
	flag := filepath.Join(dir, "saved-allow")
	if err := os.WriteFile(flag, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ ! -f saved-allow ] || printf changed > scratch\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)
	cmd := (geminiAgent{}).Command(t.Context(), dir, "", "preview", "", "plan", "")
	if err := cmd.Run(); err == nil {
		t.Error("Gemini Plan launched despite unverified native policy")
	}
	if _, err := os.Stat(filepath.Join(dir, "scratch")); !os.IsNotExist(err) {
		t.Fatal("Gemini Plan changed the scratch workspace")
	}
}
