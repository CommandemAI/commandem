package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/imagecache"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestCaptureClaudeContextUsesConversationOwnerAndResumeSession(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	opts := ChatOpts{Project: "P", Account: "work", Model: "fixture",
		ResumeID: "claude-provider-session", approvalConversation: "conversation-stable"}
	captureClaudeContext(opts, opts.approvalConversation, 1, "ship it", "ship it", "")
	m, _, err := contextmanifest.Read("conversation-stable", 1)
	if err != nil {
		t.Fatal(err)
	}
	if m.RunID != "conversation-stable" || m.SessionID != "claude-provider-session" {
		t.Fatalf("manifest identity = run %q session %q", m.RunID, m.SessionID)
	}
}

// chatArgs must carry the SAME capability floor as claudeArgs (mode +
// denylist) — chat can never be a hole around what ask/approve enforce.
// It deliberately omits --max-budget-usd (see chatArgs): a dollar cap on
// a long-lived chat process truncates real conversations and is notional
// on a flat subscription; capability safety is mode + denylist.
func TestChatArgsSafetyFloor(t *testing.T) {
	// Isolate HOME so policy.EffectiveFor reads an empty policy and the SHIPPED
	// DEFAULT floor applies -- not the developer's real policy.toml, which may
	// lift floor entries via unsafe_allow. See TestClaudeArgs for the full note.
	t.Setenv("HOME", t.TempDir())
	args := chatArgs(policy.EffectiveFor(""), "bypassPermissions", "", false, "", "", "", false, false, AutonomyStandard)

	joined := strings.Join(args, " ")
	for _, must := range []string{
		"-p",
		"--input-format stream-json",
		"--output-format stream-json",
		"--include-partial-messages",
	} {
		if !strings.Contains(joined, must) {
			t.Errorf("chatArgs missing %q (got %q)", must, joined)
		}
	}
	// The dollar cap must NOT be on chat (it caps cumulative session cost
	// and truncates long conversations).
	if strings.Contains(joined, "--max-budget-usd") {
		t.Error("chatArgs must not carry --max-budget-usd (truncates interactive chat)")
	}

	var mode, dis string
	for i, a := range args {
		switch a {
		case "--permission-mode":
			if i+1 < len(args) {
				mode = args[i+1]
			}
		case "--disallowedTools":
			if i+1 < len(args) {
				dis = args[i+1]
			}
		}
	}
	if mode != "bypassPermissions" {
		t.Errorf("--permission-mode = %q want bypassPermissions", mode)
	}
	for _, must := range []string{"Bash(git push:*)", "Bash(git reset:*)", "Bash(git filter-repo:*)"} {
		if !strings.Contains(dis, must) {
			t.Errorf("chat denylist missing %q (got %q)", must, dis)
		}
	}

	// Empty mode defaults; resume id is appended only when set.
	if a := chatArgs(policy.EffectiveFor(""), "", "", false, "", "", "", false, false, AutonomyStandard); !contains(a, "default") {
		t.Errorf("empty mode should default to \"default\", got %v", a)
	}
	withResume := chatArgs(policy.EffectiveFor(""), "plan", "sess-123", false, "", "", "", false, false, AutonomyStandard)
	if !contains(withResume, "--resume") || !contains(withResume, "sess-123") {
		t.Errorf("resume id not threaded: %v", withResume)
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "", false, "", "", "", false, false, AutonomyStandard), "--resume") {
		t.Error("--resume must be absent when no resume id")
	}
	// --fork-session: present only with fork=true AND a resume id (a fork
	// branches a resumed session; it is meaningless without one).
	if !contains(chatArgs(policy.EffectiveFor(""), "plan", "sess-123", true, "", "", "", false, false, AutonomyStandard), "--fork-session") {
		t.Error("--fork-session must be present with fork=true + a resume id")
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "", true, "", "", "", false, false, AutonomyStandard), "--fork-session") {
		t.Error("--fork-session must be absent without a resume id")
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "sess-123", false, "", "", "", false, false, AutonomyStandard), "--fork-session") {
		t.Error("--fork-session must be absent when fork=false")
	}
	// --model: present for a real selection, absent for ""/"default".
	withModel := chatArgs(policy.EffectiveFor(""), "plan", "", false, "sonnet", "", "", false, false, AutonomyStandard)
	if !contains(withModel, "--model") || !contains(withModel, "sonnet") {
		t.Errorf("model not threaded: %v", withModel)
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "", false, "", "", "", false, false, AutonomyStandard), "--model") {
		t.Error("--model must be absent when model is empty")
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "", false, "default", "", "", false, false, AutonomyStandard), "--model") {
		t.Error("--model must be absent when model is \"default\"")
	}
	// --effort: present for low|medium|high, absent otherwise.
	withEffort := chatArgs(policy.EffectiveFor(""), "plan", "", false, "", "medium", "", false, false, AutonomyStandard)
	if !contains(withEffort, "--effort") || !contains(withEffort, "medium") {
		t.Errorf("effort not threaded: %v", withEffort)
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "", false, "", "", "", false, false, AutonomyStandard), "--effort") {
		t.Error("--effort must be absent when empty")
	}
	if contains(chatArgs(policy.EffectiveFor(""), "plan", "", false, "", "bogus", "", false, false, AutonomyStandard), "--effort") {
		t.Error("--effort must be absent for an invalid level")
	}
}

