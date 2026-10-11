package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"
	"sync/atomic"
	"testing"
)

type identifiedClaudeWriter struct {
	bytes.Buffer
	fail bool
}

func (w *identifiedClaudeWriter) Write(p []byte) (int, error) {
	if w.fail {
		return 0, io.ErrClosedPipe
	}
	return w.Buffer.Write(p)
}
func (w *identifiedClaudeWriter) Close() error { return nil }

func TestClaudeIdentifiedDeliveryBatchAndWriteFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "batch", true: "write-failure"}[fail], func(t *testing.T) {
			turns := make(chan []byte, 2)
			for _, id := range []string{"first", "second"} {
				body, _ := claudeUserMessage(id, nil)
				wrapped, _ := json.Marshal(map[string]any{"commandem_id": id, "commandem_input": json.RawMessage(body)})
				turns <- wrapped
			}
			close(turns)
			writer := &identifiedClaudeWriter{fail: fail}
			var pending atomic.Int32
			pending.Store(2)
			var sent atomic.Bool
			var events []ChatEvent
			sendTurns(context.Background(), writer, turns, func(e ChatEvent) { events = append(events, e) }, &sent, &pending, &sync.Mutex{}, make(chan struct{}))
			if !fail {
				if pending.Load() != 1 || !sent.Load() {
					t.Fatal("batch accounting")
				}
				if bytes.Contains(writer.Bytes(), []byte("commandem_")) || !bytes.Contains(writer.Bytes(), []byte(`first\n\nsecond`)) {
					t.Fatal(writer.String())
				}
			} else if sent.Load() {
				t.Fatal("failed write marked sent")
			}
			counts := map[string]int{}
			for _, e := range events {
				if e.Event == "input_delivered" || e.Event == "steer_failed" {
					counts[e.UserMessageID]++
					if fail != (e.Event == "steer_failed") {
						t.Fatal(e)
					}
				}
			}
			if counts["first"] != 1 || counts["second"] != 1 {
				t.Fatal(counts)
			}
		})
	}
}
