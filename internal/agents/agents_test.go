package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/support"
)

// ---------------------------------------------------------------------------
// modelArgs
// ---------------------------------------------------------------------------

func TestModelArgs(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"", nil},
		{"default", nil},
		{"  default  ", nil},
		{"  ", nil},
		{"sonnet", []string{"--model", "sonnet"}},
		{"opus", []string{"--model", "opus"}},
		{"claude-sonnet-4-20250514", []string{"--model", "claude-sonnet-4-20250514"}},
	}
	for _, tc := range cases {
		got := modelArgs(tc.input)
		if tc.want == nil {
			if got != nil {
				t.Errorf("modelArgs(%q) = %v, want nil", tc.input, got)
			}
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("modelArgs(%q) = %v, want %v", tc.input, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("modelArgs(%q)[%d] = %q, want %q", tc.input, i, got[i], tc.want[i])
			}
		}
	}
}

// ---------------------------------------------------------------------------
// effortArgs
// ---------------------------------------------------------------------------

func TestEffortArgs(t *testing.T) {
	// Valid values produce ["--effort", value].
	for _, valid := range []string{"low", "medium", "high", "xhigh", "max"} {
		got := effortArgs(valid)
		if len(got) != 2 || got[0] != "--effort" || got[1] != valid {
			t.Errorf("effortArgs(%q) = %v, want [--effort %s]", valid, got, valid)
		}
	}
	// Whitespace-padded valid values still work.
	got := effortArgs("  high  ")
	if len(got) != 2 || got[0] != "--effort" || got[1] != "high" {
		t.Errorf("effortArgs(\"  high  \") = %v, want [--effort high]", got)
	}
	// Invalid / empty / unknown -> nil.
	for _, invalid := range []string{"", "  ", "default", "bogus", "LOW", "Medium"} {
		if g := effortArgs(invalid); g != nil {
			t.Errorf("effortArgs(%q) = %v, want nil", invalid, g)
		}
	}
}

// ---------------------------------------------------------------------------
// parseAgentRun
// ---------------------------------------------------------------------------

func TestParseAgentRunNormal(t *testing.T) {
	// Canned NDJSON transcript: system init (session_id), a result
	// event (the final answer), plus a non-error line to skip.
	transcript := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"sess-abc123"}`,
		`{"type":"assistant","message":{"role":"assistant","content":"thinking..."}}`,
		`{"type":"result","result":"Here is the plan:\n1. refactor foo\n2. test bar","is_error":false}`,
	}, "\n")

	var recorded []ChatEvent
	recorder := func(project, session string, ev ChatEvent) {
		recorded = append(recorded, ev)
	}

	resultText, sessionID, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "myproject", recorder,
	)

	if sessionID != "sess-abc123" {
		t.Errorf("sessionID = %q, want %q", sessionID, "sess-abc123")
	}
	if resultText != "Here is the plan:\n1. refactor foo\n2. test bar" {
		t.Errorf("resultText = %q", resultText)
	}
	if errMsg != "" {
		t.Errorf("errMsg = %q, want empty", errMsg)
	}
}

func TestParseAgentRunEmpty(t *testing.T) {
	resultText, sessionID, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(""), "empty", nil,
	)
	if resultText != "" || sessionID != "" || errMsg != "" {
		t.Errorf("empty reader: resultText=%q sessionID=%q errMsg=%q; want all empty",
			resultText, sessionID, errMsg)
	}
}

func TestParseAgentRunErrorEvent(t *testing.T) {
	// mapClaudeEvent emits an "error" ChatEvent when it sees a result
	// event with is_error=true. parseAgentRun captures that as errMsg.
	transcript := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"sess-err1"}`,
		`{"type":"result","result":"rate limit exceeded","is_error":true}`,
	}, "\n")

	resultText, sessionID, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "failproject", nil,
	)

	if sessionID != "sess-err1" {
		t.Errorf("sessionID = %q, want %q", sessionID, "sess-err1")
	}
	// is_error result -> resultText stays empty (the separate Unmarshal
	// in parseAgentRun only populates resultText when !rr.IsError).
	if resultText != "" {
		t.Errorf("resultText = %q, want empty", resultText)
	}
	if errMsg != "rate limit exceeded" {
		t.Errorf("errMsg = %q, want %q", errMsg, "rate limit exceeded")
	}
}

func TestParseAgentRunPartialTranscript(t *testing.T) {
	// Only system init, no result -- simulates a killed/interrupted run.
	transcript := `{"type":"system","subtype":"init","session_id":"sess-partial"}`

	resultText, sessionID, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "partial", nil,
	)

	if sessionID != "sess-partial" {
		t.Errorf("sessionID = %q, want %q", sessionID, "sess-partial")
	}
	if resultText != "" {
		t.Errorf("resultText = %q, want empty (no result event)", resultText)
	}
	if errMsg != "" {
		t.Errorf("errMsg = %q, want empty (no error event)", errMsg)
	}
}

func TestParseAgentRunIsErrorResult(t *testing.T) {
	// A result event with is_error=true should NOT be treated as the
	// final answer (resultText stays empty).
	transcript := `{"type":"result","result":"something went wrong","is_error":true}`

	resultText, _, _, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "errresult", nil,
	)
	if resultText != "" {
		t.Errorf("is_error result should not populate resultText, got %q", resultText)
	}
}

