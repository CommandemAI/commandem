// All inputs are test-owned synthetic data.
package approvalexplain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

var fixtureNow = time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)

func fixtureEvent(id, outcome, source string) interactionevents.Event {
	return interactionevents.Event{SchemaVersion: 1, ID: id, ApprovalID: id,
		Family: "approval", Stage: "resolved", Outcome: outcome, Source: source,
		Provider: "claude", ActionClass: "command", Scope: "once", Surface: "chat",
		ObservedAt: fixtureNow, Producer: "go_proxy", Redaction: "content-free"}
}

func fixtureBytes(t *testing.T, events ...interactionevents.Event) []byte {
	t.Helper()
	var data []byte
	for _, event := range events {
		if err := event.Validate(); err != nil {
			t.Fatal("INVALID: synthetic event failed validation")
		}
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal("INVALID: synthetic event encoding failed")
		}
		data = append(append(data, encoded...), '\n')
	}
	return data
}

func fixtureFile(t *testing.T, dir string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, GoJournal.filename())
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal("INVALID: private fixture write failed")
	}
	return path
}

func fixtureResult(events ...interactionevents.Event) ReadResult {
	return ReadResult{Coverage: Coverage{Source: GoJournal, Status: "readable"}, events: events}
}
