package contract

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestChatActivityCountsRoundTripAdditive(t *testing.T) {
	const raw = `{"role":"assistant","text":"Synthetic answer","details":[{"kind":"thinking","title":"Thinking","text":"","failed":false,"stepCount":120}],"earlierSteps":10}`
	var message ChatMessage
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(raw), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("optional activity count metadata lost: got %s", encoded)
	}
}

func TestChatActivityLegacyZeroShapeUnchanged(t *testing.T) {
	const legacy = `{"role":"assistant","text":"Synthetic answer","details":[{"kind":"thinking","title":"Thinking","text":"","failed":false}]}`
	message := ChatMessage{Role: "assistant", Text: "Synthetic answer", Details: []ChatDetail{{Kind: "thinking", Title: "Thinking", Text: ""}}}
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != legacy {
		t.Fatalf("zero/default activity metadata changed legacy shape: %s", encoded)
	}
	var decoded ChatMessage
	if err := json.Unmarshal([]byte(legacy), &decoded); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(decoded)
	if err != nil || string(again) != legacy {
		t.Fatalf("legacy roundtrip changed: %s %v", again, err)
	}
}