func TestParseAgentRunRateLimitRecorded(t *testing.T) {
	// A rate_limit_event should be forwarded to the recorder. The wire
	// shape has rate_limit_info nested (mapClaudeEvent parses that).
	transcript := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"sess-rl"}`,
		`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","resetsAt":1748736000,"isUsingOverage":false}}`,
	}, "\n")

	var recorded []ChatEvent
	recorder := func(project, session string, ev ChatEvent) {
		if project != "rlproject" {
			t.Errorf("recorder project = %q, want %q", project, "rlproject")
		}
		recorded = append(recorded, ev)
	}

	_, sessionID, _, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "rlproject", recorder,
	)

	if sessionID != "sess-rl" {
		t.Errorf("sessionID = %q, want %q", sessionID, "sess-rl")
	}
	if len(recorded) == 0 {
		t.Fatal("recorder should have been called for rate_limit_event")
	}
	if recorded[0].Event != "ratelimit" {
		t.Errorf("recorded event = %q, want %q", recorded[0].Event, "ratelimit")
	}
}

func TestParseAgentRunNilRecorder(t *testing.T) {
	// A nil recorder must not panic even when rate-limit events appear.
	transcript := strings.Join([]string{
		`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","resetsAt":1748736000,"isUsingOverage":false}}`,
		`{"type":"result","result":"done","is_error":false}`,
	}, "\n")

	resultText, _, _, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "safe", nil,
	)
	if resultText != "done" {
		t.Errorf("resultText = %q, want %q", resultText, "done")
	}
}

func TestValidModes(t *testing.T) {
	// ValidModes is derived from ModeNames; it must contain exactly that set.
	if len(ValidModes) != len(ModeNames) {
		t.Errorf("ValidModes has %d entries, ModeNames has %d", len(ValidModes), len(ModeNames))
	}
	for _, m := range ModeNames {
		if !ValidModes[m] {
			t.Errorf("%q should be a valid mode", m)
		}
	}
	// auto is the claude permission mode added alongside dontAsk.
	if !ValidModes["auto"] {
		t.Error("auto should be a valid mode")
	}
	for _, m := range []string{"", "yolo", "write"} {
		if ValidModes[m] {
			t.Errorf("%q should NOT be a valid mode", m)
		}
	}
	if h := ModesHelp(); !strings.Contains(h, "auto") || !strings.Contains(h, "plan") {
		t.Errorf("ModesHelp() = %q, want it to list every mode", h)
	}
}

func TestStoreRoundTripAndPhases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")

	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (missing file): %v", err)
	}
	if s.Get("Nope") != nil {
		t.Error("expected nil for unknown project")
	}

	st := &State{
		Project:   "Demo",
		Task:      "add a usage section to the README",
		Plan:      "1. read README\n2. append section",
		Phase:     Planned,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.Set(st); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if st.UpdatedAt.IsZero() {
		t.Error("Set should stamp UpdatedAt")
	}

	// Reload from disk: confirms atomic save + parse-back.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (reload): %v", err)
	}
	got := s2.Get("Demo")
	if got == nil {
		t.Fatal("Demo missing after reload")
	}
	if got.Phase != Planned || got.Task != st.Task || got.Plan != st.Plan {
		t.Errorf("round-trip mismatch: %+v", got)
	}

	// Phase transition planned -> executed persists.
	got.Phase = Executed
	if err := s2.Set(got); err != nil {
		t.Fatalf("Set (transition): %v", err)
	}
	s3, _ := LoadStoreAt(path)
	if s3.Get("Demo").Phase != Executed {
		t.Errorf("phase transition not persisted: %v", s3.Get("Demo").Phase)
	}
}

// LastChatSession backs @latest resolution. SetLastChatSession must
// UPSERT (a chat can be a project's first agent activity, so a missing
// State is created, not a no-op like SetWaitingInput), the value must
// survive a reload, and the getter must report absence for an unknown
// project.
func TestLastChatSessionUpsertAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}

	// Unknown project -> not recorded.
	if id, ok := s.LastChatSession("Fresh"); ok {
		t.Errorf("unknown project should report ok=false, got %q", id)
	}

	// Upsert into a project with NO prior State (the first-chat case).
	if err := s.SetLastChatSession("Fresh", "sess-abc"); err != nil {
		t.Fatalf("SetLastChatSession (create): %v", err)
	}
	if s.Get("Fresh") == nil {
		t.Fatal("SetLastChatSession must create the missing State, not no-op")
	}

	// Survives reload (atomic save + parse-back).
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (reload): %v", err)
	}
	if id, ok := s2.LastChatSession("Fresh"); !ok || id != "sess-abc" {
		t.Fatalf("after reload LastChatSession = %q,%v; want \"sess-abc\",true", id, ok)
	}

	// Re-recording (a later chat forks to a new id) overwrites.
	if err := s2.SetLastChatSession("Fresh", "sess-def"); err != nil {
		t.Fatalf("SetLastChatSession (overwrite): %v", err)
	}
	s3, _ := LoadStoreAt(path)
	if id, _ := s3.LastChatSession("Fresh"); id != "sess-def" {
		t.Errorf("overwrite not persisted: got %q, want sess-def", id)
	}

	// Existing WaitingInput/Phase state on the SAME project must be
	// preserved when only the chat session is updated.
	st := s3.Get("Fresh")
	st.Phase = Executed
	_ = s3.Set(st)
	_ = s3.SetLastChatSession("Fresh", "sess-ghi")
	s4, _ := LoadStoreAt(path)
	if g := s4.Get("Fresh"); g.Phase != Executed {
		t.Errorf("SetLastChatSession clobbered unrelated State: phase=%v", g.Phase)
	}
}