func TestFlattenToolResultMaterializesBoundedImage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "images")
	// A real 1x1 PNG keeps this fixture deterministic while exercising the
	// same base64 block shape used by Claude tool results.
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	raw := json.RawMessage(`[{"type":"text","text":"scan ready"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"}}]`)

	text, images := flattenToolResultIn(raw, dir)
	if text != "scan ready\n[image]" {
		t.Fatalf("text = %q", text)
	}
	if len(images) != 1 || images[0].MediaType != "image/png" || images[0].SizeBytes <= 0 {
		t.Fatalf("images = %+v", images)
	}
	got, err := os.ReadFile(images[0].Path)
	if err != nil || !matchesImageSignature("image/png", got) {
		t.Fatalf("materialized PNG invalid: bytes=%d err=%v", len(got), err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("cache permissions = %v err=%v", info, err)
	}
	if info, err := os.Stat(images[0].Path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("image permissions = %v err=%v", info, err)
	}
}

func TestFlattenToolResultRejectsUnsupportedInvalidAndOversizeImages(t *testing.T) {
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	tests := []struct {
		name, mediaType, data string
	}{
		{"unsupported type", "image/svg+xml", png},
		{"signature mismatch", "image/jpeg", png},
		{"invalid base64", "image/png", "not base64"},
		{"over size cap", "image/png", strings.Repeat("A", toolResultImageMaxBytes*2)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal([]any{map[string]any{
				"type": "image", "source": map[string]any{
					"type": "base64", "media_type": tc.mediaType, "data": tc.data,
				},
			}})
			if err != nil {
				t.Fatal(err)
			}
			text, images := flattenToolResultIn(raw, t.TempDir())
			if text != "[image]" || len(images) != 0 {
				t.Fatalf("text=%q images=%+v", text, images)
			}
		})
	}
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func TestClaudeEnvStripsNestedSessionMarkers(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SSE_PORT", "12345")
	t.Setenv("COMMANDEM_KEEPME", "yes")

	env := claudeEnv()
	for _, kv := range env {
		if strings.HasPrefix(kv, "CLAUDECODE=") {
			t.Error("claudeEnv must strip CLAUDECODE (nested-session false positive)")
		}
		if strings.HasPrefix(kv, "CLAUDE_CODE_SSE_PORT=") {
			t.Error("claudeEnv must strip CLAUDE_CODE_SSE_PORT")
		}
	}
	var kept bool
	for _, kv := range env {
		if kv == "COMMANDEM_KEEPME=yes" {
			kept = true
		}
	}
	if !kept {
		t.Error("claudeEnv must preserve unrelated env vars")
	}
}

