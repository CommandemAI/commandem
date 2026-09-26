package agents

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestAPIProviderAgentUsesStdinAndNeverSynthesizesSession(t *testing.T) {
	t.Setenv("COMMANDEM_SELF_BIN", "/usr/local/bin/commandem")
	a := newAPIProviderAgent("team")
	cmd := a.Command(context.Background(), "/work", "fake-resume", "private prompt", "m", "bypassPermissions", "")
	joined := strings.Join(cmd.Args, " ")
	if strings.Contains(joined, "private prompt") || strings.Contains(joined, "fake-resume") {
		t.Fatalf("prompt/session leaked to argv: %q", joined)
	}
	if !strings.Contains(joined, "provider-turn --profile team --model m") {
		t.Fatalf("argv = %q", joined)
	}
	b, err := io.ReadAll(cmd.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	var req apiProviderTurnRequest
	if json.Unmarshal(b, &req) != nil || req.Prompt != "private prompt" || len(req.Messages) != 0 {
		t.Fatalf("request = %+v", req)
	}
	if _, sid := a.MapEvent([]byte(`{"event":"message","role":"assistant","text":"answer"}`), time.Now()); sid != "" {
		t.Fatalf("synthetic session = %q", sid)
	}
	if _, sid := a.MapEvent([]byte(`{"event":"result"}`), time.Now()); sid != "" {
		t.Fatalf("synthetic result session = %q", sid)
	}

	next := a.Command(context.Background(), "/work", "", "follow up", "default", "default", "")
	b, _ = io.ReadAll(next.Stdin)
	if json.Unmarshal(b, &req) != nil || len(req.Messages) != 2 || req.Messages[0].Content != "private prompt" || req.Messages[1].Content != "answer" {
		t.Fatalf("history = %+v", req.Messages)
	}
	if _, ok := LookupTurnAgent("api:team"); !ok {
		t.Fatal("named API profile did not route")
	}
}

func TestAPIProviderAgentDoesNotRetainFailedTurn(t *testing.T) {
	a := newAPIProviderAgent("team")
	_ = a.Command(context.Background(), t.TempDir(), "", "failed", "", "", "")
	_, _ = a.MapEvent([]byte(`{"event":"error","message":"nope"}`), time.Now())
	next := a.Command(context.Background(), t.TempDir(), "", "next", "", "", "")
	b, _ := io.ReadAll(next.Stdin)
	var req apiProviderTurnRequest
	_ = json.Unmarshal(b, &req)
	if len(req.Messages) != 0 {
		t.Fatalf("failed turn retained: %+v", req.Messages)
	}
}

func TestAPIProviderChatNeverClaimsResume(t *testing.T) {
	a := newAPIProviderAgent("team")
	var out strings.Builder
	if err := ChatViaAgent(context.Background(), a, ChatOpts{
		Project: "fixture", WorkingDir: t.TempDir(), ResumeID: "stale-session",
	}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "stale-session") {
		t.Fatalf("API chat claimed a resume: %s", out.String())
	}
	if !strings.Contains(out.String(), "context only while this pane is open") {
		t.Fatalf("pane-local notice missing: %s", out.String())
	}
}