// TestSetChatWaitingInputUpsertAndRoundTrip is ChatWaitingInput's analog of
// TestLastChatSessionUpsertAndRoundTrip (Mission 111 follow-up): like
// SetLastChatSession, and UNLIKE the claude-only SetWaitingInput,
// SetChatWaitingInput must UPSERT -- a codex-only project may never have
// gone through claude's `ask`/chat flow, so a missing State would silently
// swallow the signal forever under a no-op contract.
func TestSetChatWaitingInputUpsertAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}

	// Upsert into a project with NO prior State (the codex-only-project case).
	if err := s.SetChatWaitingInput("Fresh", "codex", true); err != nil {
		t.Fatalf("SetChatWaitingInput (create): %v", err)
	}
	got := s.Get("Fresh")
	if got == nil {
		t.Fatal("SetChatWaitingInput must create the missing State, not no-op")
	}
	if !got.ChatWaitingInput || got.ChatWaitingAgent != "codex" {
		t.Errorf("ChatWaitingInput/Agent = %v/%q, want true/codex", got.ChatWaitingInput, got.ChatWaitingAgent)
	}

	// Survives reload.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (reload): %v", err)
	}
	if g := s2.Get("Fresh"); !g.ChatWaitingInput || g.ChatWaitingAgent != "codex" {
		t.Fatalf("after reload ChatWaitingInput/Agent = %v/%q, want true/codex", g.ChatWaitingInput, g.ChatWaitingAgent)
	}

	// Clearing drops the agent name too.
	if err := s2.SetChatWaitingInput("Fresh", "codex", false); err != nil {
		t.Fatalf("SetChatWaitingInput (clear): %v", err)
	}
	s3, _ := LoadStoreAt(path)
	g := s3.Get("Fresh")
	if g.ChatWaitingInput || g.ChatWaitingAgent != "" {
		t.Errorf("after clear ChatWaitingInput/Agent = %v/%q, want false/\"\"", g.ChatWaitingInput, g.ChatWaitingAgent)
	}

	// The claude-only WaitingInput field must be untouched by the
	// provider-neutral setter -- they are deliberately independent so a
	// non-claude wait can never masquerade as a claude one.
	if g.WaitingInput {
		t.Error("SetChatWaitingInput must never set the claude-only WaitingInput field")
	}
}

// ChatSessionStoreKey's claude branch must be BYTE-IDENTICAL to the inline
// key-building chat.go used before this helper existed (mission 607 task 8):
// a drift here would silently orphan every already-persisted claude
// last-chat-session key on disk. The non-claude branches must never collide
// with claude's own key, or with each other across agents/accounts.
func TestChatSessionStoreKey(t *testing.T) {
	cases := []struct {
		name, project, agent, account, want string
	}{
		{"claude default account bare project", "proj", "claude", "", "proj"},
		{"claude default account literal", "proj", "claude", "default", "proj"},
		{"claude named account matches chat.go's inline format", "proj", "claude", "work", "proj#claude-account:work"},
		{"empty agent treated as claude", "proj", "", "", "proj"},
		{"empty agent named account treated as claude", "proj", "", "work", "proj#claude-account:work"},
		{"codex default account", "proj", "codex", "", "proj#agent:codex"},
		{"codex named account", "proj", "codex", "work", "proj#agent:codex#account:work"},
		{"gemini default account", "proj", "gemini", "", "proj#agent:gemini"},
		{"local default account", "proj", "local", "", "proj#agent:local"},
		{"agent name is case-insensitive", "proj", "CODEX", "", "proj#agent:codex"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ChatSessionStoreKey(c.project, c.agent, c.account); got != c.want {
				t.Errorf("ChatSessionStoreKey(%q,%q,%q) = %q, want %q", c.project, c.agent, c.account, got, c.want)
			}
		})
	}

	// No two distinct (agent, account) pairs may collide on the same key --
	// a collision would let one agent's nudge silently resume another
	// agent's session.
	seen := map[string]string{}
	for _, pair := range [][2]string{
		{"claude", ""}, {"claude", "work"}, {"codex", ""}, {"codex", "work"},
		{"gemini", ""}, {"gemini", "work"}, {"local", ""}, {"local", "work"},
	} {
		key := ChatSessionStoreKey("proj", pair[0], pair[1])
		label := pair[0] + "/" + pair[1]
		if prior, ok := seen[key]; ok {
			t.Errorf("key %q collides between %q and %q", key, prior, label)
		}
		seen[key] = label
	}
}

