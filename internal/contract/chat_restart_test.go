package contract

import (
	"encoding/json"
	"maps"
	"os"
	"testing"
)

func TestChatRestartVocabularyMatches(t *testing.T) {
	data, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocabulary struct {
		Restart map[string]string `json:"chat_restart"`
	}
	if err := json.Unmarshal(data, &vocabulary); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"event": ChatRestartEvent, "automatic_reason": ChatRestartAutomaticReason}
	if !maps.Equal(vocabulary.Restart, want) {
		t.Fatalf("chat_restart = %v, want %v", vocabulary.Restart, want)
	}
}
