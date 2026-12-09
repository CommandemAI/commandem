package agents

import (
	"context"
	"encoding/json"
	"time"
)

// A watched Codex lane has one app-server process per user turn. Keep the
// tracker across turns, and let the process compact only after the provider
// finishes a turn and before the proxy starts the next queued turn.
type codexCompaction struct {
	tracker   *compactTracker
	hasQueued func() bool
}

func waitCodexCompaction(ctx context.Context, threadID, previousTurn string, backlog []codexRPC, incoming <-chan codexRPC) bool {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var compactionTurn string
	for {
		var message codexRPC
		if len(backlog) > 0 {
			message, backlog = backlog[0], backlog[1:]
		} else {
			select {
			case <-ctx.Done():
				return false
			case next, ok := <-incoming:
				if !ok {
					return false
				}
				message = next
			}
		}
		if message.Method != "item/completed" && message.Method != "turn/completed" {
			continue
		}
		var event struct {
			ThreadID string `json:"threadId"`
			TurnID   string `json:"turnId"`
			Item     struct {
				Type string `json:"type"`
			} `json:"item"`
			Turn struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"turn"`
		}
		if json.Unmarshal(message.Params, &event) != nil || event.ThreadID != threadID {
			continue
		}
		if message.Method == "item/completed" && event.Item.Type == "contextCompaction" &&
			event.TurnID != "" && event.TurnID != previousTurn {
			compactionTurn = event.TurnID
		}
		if message.Method == "turn/completed" && event.Turn.ID != "" && event.Turn.ID != previousTurn {
			return event.Turn.ID == compactionTurn && event.Turn.Status == "completed"
		}
	}
}

func (c *codexCompaction) afterTurn(ctx context.Context, result ChatEvent, turnID string,
	rpc func(string, any) (json.RawMessage, error), backlog *[]codexRPC, incoming <-chan codexRPC, emit func(ChatEvent)) {
	decision := c.tracker.Observe(result)
	if !decision.Send {
		return
	}
	if c.hasQueued() || ctx.Err() != nil {
		c.tracker.Unsent()
		return
	}
	// The RPC response acknowledges the request, not the compaction. Keep
	// the app-server alive until its own compaction turn reaches a terminal.
	_, err := rpc("thread/compact/start", map[string]string{"threadId": result.Session})
	confirmed := err == nil && waitCodexCompaction(ctx, result.Session, turnID, *backlog, incoming)
	// This is an internal provider turn. Reset the old usage without
	// emitting another user result or carrying pre-compaction counts.
	c.tracker.Observe(ChatEvent{Event: "result"})
	if ctx.Err() != nil {
		return
	}
	if confirmed {
		emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(), Text: decision.Disclosure()})
	} else {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex did not confirm automatic compaction. The current conversation is retained."})
	}
}