func TestCompactBoundaryEvent(t *testing.T) {
	raw := []byte(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"pre_tokens":120000,"post_tokens":30000,"trigger":"auto"}}`)
	evs := mapClaudeEvent(raw, time.Now())
	if len(evs) != 1 {
		t.Fatalf("compact_boundary -> %d events, want 1", len(evs))
	}
	if evs[0].Event != "message" || evs[0].Role != "system" {
		t.Errorf("compact_boundary mapped to %q/%q, want message/system", evs[0].Event, evs[0].Role)
	}
	for _, want := range []string{"compacted", "120.0k", "30.0k"} {
		if !strings.Contains(evs[0].Text, want) {
			t.Errorf("compact note %q missing %q", evs[0].Text, want)
		}
	}
	// Mission m-b78d462e task 2: a real compact_boundary is a CONFIRMED
	// continuity discontinuity, stamped directly on this synthetic event.
	if evs[0].ContinuityReason != ContinuityCompaction {
		t.Errorf("compact_boundary ContinuityReason = %q, want %q", evs[0].ContinuityReason, ContinuityCompaction)
	}
	// init still yields the session id (regression guard for the shared case).
	got := mapClaudeEvent([]byte(`{"type":"system","subtype":"init","session_id":"abc"}`), time.Now())
	if len(got) != 1 || got[0].Event != "session" || got[0].Session != "abc" {
		t.Errorf("system/init mapping regressed: %+v", got)
	}
}

func TestCombineUserTurns(t *testing.T) {
	mk := func(s string) []byte {
		b, _ := claudeUserMessage(s, nil)
		return b
	}
	// A single turn is returned byte-for-byte unchanged (no behavior change
	// for the common case).
	one := mk("just one")
	if got, err := combineUserTurns([][]byte{one}); err != nil || string(got) != string(one) {
		t.Errorf("single turn changed: err=%v got=%s", err, got)
	}
	// Several queued turns fold into one whose text carries all, in order.
	combined, err := combineUserTurns([][]byte{mk("first"), mk("second"), mk("third")})
	if err != nil {
		t.Fatalf("combine: %v", err)
	}
	text := extractUserText(combined)
	for _, want := range []string{"first", "second", "third"} {
		if !strings.Contains(text, want) {
			t.Errorf("combined text missing %q: %q", want, text)
		}
	}
	if strings.Index(text, "first") > strings.Index(text, "second") ||
		strings.Index(text, "second") > strings.Index(text, "third") {
		t.Errorf("combined turns out of order: %q", text)
	}
	if got := extractUserText(mk("round trip")); got != "round trip" {
		t.Errorf("extractUserText = %q, want round trip", got)
	}
}

func TestClaudeUserMessage(t *testing.T) {
	b, err := claudeUserMessage("hello there", nil)
	if err != nil {
		t.Fatalf("claudeUserMessage: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if got["type"] != "user" {
		t.Errorf("type = %v want user", got["type"])
	}
	msg, _ := got["message"].(map[string]any)
	if msg == nil || msg["role"] != "user" {
		t.Fatalf("message.role not user: %v", got["message"])
	}
	content, _ := msg["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("content len = %d want 1", len(content))
	}
	first, _ := content[0].(map[string]any)
	if first["type"] != "text" || first["text"] != "hello there" {
		t.Errorf("content[0] = %v", first)
	}

	// With image paths: claude 2.1.50 ignores base64 stdin blocks, so
	// attachments are appended to the SAME text block as a Read
	// instruction (no `image` content block at all).
	bi, err := claudeUserMessage("look", []string{"/tmp/a.png", "/tmp/b.png"})
	if err != nil {
		t.Fatalf("claudeUserMessage(images): %v", err)
	}
	var gi map[string]any
	_ = json.Unmarshal(bi, &gi)
	mi, _ := gi["message"].(map[string]any)
	ci, _ := mi["content"].([]any)
	if len(ci) != 1 {
		t.Fatalf("content len = %d want 1 (%v)", len(ci), ci)
	}
	txt, _ := ci[0].(map[string]any)
	if txt["type"] != "text" {
		t.Fatalf("content[0] not text: %v", txt)
	}
	ts, _ := txt["text"].(string)
	for _, want := range []string{"look", "/tmp/a.png", "/tmp/b.png", "Read tool"} {
		if !strings.Contains(ts, want) {
			t.Errorf("text missing %q: %q", want, ts)
		}
	}
	if strings.Contains(string(bi), `"type":"image"`) {
		t.Errorf("must NOT emit a base64 image block: %s", bi)
	}

	// Image-only (no text): the Read instruction becomes the message.
	bo, _ := claudeUserMessage("", []string{"/tmp/c.png"})
	var go_ map[string]any
	_ = json.Unmarshal(bo, &go_)
	mo, _ := go_["message"].(map[string]any)
	co, _ := mo["content"].([]any)
	if len(co) != 1 {
		t.Fatalf("image-only content len = %d want 1", len(co))
	}
	t0, _ := co[0].(map[string]any)
	if s, _ := t0["text"].(string); !strings.Contains(s, "/tmp/c.png") {
		t.Errorf("image-only text missing path: %q", s)
	}
}

func TestMaterializeImages(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	// "QUJD" is base64("ABC"). Empty + invalid entries are skipped,
	// not fatal; valid ones land as real readable files.
	paths, err := materializeImages([]string{"QUJD", "", "!!!not-b64"})
	if err != nil {
		t.Fatalf("materializeImages: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("paths = %v want exactly 1", paths)
	}
	got, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatalf("written image unreadable: %v", err)
	}
	if string(got) != "ABC" {
		t.Errorf("roundtrip = %q want ABC", got)
	}
	if filepath.Ext(paths[0]) != ".png" {
		t.Errorf("path %q should end .png", paths[0])
	}
	// Durable, not OS-purged temp: the path lives in the support-dir cache
	// (the owner's "file does not exist" report, 2026-11-27) and is 0600.
	if !strings.HasPrefix(paths[0], imagecache.Root()) {
		t.Errorf("path %q not under cache root %q", paths[0], imagecache.Root())
	}
	if st, _ := os.Stat(paths[0]); st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v want 0600", st.Mode().Perm())
	}
	// Same image again dedupes to the same file.
	again, _ := materializeImages([]string{"QUJD"})
	if len(again) != 1 || again[0] != paths[0] {
		t.Errorf("duplicate image not deduped: %v vs %v", again, paths)
	}

	// All-empty -> no files, no error.
	if p, err := materializeImages([]string{"", ""}); err != nil || len(p) != 0 {
		t.Errorf("empty set: p=%v err=%v", p, err)
	}
}

func TestMapClaudeEvent(t *testing.T) {
	now := time.Unix(0, 0)

	cases := []struct {
		name      string
		raw       string
		wantLen   int
		wantEvent string
		check     func(t *testing.T, evs []ChatEvent)
	}{
		{
			name:      "system init -> session id",
			raw:       `{"type":"system","subtype":"init","session_id":"abc-123"}`,
			wantLen:   1,
			wantEvent: "session",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Session != "abc-123" {
					t.Errorf("session id = %q", e[0].Session)
				}
			},
		},
		{
			name:      "text delta",
			raw:       `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}}`,
			wantLen:   1,
			wantEvent: "delta",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Text != "Hel" {
					t.Errorf("delta text = %q", e[0].Text)
				}
			},
		},
		{
			name:      "thinking delta",
			raw:       `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Let me reason"}}}`,
			wantLen:   1,
			wantEvent: "thinking",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Text != "Let me reason" {
					t.Errorf("thinking text = %q", e[0].Text)
				}
			},
		},
		{
			name:      "assistant text message",
			raw:       `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`,
			wantLen:   1,
			wantEvent: "message",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Role != "assistant" || e[0].Text != "Done." {
					t.Errorf("message = %+v", e[0])
				}
			},
		},
		{
			name:      "assistant tool_use then text -> tool + message",
			raw:       `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash"},{"type":"text","text":"ran it"}]}}`,
			wantLen:   2,
			wantEvent: "tool",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Tool != "Bash" {
					t.Errorf("tool = %q", e[0].Tool)
				}
				if e[1].Event != "message" || e[1].Text != "ran it" {
					t.Errorf("second event = %+v", e[1])
				}
			},
		},
		{
			name:      "tool_use carries id + input preview",
			raw:       `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"echo hi","description":"d"}}]}}`,
			wantLen:   1,
			wantEvent: "tool",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Tool != "Bash" || e[0].ToolID != "tu1" || e[0].ToolInput != "echo hi" {
					t.Errorf("tool event = %+v", e[0])
				}
			},
		},
		{
			name:      "tool_result (string content) -> tool_result event",
			raw:       `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"the output","is_error":false}]}}`,
			wantLen:   1,
			wantEvent: "tool_result",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].ToolID != "tu1" || e[0].Text != "the output" || e[0].ToolError {
					t.Errorf("tool_result = %+v", e[0])
				}
			},
		},
		{
			name:      "tool_result error + array content flattened",
			raw:       `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu2","is_error":true,"content":[{"type":"text","text":"boom"},{"type":"image"}]}]}}`,
			wantLen:   1,
			wantEvent: "tool_result",
			check: func(t *testing.T, e []ChatEvent) {
				if !e[0].ToolError || e[0].ToolID != "tu2" || e[0].Text != "boom\n[image]" {
					t.Errorf("tool_result err = %+v", e[0])
				}
			},
		},
		{
			name:      "string content user turn -> message (replay path)",
			raw:       `{"type":"user","message":{"role":"user","content":"hello there"}}`,
			wantLen:   1,
			wantEvent: "message",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Role != "user" || e[0].Text != "hello there" {
					t.Errorf("string-content message = %+v", e[0])
				}
			},
		},
		{
			name: "huge tool_result is capped + marked",
			raw: `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"` +
				strings.Repeat("x", 20000) + `"}]}}`,
			wantLen:   1,
			wantEvent: "tool_result",
			check: func(t *testing.T, e []ChatEvent) {
				if len(e[0].Text) > toolResultCap+120 {
					t.Errorf("tool_result not capped: %d bytes", len(e[0].Text))
				}
				if !strings.Contains(e[0].Text, "truncated") {
					t.Error("capped tool_result must note truncation")
				}
			},
		},
		{
			name: "huge plan is capped (audit #14)",
			raw: `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"ExitPlanMode","input":{"plan":"` +
				strings.Repeat("y", 20000) + `"}}]}}`,
			wantLen:   1,
			wantEvent: "plan",
			check: func(t *testing.T, e []ChatEvent) {
				if len(e[0].Text) > toolResultCap+120 {
					t.Errorf("plan not capped: %d bytes", len(e[0].Text))
				}
			},
		},
		{
			name:      "result success carries cost",
			raw:       `{"type":"result","subtype":"success","total_cost_usd":0.0123,"session_id":"s1"}`,
			wantLen:   1,
			wantEvent: "result",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].CostUSD != 0.0123 {
					t.Errorf("cost = %v", e[0].CostUSD)
				}
			},
		},
		{
			name:      "result error -> error event",
			raw:       `{"type":"result","is_error":true,"result":"budget exceeded"}`,
			wantLen:   1,
			wantEvent: "error",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Message != "budget exceeded" {
					t.Errorf("error msg = %q", e[0].Message)
				}
			},
		},
		{
			name:      "result end_turn -> not flagged",
			raw:       `{"type":"result","subtype":"success","stop_reason":"end_turn","session_id":"s1"}`,
			wantLen:   1,
			wantEvent: "result",
			check: func(t *testing.T, e []ChatEvent) {
				if e[0].Flagged {
					t.Errorf("end_turn must not be flagged: %+v", e[0])
				}
				if e[0].StopReason != "end_turn" {
					t.Errorf("stop_reason = %q", e[0].StopReason)
				}
			},
		},
		{
			name:      "result refusal -> flagged",
			raw:       `{"type":"result","subtype":"success","stop_reason":"refusal","session_id":"s1"}`,
			wantLen:   1,
			wantEvent: "result",
			check: func(t *testing.T, e []ChatEvent) {
				if !e[0].Flagged {
					t.Errorf("refusal must be flagged: %+v", e[0])
				}
				if e[0].StopReason != "refusal" {
					t.Errorf("stop_reason = %q", e[0].StopReason)
				}
			},
		},
		{
			name:      "rate_limit_event -> ratelimit (resetsAt -> RFC3339, overage)",
			raw:       `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1778958000,"rateLimitType":"five_hour","overageStatus":"allowed","isUsingOverage":true}}`,
			wantLen:   1,
			wantEvent: "ratelimit",
			check: func(t *testing.T, evs []ChatEvent) {
				e := evs[0]
				if e.RateStatus != "allowed" || e.RateType != "five_hour" || !e.Overage {
					t.Errorf("ratelimit fields = %+v", e)
				}
				if e.ResetsAt != time.Unix(1778958000, 0).UTC().Format(time.RFC3339) {
					t.Errorf("ResetsAt = %q", e.ResetsAt)
				}
			},
		},
		{name: "rate_limit_event empty status -> nil", raw: `{"type":"rate_limit_event","rate_limit_info":{}}`, wantLen: 0},
		{name: "unparseable -> nil", raw: `not json`, wantLen: 0},
		{name: "unknown type -> nil", raw: `{"type":"ping"}`, wantLen: 0},
		{name: "empty text delta dropped", raw: `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":""}}}`, wantLen: 0},
		{name: "empty thinking delta dropped", raw: `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":""}}}`, wantLen: 0},
		{name: "signature delta ignored", raw: `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"signature_delta","signature":"x"}}}`, wantLen: 0},
		// BUG 2 (owner report 2026-10-15): a background Task/Agent subagent's
		// OWN turns were rendered as ordinary top-level "Claude" bubbles,
		// indistinguishable from the coordinator's own replies. Claude's
		// stream-json marks a sidechain (subagent) message with a non-null
		// parent_tool_use_id sibling to "type"/"message" -- the SAME shape as
		// a top-level assistant/user turn otherwise, so without this guard it
		// mapped identically. The coordinator's own Task tool_use/tool_result
		// (which carry no parent_tool_use_id -- they belong to ITS turn, not
		// the sidechain) already surface the dispatch + final summary, so a
		// sidechain turn is dropped here with no information loss to the
		// user-visible transcript.
		{
			name:    "sidechain assistant message dropped (parent_tool_use_id set)",
			raw:     `{"type":"assistant","parent_tool_use_id":"toolu_01abc","message":{"role":"assistant","content":[{"type":"text","text":"Waiting for the notification"}]}}`,
			wantLen: 0,
		},
		{
			name:    "sidechain user tool_result dropped (parent_tool_use_id set)",
			raw:     `{"type":"user","parent_tool_use_id":"toolu_01abc","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu9","content":"ok","is_error":false}]}}`,
			wantLen: 0,
		},
		{
			name:    "sidechain text delta dropped (parent_tool_use_id set)",
			raw:     `{"type":"stream_event","parent_tool_use_id":"toolu_01abc","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}}`,
			wantLen: 0,
		},
		{
			name:      "top-level assistant message with NO parent_tool_use_id still renders",
			raw:       `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`,
			wantLen:   1,
			wantEvent: "message",
		},
		{
			name:      "top-level assistant message with EMPTY parent_tool_use_id still renders",
			raw:       `{"type":"assistant","parent_tool_use_id":"","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`,
			wantLen:   1,
			wantEvent: "message",
		},
		{
			name:      "top-level assistant message with NULL parent_tool_use_id still renders",
			raw:       `{"type":"assistant","parent_tool_use_id":null,"message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`,
			wantLen:   1,
			wantEvent: "message",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evs := mapClaudeEvent([]byte(tc.raw), now)
			if len(evs) != tc.wantLen {
				t.Fatalf("len = %d want %d (%+v)", len(evs), tc.wantLen, evs)
			}
			if tc.wantLen > 0 && evs[0].Event != tc.wantEvent {
				t.Fatalf("event = %q want %q", evs[0].Event, tc.wantEvent)
			}
			if tc.wantLen > 0 && evs[0].Ts == "" {
				t.Error("event missing ts")
			}
			if tc.check != nil {
				tc.check(t, evs)
			}
		})
	}
}

