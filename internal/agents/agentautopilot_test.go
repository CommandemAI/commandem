package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeTurnAgent is a hermetic resume-per-turn adapter: its "CLI" is a shell
// script that prints JSONL, and it records the mode it was handed so the
// unattended cap is observable without a vendor binary.
type fakeTurnAgent struct {
	gotMode string
	script  string
	name    string
}

func (f *fakeTurnAgent) Name() string {
	if f.name != "" {
		return f.name
	}
	return "fake"
}
func (f *fakeTurnAgent) Command(ctx context.Context, dir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	f.gotMode = mode
	c := exec.CommandContext(ctx, "sh", "-c", f.script)
	c.Dir = dir
	return c
}
func (f *fakeTurnAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var e struct {
		T, Text, Sid string
		Cost         float64
	}
	if json.Unmarshal(line, &e) != nil {
		return nil, ""
	}
	switch e.T {
	case "msg":
		return []ChatEvent{{Event: "message", Role: "assistant", Text: e.Text}}, ""
	case "result":
		return []ChatEvent{{Event: "result", CostUSD: e.Cost}}, e.Sid
	case "error":
		return []ChatEvent{{Event: "error", Message: e.Text}}, ""
	}
	return nil, ""
}

func TestUnattendedTurn_ReturnsAssistantTextSessionAndCost(t *testing.T) {
	f := &fakeTurnAgent{script: `printf '%s\n' '{"T":"msg","Text":"working"}' '{"T":"msg","Text":"AUTOPILOT_DONE"}' '{"T":"result","Sid":"s-42","Cost":0.25}'`}
	res, sid, cost, err := UnattendedTurn(context.Background(), f, "proj", t.TempDir(), "", "", "do it", "")
	if err != nil {
		t.Fatal(err)
	}
	// The concatenated assistant text is what the loop's sentinel scan reads.
	if !strings.Contains(res, "AUTOPILOT_DONE") || !strings.HasPrefix(res, "working") {
		t.Errorf("result = %q; want assistant messages joined", res)
	}
	if sid != "s-42" {
		t.Errorf("session = %q, want s-42", sid)
	}
	if cost != 0.25 {
		t.Errorf("cost = %v, want 0.25", cost)
	}
}

func TestUnattendedTurnReportsRequestWriteAfterChildStart(t *testing.T) {
	calls := 0
	ctx := WithProviderRequestWriteHook(context.Background(), func() error {
		calls++
		return nil
	})
	f := &fakeTurnAgent{script: `printf '%s\n' '{"T":"result","Sid":"s-write"}'`}
	_, sid, _, err := UnattendedTurn(ctx, f, "p", t.TempDir(), "", "", "exact payload", "")
	if err != nil || sid != "s-write" || calls != 1 {
		t.Fatalf("session=%q calls=%d err=%v", sid, calls, err)
	}
}

func TestUnattendedTurn_NeverHandsTheAgentFullAccess(t *testing.T) {
	f := &fakeTurnAgent{script: `printf '%s\n' '{"T":"result","Sid":"s"}'`}
	if _, _, _, err := UnattendedTurn(context.Background(), f, "p", t.TempDir(), "", "", "x", ""); err != nil {
		t.Fatal(err)
	}
	if f.gotMode == "bypassPermissions" {
		t.Fatal("an unattended turn handed the adapter bypassPermissions; the native sandbox would be off")
	}
	if codexSandbox(f.gotMode, "/repo") != "workspace-write" {
		t.Errorf("mode %q maps codex to %q, want workspace-write", f.gotMode, codexSandbox(f.gotMode, "/repo"))
	}
}

func TestUnattendedTurn_ChildCarriesTheUnattendedMarker(t *testing.T) {
	// The script echoes the marker back as an assistant message, so the env
	// the child actually received is asserted, not the env we meant to set.
	f := &fakeTurnAgent{script: `printf '{"T":"msg","Text":"marker=%s"}\n{"T":"result","Sid":"s"}\n' "$COMMANDEM_AGENT_RUN"`}
	res, _, _, err := UnattendedTurn(context.Background(), f, "p", t.TempDir(), "", "", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "marker=1") {
		t.Errorf("child env lacked COMMANDEM_AGENT_RUN=1: %q", res)
	}
}

func TestUnattendedTurnWithAccountSelectsCodexHome(t *testing.T) {
	home := t.TempDir()
	f := &fakeTurnAgent{name: "codex", script: `printf '{"T":"msg","Text":"home=%s"}\n{"T":"result","Sid":"s"}\n' "$CODEX_HOME"`}
	res, _, _, err := UnattendedTurnWithAccount(context.Background(), f, "p", t.TempDir(), "", "", "x", "", "work", home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "home="+home) {
		t.Fatalf("child did not receive selected CODEX_HOME: %q", res)
	}
}

func TestUnattendedTurn_SurfacesTheAgentsErrorEvent(t *testing.T) {
	f := &fakeTurnAgent{script: `printf '%s\n' '{"T":"error","Text":"quota exhausted"}'`}
	_, _, _, err := UnattendedTurn(context.Background(), f, "p", t.TempDir(), "", "", "x", "")
	if err == nil || !strings.Contains(err.Error(), "quota exhausted") {
		t.Fatalf("err = %v; want the agent's error surfaced", err)
	}
}

func TestHeadlessGeminiKeepsStreamedAssistantText(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "gemini")
	script := `#!/bin/sh
printf '%s\n' '{"type":"init","session_id":"gemini-fixture"}' \
  '{"type":"message","role":"assistant","content":"answer: "}' \
  '{"type":"message","role":"assistant","delta":true,"content":"AUTOPILOT_"}' \
  '{"type":"message","role":"assistant","delta":true,"content":"DONE"}' \
  '{"type":"result","status":"success"}'
`
	if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", exe)
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	reply, sid, _, err := UnattendedTurn(t.Context(), geminiAgent{}, "fixture", dir, "", "", "example", "")
	if err != nil || sid != "gemini-fixture" || reply != "answer: AUTOPILOT_DONE" {
		t.Fatalf("reply=%q sid=%q error=%v", reply, sid, err)
	}
}
