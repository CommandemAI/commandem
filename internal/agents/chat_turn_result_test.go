package agents

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type chatResultReceiver func(ChatEvent)

func (receive chatResultReceiver) Write(data []byte) (int, error) {
	var event ChatEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return 0, err
	}
	receive(event)
	return len(data), nil
}

func TestClaudeSingleResultClearsWaitingStateForOverlappingInputs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	bin := filepath.Join(home, "claude")
	const fake = `#!/bin/sh
set -e
printf '%s\n' '{"type":"system","subtype":"init","session_id":"fixture-session"}'
IFS= read -r first
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"first input received"}]}}'
IFS= read -r second
case "$first:$second" in
  *fixture-first*:*fixture-second*) ;;
  *) exit 45 ;;
esac
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"fixture-session","stop_reason":"end_turn"}'
IFS= read -r ignored
`
	if err := os.WriteFile(bin, []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	in, input := io.Pipe()
	defer in.Close()
	defer input.Close()
	firstRead := make(chan struct{}, 1)
	go func() {
		_, _ = io.WriteString(input, "{\"text\":\"fixture-first\",\"id\":\"first\"}\n")
		select {
		case <-firstRead:
			_, _ = io.WriteString(input, "{\"text\":\"fixture-second\",\"id\":\"second\"}\n")
		case <-ctx.Done():
		}
	}()
	const project, owner = "overlap-fixture", "fixture-owner"
	var mid, results int
	var waiting bool
	var storeError error
	_ = Chat(ctx, ChatOpts{Project: project, WorkingDir: t.TempDir(), approvalConversation: owner}, in, chatResultReceiver(func(event ChatEvent) {
		switch {
		case event.Event == "message" && strings.Contains(event.Text, "first input received"):
			firstRead <- struct{}{}
		case event.Event == "accepted_mid_turn":
			mid++
		case event.Event == "result":
			results++
			if store, err := LoadStore(); err != nil {
				storeError = err
			} else if state := store.Get(project); state != nil {
				waiting = state.ChatWaitingOwners[owner] == "claude"
			}
			cancel()
		}
	}))
	if mid != 1 || results != 1 || storeError != nil {
		t.Fatalf("fixture must receive one mid-turn acknowledgement and one result, got %d/%d, store error %v", mid, results, storeError)
	}
	if !waiting {
		t.Fatal("the provider result reached the client but did not publish the chat's waiting-input state")
	}
}