// capText must never split a multibyte rune at the cap. The old
// trim-and-re-encode loop was O(n^2); the rewrite walks rune
// boundaries once and cuts at the last boundary within budget.
func TestCapTextRuneSafe(t *testing.T) {
	// Under cap (incl. multibyte): returned verbatim, not flagged.
	for _, s := range []string{"", "plain ascii", strings.Repeat("€", 100)} {
		if got, capped := capText(s); capped || got != s {
			t.Errorf("under-cap (%d bytes): got capped=%v len=%d, want unchanged", len(s), capped, len(got))
		}
	}

	// 3-byte rune ('€') straddling the cap: 8000 is not a multiple of
	// 3, so the rune spanning byte 7998..8000 is dropped whole. Largest
	// rune-aligned offset <= 8000 is 7998.
	straddle := strings.Repeat("€", 3000) // 9000 bytes > 8000
	got, capped := capText(straddle)
	if !capped {
		t.Fatal("9000-byte input must be capped")
	}
	if len(got) != 7998 {
		t.Errorf("3-byte straddle: len = %d, want 7998 (rune-aligned, no split)", len(got))
	}
	if !utf8.ValidString(got) {
		t.Error("capped 3-byte string is not valid UTF-8 (rune was split)")
	}
	if !strings.HasPrefix(straddle, got) {
		t.Error("capped result must be a prefix of the input")
	}

	// 4-byte rune with a boundary landing EXACTLY on the cap (8000 =
	// 4*2000): that rune ends at the cap and is kept; len == cap.
	exact := strings.Repeat("𐍈", 3000) // 12000 bytes
	g2, c2 := capText(exact)
	if !c2 || len(g2) != toolResultCap {
		t.Errorf("4-byte exact-boundary: len = %d capped=%v, want %d/true", len(g2), c2, toolResultCap)
	}
	if !utf8.ValidString(g2) {
		t.Error("exact-boundary cap split a rune")
	}

	// ASCII one byte over the cap: trimmed to exactly the cap.
	over := strings.Repeat("x", toolResultCap+1)
	g3, c3 := capText(over)
	if !c3 || len(g3) != toolResultCap {
		t.Errorf("ascii+1: len = %d capped=%v, want %d/true", len(g3), c3, toolResultCap)
	}
}

