package agents

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type delayedChatTurn struct {
	entered chan struct{}
	release chan struct{}
}

func (r delayedChatTurn) Read(p []byte) (int, error) {
	close(r.entered)
	<-r.release
	return copy(p, "{\"text\":\"synthetic turn\"}\n"), io.EOF
}

func TestChatCancellationDoesNotWriteLateInput(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	bin := filepath.Join(home, "claude-fake")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nIFS= read -r _\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	input := delayedChatTurn{entered: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-input.release:
		default:
			close(input.release)
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	chatDone := make(chan error, 1)
	go func() {
		chatDone <- Chat(ctx, ChatOpts{
			Project: "cancel-input", WorkingDir: home, approvalConversation: "cancel-input-fixture",
		}, input, io.Discard)
	}()
	select {
	case <-input.entered:
	case err := <-chatDone:
		t.Fatalf("Chat returned before the classifier read input: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the classifier never read the turn")
	}
	cancel()
	select {
	case err := <-chatDone:
		if err != nil {
			t.Fatalf("Chat returned a cancellation error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Chat failed to return with borrowed input still blocked")
	}

	// A caller may release an in-flight read after the chat and provider have
	// stopped. The classifier must not start processing that buffered turn.
	close(input.release)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(home, "chat_events.log"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `conversation="cancel-input-fixture" stage=input_accepted`) {
			t.Fatal("classifier accepted and wrote a turn after Chat returned")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
