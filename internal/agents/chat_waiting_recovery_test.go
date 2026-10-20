package agents

import (
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type waitingGateAgent struct {
	fakeAgent
	gates chan chan struct{}
}

func (f *waitingGateAgent) Command(ctx context.Context, dir, sid, prompt, model, mode, effort string) *exec.Cmd {
	release := make(chan struct{})
	select {
	case f.gates <- release:
	case <-ctx.Done():
	}
	select {
	case <-release:
	case <-ctx.Done():
	}
	return f.fakeAgent.Command(ctx, dir, sid, prompt, model, mode, effort)
}

func TestChatWaitingArchivedRecovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	in, write := io.Pipe()
	read, out := io.Pipe()
	f := &waitingGateAgent{gates: make(chan chan struct{}, 2)}
	events := make(chan ChatEvent, 32)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer close(events)
		dec := json.NewDecoder(read)
		for {
			var e ChatEvent
			if dec.Decode(&e) != nil {
				return
			}
			select {
			case events <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	done := make(chan struct{})
	var result error
	go func() {
		defer close(done)
		result = ChatViaAgent(ctx, f, ChatOpts{Project: "wait-fixture", WorkingDir: home, NoSeed: true}, in, out)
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
			t.Error("owned proxy not joined")
		}
		select {
		case <-readerDone:
		case <-time.After(3 * time.Second):
			t.Error("owned decoder not joined")
		}
	})
	next := func(want string) {
		t.Helper()
		for {
			select {
			case e, ok := <-events:
				if !ok {
					t.Fatalf("stream ended before %s", want)
				}
				if e.Event == want {
					return
				}
			case <-ctx.Done():
				t.Fatalf("missing %s: %v", want, ctx.Err())
			}
		}
	}
	observe := func(want bool) {
		t.Helper()
		store, err := LoadStore()
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(store.Get("wait-fixture"))
		if err != nil {
			t.Fatal(err)
		}
		var row struct {
			Waiting bool   `json:"chat_waiting_input"`
			Agent   string `json:"chat_waiting_agent"`
			Claude  bool   `json:"waiting_input"`
		}
		if err := json.Unmarshal(b, &row); err != nil {
			t.Fatal(err)
		}
		if row.Waiting != want {
			t.Fatalf("provider-neutral waiting=%t, want %t", row.Waiting, want)
		}
		if want && row.Agent != "fake" {
			t.Fatalf("waiting provider=%q", row.Agent)
		}
		if row.Claude {
			t.Fatal("non-Claude wait contaminated Claude transcript state")
		}
	}
	next("hello")
	next("ready")
	observe(false)
	for i := 0; i < 2; i++ {
		if _, err := io.WriteString(write, "{\"text\":\"synthetic waiting turn\"}\n"); err != nil {
			t.Fatal(err)
		}
		var release chan struct{}
		select {
		case release = <-f.gates:
		case <-ctx.Done():
			t.Fatal("Command admission missing")
		}
		observe(false)
		close(release)
		next("result")
		observe(true)
	}
	_ = write.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("normal proxy completion missing")
	}
	if result != nil {
		t.Fatal(result)
	}
	observe(false)
}