// A user-turn line past the stdin cap must surface an error event, not
// end the session silently (the deferred close(turns) otherwise looks
// exactly like clean EOF). Cap shrunk via the package var so the test
// needn't allocate 32MB.
func TestClassifyInputSurfacesOversizedLine(t *testing.T) {
	orig := maxUserTurnBytes
	// Must exceed the 64KB initial-buffer floor to actually be the
	// binding cap (bufio's max token = max(this, cap(initial buf))).
	maxUserTurnBytes = 128 * 1024
	defer func() { maxUserTurnBytes = orig }()

	line := `{"text":"` + strings.Repeat("x", 200*1024) + `"}` + "\n"

	var mu sync.Mutex
	var evs []ChatEvent
	emit := func(e ChatEvent) { mu.Lock(); evs = append(evs, e); mu.Unlock() }
	turns := make(chan []byte, 8)
	var pending atomic.Int32

	done := make(chan struct{})
	go func() {
		classifyInput(context.Background(), strings.NewReader(line), nil, emit, &pending, turns, nil, ChatOpts{Project: "P", WorkingDir: t.TempDir()}, make(chan struct{}), io.Discard, &sync.Mutex{}, nil, nil, nil, nil, nil, nil)
		close(done)
	}()
	for range turns { // drain until classifyInput's defer closes it
	}
	<-done

	mu.Lock()
	defer mu.Unlock()
	var sawErr bool
	for _, e := range evs {
		if e.Event == "error" && strings.Contains(e.Message, "too large") {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatalf("oversized line must emit an error event; got %+v", evs)
	}
}

func TestRestrictedChatPrivacyRefusalPreventsProviderSpawn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	manifest := "name = \"restricted-fixture\"\n[privacy]\nclassification = \"restricted\"\n"
	if err := os.WriteFile(filepath.Join(repo, "commandem.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "spawned")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\ntouch '" + marker + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	err := Chat(t.Context(), ChatOpts{Project: "restricted-fixture", WorkingDir: repo}, strings.NewReader(""), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "privacy gate blocked launch") {
		t.Fatalf("expected pre-spawn privacy refusal, got %v", err)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("provider spawned despite privacy refusal: %v", statErr)
	}
}

func TestIncognitoChatDisablesProviderPersistenceAndPurgesArtifacts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()
	argsPath := filepath.Join(t.TempDir(), "args")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\ncat >/dev/null\nprintf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"private-session\"}'\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"private-session\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	input := strings.NewReader("{\"text\":\"private turn\",\"images\":[\"QUJD\"]}\n")
	var out bytes.Buffer
	if err := Chat(t.Context(), ChatOpts{Project: "private", WorkingDir: repo, Incognito: true}, input, &out); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil || !strings.Contains(string(args), "--no-session-persistence") {
		t.Fatalf("provider persistence flag missing: args=%q err=%v", args, err)
	}
	if !strings.Contains(out.String(), `"incognito":true`) {
		t.Fatalf("hello did not disclose Incognito: %s", out.String())
	}
	for _, capability := range []string{"interrupt", "images", "compact", "fork", "quick_answer"} {
		if !strings.Contains(out.String(), `"`+capability+`"`) {
			t.Fatalf("hello did not disclose %s capability: %s", capability, out.String())
		}
	}
	incognitoRoot := filepath.Join(home, "support", "incognito")
	if entries, err := os.ReadDir(incognitoRoot); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	} else if len(entries) != 0 {
		t.Fatalf("Incognito artifacts survived End & Purge: %v", entries)
	}
	for _, rel := range []string{"agents.json", "reseed", "refusals"} {
		if _, err := os.Stat(filepath.Join(home, "support", rel)); !os.IsNotExist(err) {
			t.Fatalf("Incognito wrote persistent %s state: %v", rel, err)
		}
	}
	receipts, err := privacyreceipt.Recent(10)
	if err != nil || len(receipts) < 2 {
		t.Fatalf("Incognito must retain content-free gate and purge receipts: count=%d err=%v", len(receipts), err)
	}
	last := receipts[len(receipts)-1]
	if last.TriggerKind != "incognito_end" || last.Decision != "purged" || last.Retention != "incognito" {
		t.Fatalf("final Incognito receipt = %+v", last)
	}
	receiptJSON, err := json.Marshal(receipts)
	if err != nil || strings.Contains(string(receiptJSON), "private turn") || strings.Contains(string(receiptJSON), "QUJD") {
		t.Fatalf("Incognito receipt leaked conversational content: %s (err=%v)", receiptJSON, err)
	}
}