// A v1 agents.json (schema_version 1, no run_id) must load cleanly
// as v2: RunID defaults to "", the legacy phase round-trips, and a
// subsequent save stamps the new fields without corrupting the file.
func TestStoreSchemaV1BackCompat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	v1 := `{"schema_version":1,"agents":{"Old":{"project":"Old",` +
		`"task":"t","plan":"p","phase":"planned","created_at":` +
		`"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("v1 load: %v", err)
	}
	old := s.Get("Old")
	if old == nil || old.Phase != Planned || old.RunID != "" {
		t.Fatalf("v1 entry mismatch: %+v", old)
	}
	// New runtime fields persist on re-save.
	old.RunID = "run-123"
	old.Phase = AwaitingApproval
	if err := s.Set(old); err != nil {
		t.Fatalf("Set: %v", err)
	}
	reloaded, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got := reloaded.Get("Old")
	if got.RunID != "run-123" || got.Phase != AwaitingApproval {
		t.Errorf("v2 fields not persisted: %+v", got)
	}
}

func TestStoreConcurrentSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			_ = s.Set(&State{Project: "P", Task: "t", Phase: Planned, CreatedAt: time.Now()})
			done <- struct{}{}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	if reloaded, err := LoadStoreAt(path); err != nil || reloaded.Get("P") == nil {
		t.Fatalf("store corrupted after concurrent saves: err=%v", err)
	}
}

// TestStoreCrossProcessNoLostUpdate models two independent commandem
// processes (separate Store instances at the same path) each writing a
// different record. Before the flock+reload fix, the second writer's
// whole-file save clobbered the first's record; now each reloads under
// the lock, so both survive.
func TestStoreCrossProcessNoLostUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	a, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt a: %v", err)
	}
	b, err := LoadStoreAt(path) // independent view, as a 2nd process would have
	if err != nil {
		t.Fatalf("LoadStoreAt b: %v", err)
	}
	if err := a.PutRun(&AgentRun{RunID: "r1", Project: "p1"}); err != nil {
		t.Fatalf("a.PutRun: %v", err)
	}
	// b still has its stale empty view; its write must NOT drop r1.
	if err := b.PutRun(&AgentRun{RunID: "r2", Project: "p2"}); err != nil {
		t.Fatalf("b.PutRun: %v", err)
	}
	c, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt c: %v", err)
	}
	if c.GetRun("r1") == nil {
		t.Error("r1 was lost — second writer clobbered the first")
	}
	if c.GetRun("r2") == nil {
		t.Error("r2 was lost")
	}
}

func TestEffectiveDenylist(t *testing.T) {
	full := EffectiveDenylist(false)
	web := EffectiveDenylist(true)

	// allowWeb=false is the full floor unchanged.
	if len(full) != len(RiskyToolDenylist) {
		t.Errorf("allowWeb=false should be the full floor (%d), got %d", len(RiskyToolDenylist), len(full))
	}
	// allowWeb=true drops exactly the web-fetch subset.
	if len(web) != len(full)-len(webFetchTools) {
		t.Errorf("allowWeb=true should drop %d tools, dropped %d", len(webFetchTools), len(full)-len(web))
	}
	has := func(list []string, tool string) bool {
		for _, x := range list {
			if x == tool {
				return true
			}
		}
		return false
	}
	// Web subset is gone with --allow-web...
	for _, w := range []string{"WebFetch", "Bash(curl:*)", "Bash(wget:*)"} {
		if has(web, w) {
			t.Errorf("--allow-web should re-permit %s", w)
		}
		if !has(full, w) {
			t.Errorf("default floor must still deny %s", w)
		}
	}
	// ...but the dangerous egress stays denied in BOTH.
	for _, d := range []string{"Bash(git push:*)", "Bash(gh:*)", "Bash(ssh:*)", "Bash(aws:*)", "Bash(npm publish:*)"} {
		if !has(web, d) {
			t.Errorf("--allow-web must NOT lift %s (only the web-fetch subset)", d)
		}
	}
}

// TestDenylistPartition pins that the hard floor and the liftable remainder
// PARTITION RiskyToolDenylist: every hard-floor entry is a real denylist entry,
// and everything NOT in the hard floor is exactly the documented liftable set
// (git push / gh / curl / wget / WebFetch). A drift on either side -- a new
// denylist entry not classified, or a hard-floor entry accidentally made
// liftable -- fails here.
func TestDenylistPartition(t *testing.T) {
	for entry := range denylistProtectedFloor {
		found := false
		for _, d := range RiskyToolDenylist {
			if d == entry {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("hard-floor entry %q is not in RiskyToolDenylist", entry)
		}
	}
	wantLiftable := map[string]bool{
		"Bash(git push:*)": true,
		"Bash(gh:*)":       true,
		"Bash(curl:*)":     true,
		"Bash(wget:*)":     true,
		"WebFetch":         true,
	}
	for _, d := range RiskyToolDenylist {
		// Each entry must be in EXACTLY one of {hard-floor, liftable}.
		if denylistProtectedFloor[d] == wantLiftable[d] {
			t.Errorf("%q must be in exactly one of hard-floor/liftable (floor=%v liftable=%v)",
				d, denylistProtectedFloor[d], wantLiftable[d])
		}
	}
	if len(denylistProtectedFloor)+len(wantLiftable) != len(RiskyToolDenylist) {
		t.Errorf("hard-floor(%d) + liftable(%d) != RiskyToolDenylist(%d)",
			len(denylistProtectedFloor), len(wantLiftable), len(RiskyToolDenylist))
	}
	// LOCKSTEP: policy.ProtectedFloor() (the never-liftable set the policy layer
	// enforces against unsafe_allow) must equal denylistProtectedFloor (the set the
	// per-run --allow escape hatch refuses). If either drifts, the "hard floor
	// is never lifted, here or anywhere" claim silently becomes false on one
	// path. This is why both exist -- to be identical.
	polHard := map[string]bool{}
	for _, e := range policy.ProtectedFloor() {
		polHard[e] = true
	}
	if len(polHard) != len(denylistProtectedFloor) {
		t.Errorf("policy.ProtectedFloor(%d) != denylistProtectedFloor(%d)", len(polHard), len(denylistProtectedFloor))
	}
	for e := range denylistProtectedFloor {
		if !polHard[e] {
			t.Errorf("denylistProtectedFloor entry %q missing from policy.ProtectedFloor()", e)
		}
	}
	for e := range polHard {
		if !denylistProtectedFloor[e] {
			t.Errorf("policy.ProtectedFloor() entry %q missing from denylistProtectedFloor", e)
		}
	}
}

func TestMatchDenylistEntry(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"git push", "Bash(git push:*)", true},
		{"GIT PUSH", "Bash(git push:*)", true}, // case-insensitive on the command
		{"gh", "Bash(gh:*)", true},
		{"curl", "Bash(curl:*)", true},
		{"WebFetch", "WebFetch", true},
		{"webfetch", "WebFetch", true}, // "WebFetch" accepted case-insensitively
		{"aws", "Bash(aws:*)", true},   // resolves (refusal happens in EffectiveDenylistWith)
		{"git reset", "Bash(git reset:*)", true},
		{"bogus", "", false},
		{"", "", false},
		{"push", "", false}, // the friendly name is "git push", not "push"
	}
	for _, c := range cases {
		got, ok := matchDenylistEntry(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("matchDenylistEntry(%q) = (%q,%v), want (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestEffectiveDenylistWith(t *testing.T) {
	has := func(list []string, tool string) bool {
		for _, x := range list {
			if x == tool {
				return true
			}
		}
		return false
	}

	// Lifting "git push" removes ONLY that entry.
	dl, lifted, refused, unknown := EffectiveDenylistWith(false, []string{"git push"})
	if has(dl, "Bash(git push:*)") {
		t.Errorf("--allow \"git push\" should lift Bash(git push:*)")
	}
	if len(dl) != len(RiskyToolDenylist)-1 {
		t.Errorf("exactly one entry should be lifted, removed %d", len(RiskyToolDenylist)-len(dl))
	}
	if len(lifted) != 1 || lifted[0] != "Bash(git push:*)" {
		t.Errorf("lifted = %v, want [Bash(git push:*)]", lifted)
	}
	if len(refused) != 0 || len(unknown) != 0 {
		t.Errorf("clean lift should have no refused/unknown, got refused=%v unknown=%v", refused, unknown)
	}
	if !has(dl, "Bash(gh:*)") {
		t.Errorf("lifting git push must not lift gh (only the named entry)")
	}

	// Every floor entry lifts when the owner names it (owner decision
	// 2026-12-06: no non-liftable tier); nothing is refused.
	for _, hf := range []string{"aws", "git reset", "ssh", "cargo publish"} {
		dl, lifted, refused, unknown := EffectiveDenylistWith(false, []string{hf})
		entry, _ := matchDenylistEntry(hf)
		if has(dl, entry) {
			t.Errorf("--allow %q must lift the entry %q", hf, entry)
		}
		if len(lifted) != 1 || lifted[0] != entry {
			t.Errorf("--allow %q lifted = %v, want [%q]", hf, lifted, entry)
		}
		if len(refused) != 0 {
			t.Errorf("--allow %q refused = %v, want none", hf, refused)
		}
		if len(unknown) != 0 {
			t.Errorf("--allow %q should be refused, not unknown (got %v)", hf, unknown)
		}
	}

	// An unknown value is flagged (a typo is caught) and changes nothing.
	dl, lifted, refused, unknown = EffectiveDenylistWith(false, []string{"bogus"})
	if len(unknown) != 1 || unknown[0] != "bogus" {
		t.Errorf("unknown = %v, want [bogus]", unknown)
	}
	if len(lifted) != 0 || len(refused) != 0 {
		t.Errorf("unknown value must not lift/refuse anything (lifted=%v refused=%v)", lifted, refused)
	}
	if len(dl) != len(RiskyToolDenylist) {
		t.Errorf("unknown value must leave the floor unchanged (len %d)", len(dl))
	}

	// allowWeb composes with --allow: the web subset AND the named entry lift;
	// the hard floor survives.
	dl, lifted, _, _ = EffectiveDenylistWith(true, []string{"gh"})
	for _, w := range []string{"WebFetch", "Bash(curl:*)", "Bash(wget:*)", "Bash(gh:*)"} {
		if has(dl, w) {
			t.Errorf("allowWeb+--allow gh should lift %s", w)
		}
	}
	if !has(dl, "Bash(aws:*)") {
		t.Errorf("hard floor (aws) must survive allowWeb+--allow")
	}
	if len(lifted) != 1 || lifted[0] != "Bash(gh:*)" {
		t.Errorf("lifted reflects only --allow, = %v, want [Bash(gh:*)]", lifted)
	}

	// The wrapper is unchanged.
	if len(EffectiveDenylist(false)) != len(RiskyToolDenylist) {
		t.Errorf("EffectiveDenylist(false) must be the full floor")
	}
	if len(EffectiveDenylist(true)) != len(RiskyToolDenylist)-len(webFetchTools) {
		t.Errorf("EffectiveDenylist(true) must drop exactly the web subset")
	}
}

func TestClaudeArgs(t *testing.T) {
	// Isolate HOME so the floor comes from policy.DefaultFloor(), not the
	// developer's real ~/.../commandem/policy.toml. The fleet-policy refactor
	// made the denylist config-driven (policy.EffectiveFor), so a machine
	// whose policy.toml lifts floor entries via unsafe_allow would otherwise
	// fail here -- this test asserts the SHIPPED DEFAULT floor, not whatever
	// the current user has configured. (Same HOME-isolation footgun CLAUDE.md
	// flags for EffectiveLocalTier's grade cache.)
	t.Setenv("HOME", t.TempDir())
	args := claudeArgs("", "fix the failing test", "bypassPermissions", "", "", false, nil)

	// Prompt must be the final positional arg (the "--" separator is added by
	// withStreamJSON, the last transform -- see TestWithStreamJSONSeparator).
	if args[len(args)-1] != "fix the failing test" {
		t.Errorf("task should be last arg, got %q", args[len(args)-1])
	}

	for i, a := range args {
		if a == "--permission-mode" && (i+1 >= len(args) || args[i+1] != "bypassPermissions") {
			t.Error("--permission-mode not followed by the mode")
		}
		if a == "--max-budget-usd" && (i+1 >= len(args) || args[i+1] != MaxBudgetUSD) {
			t.Error("--max-budget-usd not followed by the cap")
		}
	}

	// The risky-op denylist must always be present, even in the most
	// permissive mode — this is the safety floor.
	var dis string
	for i, a := range args {
		if a == "--disallowedTools" && i+1 < len(args) {
			dis = args[i+1]
		}
	}
	if dis == "" {
		t.Fatal("--disallowedTools missing — agents would be unguarded")
	}
	// Pin the ENTIRE safety floor, as independent hand-written literals
	// (deliberately NOT looping RiskyToolDenylist -- that would be the
	// shared-bug tautology: a trim of the production slice would silently
	// trim the test too). A dropped entry here = an unattended
	// --auto-execute agent able to push / rewrite history / repoint
	// remotes / move tags, with the test still green.
	for _, must := range []string{
		// Git history/remote.
		"Bash(git push:*)",
		"Bash(git reset:*)",
		"Bash(git rebase:*)",
		"Bash(git filter-repo:*)",
		"Bash(git filter-branch:*)",
		"Bash(git remote:*)",
		"Bash(git tag:*)",
		// Network egress clients.
		"Bash(gh:*)",
		"Bash(curl:*)",
		"Bash(wget:*)",
		"Bash(rsync:*)",
		"Bash(scp:*)",
		"Bash(ssh:*)",
		// Publishing + cloud + the built-in web tool.
		"Bash(npm publish:*)",
		"Bash(cargo publish:*)",
		"Bash(aws:*)",
		"Bash(gcloud:*)",
		"WebFetch",
	} {
		if !strings.Contains(dis, must) {
			t.Errorf("denylist missing %q (got %q)", must, dis)
		}
	}
	// Note: this pins that the floor is PRESENT in argv. Whether claude's
	// --disallowedTools matcher actually catches e.g. `git -C dir push` is
	// claude's contract, not unit-testable here -- it lives with the
	// pinned-claude-version / re-verify-on-upgrade discipline.

	// --model: threaded for a real selection, absent for ""/"default",
	// and the prompt stays the final positional either way.
	m := claudeArgs("", "do it", "plan", "opus", "", false, nil)
	if m[len(m)-1] != "do it" {
		t.Errorf("task must remain last with --model, got %q", m[len(m)-1])
	}
	var modelVal string
	for i, a := range m {
		if a == "--model" && i+1 < len(m) {
			modelVal = m[i+1]
		}
	}
	if modelVal != "opus" {
		t.Errorf("--model not threaded, got %q", modelVal)
	}
	for _, none := range []string{"", "default"} {
		a := claudeArgs("", "t", "plan", none, "", false, nil)
		for _, x := range a {
			if x == "--model" {
				t.Errorf("--model must be absent for %q", none)
			}
		}
	}

	// --effort: threaded for low|medium|high, absent otherwise.
	e := claudeArgs("", "do it", "plan", "", "high", false, nil)
	if e[len(e)-1] != "do it" {
		t.Errorf("task must remain last with --effort, got %q", e[len(e)-1])
	}
	var effVal string
	for i, a := range e {
		if a == "--effort" && i+1 < len(e) {
			effVal = e[i+1]
		}
	}
	if effVal != "high" {
		t.Errorf("--effort not threaded, got %q", effVal)
	}
	for _, none := range []string{"", "default", "bogus"} {
		for _, x := range claudeArgs("", "t", "plan", "", none, false, nil) {
			if x == "--effort" {
				t.Errorf("--effort must be absent for %q", none)
			}
		}
	}
}

// Per-project single-flight: the SAME working dir is refused while
// live; DIFFERENT projects run concurrently (the multi-project fix).
func TestPerProjectLock(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")             // no global cap
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "") // default: 1
	lp := filepath.Join(t.TempDir(), "agents.lock")

	rel, err := AcquireAt(lp, "/work/projA", "ProjA", "chat")
	if err != nil {
		t.Fatalf("first acquire should succeed: %v", err)
	}

	// Same working dir while live -> busy, naming THAT project.
	_, errSame := AcquireAt(lp, "/work/projA", "ProjA", "ask")
	var busy *ErrBusy
	if !errors.As(errSame, &busy) {
		t.Fatalf("same-project acquire should be *ErrBusy, got %v", errSame)
	}
	if busy.Project != "ProjA" || busy.Global {
		t.Errorf("ErrBusy = %+v, want project ProjA, non-global", busy)
	}

	// A DIFFERENT project must NOT be blocked (the reported bug).
	relB, errB := AcquireAt(lp, "/work/projB", "ProjB", "chat")
	if errB != nil {
		t.Fatalf("different project must run concurrently, got %v", errB)
	}
	relC, errC := AcquireAt(lp, "/work/projC", "ProjC", "chat")
	if errC != nil {
		t.Fatalf("third distinct project must also run, got %v", errC)
	}

	rel()
	rel() // idempotent — must not panic
	// projA freed -> same dir acquires again.
	relA2, errA2 := AcquireAt(lp, "/work/projA", "ProjA", "chat")
	if errA2 != nil {
		t.Fatalf("acquire after release should succeed: %v", errA2)
	}
	relA2()
	relB()
	relC()
}

// Watched chats share a project without a count cap (the app keeps
// background chats alive per agent and account, so a cap of 2 refused the
// pane the user was looking at, 2026-10-05); unattended work never overlaps.
func TestWatchedChatsMayShareProjectButNothingElseMay(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")
	const dir = "/work/two-pane"

	r1, err := AcquireAt(lp, dir, "TwoPane", "chat:codex")
	if err != nil {
		t.Fatalf("first chat: %v", err)
	}
	r2, err := AcquireAt(lp, dir, "TwoPane", "chat")
	if err != nil {
		r1()
		t.Fatalf("second watched chat should coexist: %v", err)
	}

	rLocal, err := AcquireAt(lp, dir, "TwoPane", "chat:local")
	if err != nil {
		t.Fatalf("third watched chat should coexist: %v", err)
	}
	if _, err := AcquireAt(lp, dir, "TwoPane", "autopilot"); err == nil {
		t.Fatal("unattended work must not overlap watched chats")
	}

	rLocal()
	r2()
	r1()
	r3, err := AcquireAt(lp, dir, "TwoPane", "autopilot")
	if err != nil {
		t.Fatalf("unattended first holder: %v", err)
	}
	defer r3()
	if _, err := AcquireAt(lp, dir, "TwoPane", "chat:claude"); err == nil {
		t.Fatal("watched chat must not overlap unattended work")
	}
}

func TestAcquireReclaimsStaleLock(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")
	// A lock held by a definitely-dead pid for the same key must be
	// reclaimed, not block forever.
	stale := `{"holders":[{"pid":999999999,"key":"/work/p","project":"Ghost","task":"chat","started_at":"2026-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(lp, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := AcquireAt(lp, "/work/p", "Live", "chat")
	if err != nil {
		t.Fatalf("stale lock must be reclaimed, got %v", err)
	}
	rel()
}

func TestGlobalCapEnv(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	if _, has := globalCap(); has {
		t.Error("unset COMMANDEM_MAX_AGENTS must mean no global cap")
	}
	t.Setenv("COMMANDEM_MAX_AGENTS", "3")
	if n, has := globalCap(); !has || n != 3 {
		t.Errorf("globalCap = (%d,%v), want (3,true)", n, has)
	}
	// 0 / negative / garbage -> no cap (the per-project guard, not a
	// global floor, is the un-disable-able correctness invariant).
	for _, bad := range []string{"0", "-2", "abc"} {
		t.Setenv("COMMANDEM_MAX_AGENTS", bad)
		if _, has := globalCap(); has {
			t.Errorf("COMMANDEM_MAX_AGENTS=%q must yield no cap", bad)
		}
	}
}

// With an explicit global cap, total concurrent runs across DISTINCT
// projects are bounded; the refusal is flagged Global.
func TestGlobalCapBoundsDistinctProjects(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "2")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "") // default 1, distinct keys
	lp := filepath.Join(t.TempDir(), "agents.lock")

	r1, e1 := AcquireAt(lp, "/w/a", "A", "chat")
	if e1 != nil {
		t.Fatalf("slot 1 free: %v", e1)
	}
	r2, e2 := AcquireAt(lp, "/w/b", "B", "chat")
	if e2 != nil {
		t.Fatalf("slot 2 free (cap 2): %v", e2)
	}
	_, e3 := AcquireAt(lp, "/w/c", "C", "chat")
	var busy *ErrBusy
	if !errors.As(e3, &busy) || !busy.Global || busy.Limit != 2 {
		t.Fatalf("third distinct project at cap 2 must be Global ErrBusy, got %v", e3)
	}
	r1()
	r3, e4 := AcquireAt(lp, "/w/c", "C", "chat")
	if e4 != nil {
		t.Fatalf("after releasing a slot, acquire should succeed: %v", e4)
	}
	r2()
	r3()
}

