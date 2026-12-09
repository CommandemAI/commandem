package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// Fable note 5 (2026-12-08): deleting `defer g.yolo.endChat()` in Chat left
// every test green, so a chat could exit with its YOLO record still reading
// as live. A real Custom auto chat arms YOLO from the app's line, runs one
// turn and exits; its grant record must then be ended with chat_ended.
func TestYOLOGrantEndsWhenTheChatExits(t *testing.T) {
	home, _, _ := gateFixture(t)
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	yolo, err := json.Marshal(map[string]any{"type": "yolo", "op": "on", "grant": map[string]any{
		"id": "yolo-endchat", "scope": "tab", "expires_at": exp}})
	if err != nil {
		t.Fatal(err)
	}
	opts := customAutoOpts()
	opts.Project, opts.WorkingDir, opts.NoSeed = "endchat-fixture", home, true
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var out bytes.Buffer
	in := strings.NewReader(string(yolo) + "\n" + `{"text":"hi"}` + "\n")
	if err := Chat(ctx, opts, in, &out); err != nil && ctx.Err() != nil {
		t.Fatalf("chat did not finish: %v", err)
	}
	if !strings.Contains(out.String(), "YOLO is on") {
		t.Fatalf("INVALID_INSTRUMENT: YOLO never armed in the chat:\n%s", out.String())
	}
	doc, err := timedgrant.NewStore(filepath.Join(support.Dir(), "yolo_grants.json"), nil).Load()
	if err != nil {
		t.Fatalf("INVALID_INSTRUMENT: grant record unreadable: %v", err)
	}
	for _, g := range doc.Grants {
		if g.ID != "yolo-endchat" {
			continue
		}
		if g.EndedAt == nil || g.EndReason != timedgrant.EndChatEnded {
			t.Fatalf("the chat exited but its YOLO grant still reads live: ended=%v reason=%q", g.EndedAt, g.EndReason)
		}
		return
	}
	t.Fatalf("INVALID_INSTRUMENT: no grant record for the armed chat: %+v", doc.Grants)
}