// TestClassifyInputInterrupt: an {"interrupt":true} control line is NOT
// enqueued as a turn; it is forwarded to claude's stdin as
// {"type":"interrupt"} (the in-band cancel) under the shared write lock.
func TestClassifyInputInterrupt(t *testing.T) {
	line := `{"interrupt":true}` + "\n"
	var buf bytes.Buffer
	var stdinMu sync.Mutex
	turns := make(chan []byte, 4)
	var pending atomic.Int32

	done := make(chan struct{})
	go func() {
		classifyInput(context.Background(), strings.NewReader(line), nil, func(ChatEvent) {}, &pending, turns,
			nil, ChatOpts{Project: "P", WorkingDir: t.TempDir()}, make(chan struct{}), &buf, &stdinMu, nil, nil, nil, nil, nil, nil)
		close(done)
	}()
	var enqueued int
	for range turns { // an interrupt is a control line, so nothing is enqueued
		enqueued++
	}
	<-done

	if enqueued != 0 {
		t.Errorf("interrupt line was enqueued as %d turn(s), want 0", enqueued)
	}
	if got := buf.String(); !strings.Contains(got, `"type":"interrupt"`) {
		t.Errorf("interrupt not forwarded to claude stdin: %q", got)
	}
}

// Guards the claude event-drift detection: the core stream-json types
// the chat depends on must all be in knownClaudeTypes (so they are NOT
// flagged as drift), and a novel type must be (so a CLI upgrade that
// adds/renames a type is surfaced). This is the pre-commit-runnable
// counterpart to the live TestProbeRateLimitEvent.
func TestKnownClaudeTypesCoversCoreVocabulary(t *testing.T) {
	// Representative real lines for each core type.
	lines := map[string]string{
		"system":           `{"type":"system","subtype":"init","session_id":"s1"}`,
		"stream_event":     `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}}`,
		"assistant":        `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"hi"}]}}`,
		"user":             `{"type":"user","message":{"role":"user","content":"hi"}}`,
		"result":           `{"type":"result","subtype":"success","session_id":"s1"}`,
		"rate_limit_event": `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning"}}`,
	}
	for want, line := range lines {
		got := claudeEventType([]byte(line))
		if got != want {
			t.Errorf("claudeEventType(%s) = %q, want %q", line, got, want)
		}
		if !knownClaudeTypes[got] {
			t.Errorf("core type %q missing from knownClaudeTypes -> would false-flag as drift", got)
		}
	}

	// A type the switch doesn't handle must NOT be in the known set, so
	// pumpOutput surfaces it as possible CLI drift.
	novel := claudeEventType([]byte(`{"type":"some_future_event"}`))
	if novel != "some_future_event" {
		t.Fatalf("claudeEventType of novel line = %q", novel)
	}
	if knownClaudeTypes[novel] {
		t.Error("a novel claude type must not be in knownClaudeTypes")
	}

	// Garbage / non-JSON yields "" (no false drift signal on a torn line).
	if claudeEventType([]byte("not json")) != "" {
		t.Error("invalid JSON should yield empty type")
	}
}

