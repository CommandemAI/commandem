package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// Mission 1328: the real Codex approval/steer proxy path (fake codex via
// COMMANDEM_CODEX_BIN, steering capability on) must turn a note that arrives
// while the lane is IDLE into exactly one new turn. A steer is only for a
// running turn; an idle steer-shaped line and a plain note both start a turn.
func TestCodexIdleNoteStartsOneTurnNotASteer(t *testing.T) {
	for _, line := range []string{`{"text":"NOTE"}`, `{"type":"steer","id":"late","text":"NOTE"}`} {
		trace := codexSteeringFixture(t, "complete-before-steer")
		ctx, cancel := contextWithTimeout(t, 8*time.Second)
		input, writer := io.Pipe()
		output, receiver := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- ChatViaAgent(ctx, codexAgent{}, ChatOpts{Project: "idle-steer", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, input, receiver)
			receiver.Close()
		}()
		results, noteSeen, sent := 0, 0, false
		sc := bufio.NewScanner(output)
		for sc.Scan() {
			var e ChatEvent
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			if e.Event == "ready" {
				_, _ = io.WriteString(writer, `{"text":"BASELINE"}`+"\n")
			}
			if e.Event == "message" && e.Text == "NOTE" {
				noteSeen++
			}
			if e.Event == "result" {
				results++
				if results == 1 && !sent {
					sent = true
					go func() {
						time.Sleep(400 * time.Millisecond) // the lane is idle now
						_, _ = io.WriteString(writer, line+"\n")
					}()
				}
				if results == 2 {
					cancel()
					break
				}
			}
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("proxy did not close")
		}
		b, _ := os.ReadFile(trace)
		if results != 2 || noteSeen != 1 || strings.Count(string(b), `"Method":"turn/start"`) != 2 || strings.Count(string(b), `"Method":"turn/steer"`) != 0 {
			t.Fatalf("idle note %s: results=%d noteSeen=%d trace=%s", line, results, noteSeen, b)
		}
		_ = writer.Close()
		_ = input.Close()
		_ = output.Close()
	}
}

func contextWithTimeout(t *testing.T, d time.Duration) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(t.Context(), d)
}