// A project that deliberately fans out concurrent workers raises the
// per-project cap; 0 = unlimited within a project.
func TestPerProjectCapOverride(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")
	const dir = "/w/fanout"

	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "3")
	var rels []func()
	for i := 0; i < 3; i++ {
		r, e := AcquireAt(lp, dir, "Fan", "worker")
		if e != nil {
			t.Fatalf("worker %d under cap 3 should run: %v", i+1, e)
		}
		rels = append(rels, r)
	}
	if _, e := AcquireAt(lp, dir, "Fan", "worker"); e == nil {
		t.Fatal("4th worker must be refused at per-project cap 3")
	}
	for _, r := range rels {
		r()
	}

	// 0 -> unlimited within the project.
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "0")
	for i := 0; i < 6; i++ {
		r, e := AcquireAt(lp, dir, "Fan", "worker")
		if e != nil {
			t.Fatalf("unlimited per-project: worker %d refused: %v", i+1, e)
		}
		defer r()
	}
}

// errAfterReader yields data once, then fails every Read with err (not
// io.EOF), so a bufio.Scanner surfaces it via sc.Err() and a drain loop
// (io.Copy) terminates immediately instead of spinning.
type errAfterReader struct {
	data []byte
	err  error
}

func (r *errAfterReader) Read(p []byte) (int, error) {
	if len(r.data) > 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	return 0, r.err
}