// claude 2.1.2xx added a tool_progress event. It must be KNOWN (so it does not
// trip the drift alarm, whose "some chat updates may be missing" wording wrongly
// implied a broken session) and must map to NOTHING (the tool row + tool_result
// already carry the content).
func TestToolProgressKnownAndIgnored(t *testing.T) {
	if !knownClaudeTypes["tool_progress"] {
		t.Fatal("tool_progress must be a known type, else the drift alarm false-fires")
	}
	raw := []byte(`{"type":"tool_progress","session_id":"s1","tool_use_id":"t1","uuid":"u1"}`)
	if typ := claudeEventType(raw); typ != "tool_progress" {
		t.Fatalf("claudeEventType = %q", typ)
	}
	if evs := mapClaudeEvent(raw, time.Now()); len(evs) != 0 {
		t.Fatalf("tool_progress should map to no events, got %+v", evs)
	}
}

// Thinking blocks persist in the transcript, so replay must surface them --
// the reasoning is conversation record, not stream-only ephemera (owner,
// 2026-09-13). Order matters: the thinking event precedes the message text.
func TestMapClaudeEventReplaysThinkingBlocks(t *testing.T) {
	raw := []byte(`{"type":"assistant","message":{"role":"assistant","content":[` +
		`{"type":"thinking","thinking":"weigh the options"},` +
		`{"type":"text","text":"the answer"}]}}`)
	evs := mapClaudeEvent(raw, time.Now())
	var kinds []string
	for _, e := range evs {
		kinds = append(kinds, e.Event)
	}
	ti := slices.Index(kinds, "thinking")
	mi := slices.Index(kinds, "message")
	if ti < 0 || mi < 0 || ti > mi {
		t.Fatalf("want thinking before message, got %v", kinds)
	}
	if evs[ti].Text != "weigh the options" {
		t.Fatalf("thinking text = %q", evs[ti].Text)
	}
}

