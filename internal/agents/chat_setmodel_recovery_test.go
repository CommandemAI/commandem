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

// The real proxy, with an owned finite CLI stand-in, proves delivery rather
// than merely testing the model-switch bookkeeping in isolation.
func TestChatLiveModelSwitchArchivedRecovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS", "1")
	count := filepath.Join(home, "spawns")
	log := filepath.Join(home, "input")
	t.Setenv("CM_SETMODEL_COUNT", count)
	t.Setenv("CM_SETMODEL_LOG", log)
	bin := filepath.Join(home, "claude")
	script := `#!/bin/sh
printf 'spawn\n' >> "$CM_SETMODEL_COUNT"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"owned-switch","model":"opus"}'
IFS= read -r ctl || exit 0
printf '%s\n' "$ctl" >> "$CM_SETMODEL_LOG"
rid=${ctl#*\"request_id\":\"}
rid=${rid%%\"*}
printf '{"type":"control_response","response":{"subtype":"success","request_id":"%s"}}\n' "$rid"
IFS= read -r turn || exit 0
printf '%s\n' "$turn" >> "$CM_SETMODEL_LOG"
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"owned-switch","result":"synthetic result"}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	in, write := io.Pipe()
	read, out := io.Pipe()
	events := make(chan ChatEvent, 32)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer close(events)
		decoder := json.NewDecoder(read)
		for {
			var event ChatEvent
			if decoder.Decode(&event) != nil {
				return
			}
			select {
			case events <- event:
			case <-ctx.Done():
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() {
		done <- Chat(ctx, ChatOpts{Project: "owned-switch", WorkingDir: home, Model: "opus", NoSeed: true}, in, out)
		_ = out.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = write.Close()
		_ = in.Close()
		_ = read.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("owned Chat did not join")
		}
		select {
		case <-readerDone:
		case <-time.After(3 * time.Second):
			t.Error("owned event reader did not join")
		}
	})
	next := func(want string) ChatEvent {
		t.Helper()
		for {
			select {
			case event, ok := <-events:
				if !ok {
					t.Fatalf("stream ended before %s", want)
				}
				if event.Event == want {
					return event
				}
			case <-ctx.Done():
				t.Fatalf("missing %s: %v", want, ctx.Err())
			}
		}
	}
	hello := next("hello")
	if !strings.Contains(strings.Join(hello.Capabilities, ","), "interrupt") {
		t.Fatal("healthy existing capability absent")
	}
	if !strings.Contains(strings.Join(hello.Capabilities, ","), "set_model") {
		t.Fatal("real Chat hello lacks archived set_model capability")
	}
	if _, err := io.WriteString(write, "{\"type\":\"set_model\",\"model\":\"sonnet\",\"id\":\"owned-ack\"}\n"); err != nil {
		t.Fatal(err)
	}
	ack := next("model_set")
	if ack.SidecarID != "owned-ack" || ack.Model != "sonnet" {
		t.Fatalf("wrong switch ACK: %+v", ack)
	}
	if _, err := io.WriteString(write, "{\"text\":\"synthetic following turn\"}\n"); err != nil {
		t.Fatal(err)
	}
	next("result")
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	spawns, err := os.ReadFile(count)
	if err != nil || string(spawns) != "spawn\n" {
		t.Fatalf("expected one owned process, got %q (%v)", spawns, err)
	}
	data, err := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], `"subtype":"set_model"`) || !strings.Contains(lines[1], "synthetic following turn") {
		t.Fatalf("switch-before-turn delivery missing: %q (%v)", data, err)
	}
}
