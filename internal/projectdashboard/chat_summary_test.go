package projectdashboard

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestOverviewDisclosesItsRecordedChatCheckScope(t *testing.T) {
	root := t.TempDir()
	d := Collect(context.Background(), registry.ProjectConfig{Name: "Fixture", WorkingDir: t.TempDir()}, Paths{Snapshot: filepath.Join(root, "snapshot-cache.json")}, time.Now())
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Chat *struct {
			Status string `json:"status"`
			Linked int    `json:"linked"`
		} `json:"chat_checks"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Chat == nil || wire.Chat.Status != "available" || wire.Chat.Linked != 0 {
		t.Fatalf("Overview cannot distinguish zero linked checked chats from unmeasured historical chats: %s", b)
	}
}
