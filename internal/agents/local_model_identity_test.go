package agents

import (
	"context"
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
