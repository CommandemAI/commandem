package agents

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
)

func TestLocalResolvedModelSurvivesCanonicalSessionAnnouncement(t *testing.T) {
	for _, model := range []string{"qwen3:8b", "granite3.3:8b"} {
		t.Run(model, func(t *testing.T) {
			// This is the real per-turn stdout adapter. No server or provider is invoked.
			cmd := exec.CommandContext(context.Background(), "/bin/sh", "-c", `printf '%s\n' "$1" '{"event":"result","text":"fixture"}'`, "fixture",
				`{"event":"session","session_id":"same-chat","model":"`+model+`"}`)
			var sessions []ChatEvent
			id, err := runResumePerTurnCmd(context.Background(), localAgent{}, cmd, "same-chat", func(e ChatEvent) {
				if e.Event == "session" {
					sessions = append(sessions, e)
				}
			})
			if err != nil || id != "same-chat" {
				t.Fatalf("turn: id=%q err=%v", id, err)
			}
			if len(sessions) != 1 || sessions[0].Model != model {
				t.Fatalf("one canonical session must retain the actual model: %+v", sessions)
			}
		})
	}
}

func TestLocalWatchedTurnReportsResolvedModel(t *testing.T) {
	root := localToolFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fixture\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", server.URL+"/v1")
	var sessions []ChatEvent
	_, err := runLocalToolTurn(t.Context(), ChatOpts{Project: "fixture", WorkingDir: root, Model: "qwen3:8b"}, "", "fixture", func(e ChatEvent) {
		if e.Event == "session" {
			sessions = append(sessions, e)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Model != "qwen3:8b" {
		t.Fatalf("watched session lost actual model: %+v", sessions)
	}
}
