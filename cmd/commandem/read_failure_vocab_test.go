package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Web, iOS and Android show one read-failure block: title, reason, Try again.
// The kinds, their order and their words are wire vocabulary; each shell
// asserts its own mapper against contract/vocab.json, and this pins the file.
func TestReadFailureVocabIsPinned(t *testing.T) {
	var v struct {
		Kinds  []string          `json:"read_failure_kinds"`
		Words  map[string]string `json:"read_failure_words"`
		Labels map[string]string `json:"read_failure_labels"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	want := []string{"offline", "refused", "timeout", "unauthorized", "server", "unknown"}
	if !reflect.DeepEqual(v.Kinds, want) {
		t.Errorf("read_failure_kinds = %v, want %v (order is significant)", v.Kinds, want)
	}
	if len(v.Words) != len(v.Kinds) {
		t.Errorf("read_failure_words has %d entries for %d kinds", len(v.Words), len(v.Kinds))
	}
	for _, k := range v.Kinds {
		w := v.Words[k]
		if w == "" {
			t.Errorf("read failure kind %q has no words", k)
		}
		if strings.Contains(w, "—") || strings.Contains(w, "–") {
			t.Errorf("read_failure_words[%q] has a dash character: %q", k, w)
		}
	}
	wantLabels := map[string]string{"title": "Could not load this", "retry": "Try again"}
	if !reflect.DeepEqual(v.Labels, wantLabels) {
		t.Errorf("read_failure_labels = %v, want %v", v.Labels, wantLabels)
	}
}