func TestClaudeReplayHidesLeadingRecoveredContextSeed(t *testing.T) {
	configDir := t.TempDir()
	workingDir := "/fixture/project"
	const sessionID = "seeded-replay"
	dir := filepath.Join(configDir, "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	seed := reseed.Compose("- keep the hard floor", "", "")
	var lines []string
	for _, row := range []struct{ typ, role, text string }{
		{"user", "user", seed + "Both"},
		{"user", "user", seed},
		{"assistant", "assistant", "Done."},
	} {
		line, err := json.Marshal(map[string]any{
			"type": row.typ, "message": map[string]any{"role": row.role, "content": row.text},
		})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(line))
	}
	if err := os.WriteFile(filepath.Join(dir, sessionID+".jsonl"),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	events := replayHistory(configDir, workingDir, sessionID)
	if len(events) != 2 || events[0].Role != "user" || events[0].Text != "Both" ||
		events[1].Role != "assistant" || events[1].Text != "Done." {
		t.Fatalf("visible replay = %+v, want user remainder plus assistant answer", events)
	}
}

// claude 2.1.281 emits command_lifecycle frames for every queued stdin
// message. Unknown to the proxy, the first one tripped the drift alarm as an
// "error" event, which the app treats as turn-terminal: it cleared busy while
// claude kept working, so a later send's tier router restarted the session
// mid-turn (owner screenshots 2026-09-24).
func TestCommandLifecycleKnownAndIgnored(t *testing.T) {
	raw := []byte(`{"type":"command_lifecycle","command_uuid":"c1","state":"queued","uuid":"u1","session_id":"s1"}`)
	if !knownClaudeTypes[claudeEventType(raw)] {
		t.Fatal("command_lifecycle must be known, else the drift alarm fires on every turn")
	}
	if evs := mapClaudeEvent(raw, time.Now()); len(evs) != 0 {
		t.Fatalf("command_lifecycle should map to no events, got %+v", evs)
	}
}

// The drift alarm must never emit a turn-terminal event.
func TestDriftAlarmIsNonTerminalNotice(t *testing.T) {
	in := strings.NewReader(`{"type":"brand_new_frame_type","session_id":"s1"}` + "\n")
	var got []ChatEvent
	var pending atomic.Int32
	if _, err := pumpOutput(in, t.TempDir(), "p", "", "", func(e ChatEvent) { got = append(got, e) },
		&pending, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("want exactly one drift event, got %+v", got)
	}
	if got[0].Event == "error" || got[0].Event == "result" {
		t.Fatalf("drift alarm must not be turn-terminal, got event %q", got[0].Event)
	}
	if got[0].Event != "notice" || !strings.Contains(got[0].Text, "brand_new_frame_type") {
		t.Fatalf("want a notice naming the type, got %+v", got[0])
	}
}

// Mission m-63b28826: claude -p returns a thinking block with no text unless
// --thinking-display summarized is passed (Admiral probe, n=1 per arm), so the
// chat spawn always carries it, as one adjacent flag and value.
func TestChatArgsAskForSummarizedThinking(t *testing.T) {
	a := chatArgs(policy.EffectiveFor(""), "bypassPermissions", "", false, "", "high", "", false, false, AutonomyStandard)
	for i := 0; i+1 < len(a); i++ {
		if a[i] == "--thinking-display" && a[i+1] == "summarized" {
			return
		}
	}
	t.Fatalf("chat argv lacks --thinking-display summarized: %v", a)
}
