package agents

import (
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestTurnAgentRejectsUnsupportedInputWithoutExecuting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := &fakeAgent{}
	input := `{"images":["QUJD"]}
{"text":"analyze this","images":["QUJD"]}
{"type":"sidecar","id":"question-1","text":"side question"}
{"confirm_id":"request-1","decision":"allow","text":"not a prompt"}
{"text":"/compact"}
{"text":"valid prompt"}
`
	var out strings.Builder
	if err := ChatViaAgent(t.Context(), f, ChatOpts{Project: "input", WorkingDir: t.TempDir()}, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	if len(f.seenResume) != 1 {
		t.Fatalf("unsupported input executed: %d turns\n%s", len(f.seenResume), out.String())
	}
	var errors, sidecars int
	for _, line := range strings.Split(out.String(), "\n") {
		var e ChatEvent
		_ = json.Unmarshal([]byte(line), &e)
		if e.Event == "error" {
			errors++
		}
		if e.Event == "sidecar_error" && e.SidecarID == "question-1" {
			sidecars++
		}
	}
	if errors != 3 || sidecars != 1 {
		t.Fatalf("missing explicit rejections: errors=%d sidecars=%d\n%s", errors, sidecars, out.String())
	}
}

type interruptAgent struct{ fakeAgent }

func (f *interruptAgent) Command(ctx context.Context, dir, resume, prompt, model, mode, effort string) *exec.Cmd {
	if prompt == "wait" {
		return exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 30 & printf 'MSG\\n'; wait")
	}
	return f.fakeAgent.Command(ctx, dir, resume, prompt, model, mode, "")
}

func TestTurnAgentInterruptKeepsSessionAndAcceptsNextTurn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	in, w := io.Pipe()
	defer w.Close()
	defer in.Close()
	r, out := io.Pipe()
	defer r.Close()
	defer out.Close()
	done := make(chan error, 1)
	f := &interruptAgent{}
	go func() {
		done <- ChatViaAgent(ctx, f, ChatOpts{Project: "interrupt", WorkingDir: t.TempDir()}, in, out)
		out.Close()
	}()
	events := make(chan ChatEvent, 16)
	go func() {
		dec := json.NewDecoder(r)
		for {
			var e ChatEvent
			if dec.Decode(&e) != nil {
				return
			}
			events <- e
		}
	}()
	next := func(want string) ChatEvent {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Event == want {
					return e
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s", want)
				return ChatEvent{}
			}
		}
	}
	write := func(line string) {
		t.Helper()
		wrote := make(chan error, 1)
		go func() { _, err := io.WriteString(w, line); wrote <- err }()
		select {
		case err := <-wrote:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("input blocked while vendor was running")
		}
	}
	next("ready")
	write("{\"text\":\"wait\"}\n")
	next("session")
	write("{\"interrupt\":true}\n")
	e := next("error")
	if !strings.Contains(e.Message, "interrupted") {
		t.Fatalf("unexpected cancellation: %+v", e)
	}
	write("{\"text\":\"next\"}\n")
	if e := next("result"); e.Session != "S1" {
		t.Fatalf("lost session: %+v", e)
	}
	w.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if len(f.seenResume) != 1 || f.seenResume[0] != "S1" {
		t.Fatalf("next turn resume: %v", f.seenResume)
	}
}

type terminalAgent struct {
	fakeAgent
	script string
}

func (f *terminalAgent) Command(ctx context.Context, _, _, _, _, _, _ string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", f.script)
}

func TestTurnAgentReportsIncompleteAndFailedProcessesOnce(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"missing result", "printf 'MSG\n'"},
		{"failure after result", "printf 'MSG\nDONE\n'; exit 7"},
		{"oversized output", "head -c 17000000 /dev/zero; sleep 30"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var out strings.Builder
			f := &terminalAgent{script: tc.script}
			if err := ChatViaAgent(ctx, f, ChatOpts{Project: "terminal", WorkingDir: t.TempDir()}, strings.NewReader("{\"text\":\"go\"}\n"), &out); err != nil {
				t.Fatal(err)
			}
			var terminal []ChatEvent
			for _, line := range strings.Split(out.String(), "\n") {
				var e ChatEvent
				_ = json.Unmarshal([]byte(line), &e)
				if e.Event == "error" || e.Event == "result" {
					terminal = append(terminal, e)
				}
			}
			if len(terminal) != 1 || terminal[0].Event != "error" {
				t.Fatalf("expected one terminal error, got %+v", terminal)
			}
			if tc.name == "oversized output" && !strings.Contains(terminal[0].Message, "reading turn output") {
				t.Fatalf("scanner failure was hidden by teardown: %+v", terminal[0])
			}
		})
	}
}