// parseAgentRun must surface a mid-stream read error (so runClaude can
// fail loudly instead of returning a silently-truncated result) while
// still parsing the lines it read before the failure.
func TestParseAgentRunSurfacesScanError(t *testing.T) {
	boom := errors.New("boom")
	r := &errAfterReader{
		data: []byte(`{"type":"system","subtype":"init","session_id":"s1"}` + "\n"),
		err:  boom,
	}
	_, sessionID, _, _, _, scanErr := parseAgentRun(r, "P", nil)
	if scanErr == nil || !strings.Contains(scanErr.Error(), "boom") {
		t.Fatalf("expected the read error to be surfaced; got %v", scanErr)
	}
	if sessionID != "s1" {
		t.Errorf("lines read before the error should still parse; sessionID=%q", sessionID)
	}
}

// The fleet-policy lift must reach the actual spawn argv: an unsafe_allow in
// policy.toml drops that entry from --disallowedTools (and ONLY that entry),
// and an ask-tier entry is folded into the unattended deny set.
func TestPolicyReachesClaudeArgs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("HOME"), "state")
	t.Setenv("COMMANDEM_HOME", dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/policy.toml", []byte(
		"unsafe_allow = [\"git push\"]\nask = [\"docker push\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := claudeArgs("", "do it", "bypassPermissions", "", "", false, nil)
	var disallowed string
	for i, a := range args {
		if a == "--disallowedTools" && i+1 < len(args) {
			disallowed = args[i+1]
		}
	}
	if disallowed == "" {
		t.Fatal("no --disallowedTools in argv")
	}
	if strings.Contains(disallowed, "Bash(git push:*)") {
		t.Error("unsafe_allow lift did not reach --disallowedTools: git push still denied")
	}
	if !strings.Contains(disallowed, "Bash(gh:*)") {
		t.Error("the rest of the floor must remain denied (gh missing)")
	}
	if !strings.Contains(disallowed, "Bash(docker push:*)") {
		t.Error("ask tier must fold into the UNATTENDED deny set (docker push missing)")
	}
}

// The prefs-side mode set is a hand-duplicate of ModeNames (dependency
// direction: support cannot import agents). It drifted once -- "auto" was
// valid for --mode but rejected by `prefs default_mode` -- so the two sets
// are pinned equal here, where both packages are importable.
func TestPrefsModeNamesLockstep(t *testing.T) {
	if len(support.ValidModeNames) != len(ValidModes) {
		t.Fatalf("support.ValidModeNames (%d) and agents.ValidModes (%d) differ in size",
			len(support.ValidModeNames), len(ValidModes))
	}
	for m := range ValidModes {
		if !support.ValidModeNames[m] {
			t.Errorf("mode %q valid for --mode but missing from support.ValidModeNames", m)
		}
	}
}
