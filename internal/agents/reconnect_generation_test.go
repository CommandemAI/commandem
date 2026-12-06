package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReconnectGenerationMatchesWireVocabulary(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vocab struct {
		Field string `json:"chat_reconnect_generation_field"`
	}
	if err := json.Unmarshal(data, &vocab); err != nil {
		t.Fatal(err)
	}
	event, err := json.Marshal(ChatEvent{Event: "reconnecting", ReconnectGeneration: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	var output map[string]any
	if err := json.Unmarshal(event, &output); err != nil || output[vocab.Field] != "fixture" {
		t.Fatalf("event field %q drifted: %s (%v)", vocab.Field, event, err)
	}
	control, err := json.Marshal(map[string]any{"retry_now": true, vocab.Field: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	var input reconnectRetryControl
	if err := json.Unmarshal(control, &input); err != nil || !input.RetryNow || input.Generation != "fixture" {
		t.Fatalf("control field %q drifted: %+v (%v)", vocab.Field, input, err)
	}
}

func TestReconnectRetryGateAdmitsCurrentGenerationAndLegacy(t *testing.T) {
	var gate reconnectRetryGate
	old, _ := gate.begin()
	gate.end()
	gate.offer(old)
	current, signal := gate.begin()
	gate.offer(old)
	select {
	case <-signal:
		t.Fatal("old retry skipped the current wait")
	default:
	}
	gate.offer(current)
	select {
	case <-signal:
	default:
		t.Fatal("matching retry did not skip the wait")
	}
	gate.offer("")
	select {
	case <-signal:
	default:
		t.Fatal("legacy retry did not skip the active wait")
	}
}
