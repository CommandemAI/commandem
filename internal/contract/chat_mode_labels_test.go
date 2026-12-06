package contract

import (
	"encoding/json"
	"maps"
	"os"
	"testing"
)

func TestChatModeDisplayLabelsMatchVocabulary(t *testing.T) {
	data, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocabulary struct {
		Labels map[string]string `json:"chat_mode_display_labels"`
	}
	if err := json.Unmarshal(data, &vocabulary); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"guarded_auto":                  ChatModeLabelGuardedAuto,
		"full_auto":                     ChatModeLabelFullAuto,
		"gemini_yolo":                   ChatModeLabelGeminiYOLO,
		"claude_auto":                   ChatModeLabelClaudeAuto,
		"antigravity_full_auto_preview": ChatModeLabelAntigravityFullAutoPreview,
	}
	if !maps.Equal(vocabulary.Labels, want) {
		t.Fatalf("display labels = %v, want %v", vocabulary.Labels, want)
	}
}
