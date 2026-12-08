package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// TestYOLOVocabMatchesContract pins the YOLO toggle's vocabulary (package YO-1)
// against contract/vocab.json: scopes, expiries, end reasons, publishing
// classes and the label strings. The Swift side asserts the same keys. YOLO is
// not a chat mode, so chat_modes is deliberately not touched.
func TestYOLOVocabMatchesContract(t *testing.T) {
	var v struct {
		Scopes  []string          `json:"yolo_scopes"`
		Expiry  []string          `json:"yolo_expiries"`
		Ends    []string          `json:"yolo_end_reasons"`
		Classes []string          `json:"publishing_classes"`
		Labels  map[string]string `json:"yolo_labels"`
		Modes   []string          `json:"chat_modes"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "yolo_scopes", timedgrant.AllScopes(), v.Scopes)
	assertSetEqual(t, "yolo_expiries", timedgrant.AllExpiries(), v.Expiry)
	assertSetEqual(t, "yolo_end_reasons", timedgrant.AllEndReasons(), v.Ends)
	assertSetEqual(t, "publishing_classes", agentpolicy.PublishingClasses(), v.Classes)
	want := agentpolicy.YOLOLabels()
	if len(v.Labels) != len(want) {
		t.Errorf("yolo_labels: %d fixture labels vs %d Go labels", len(v.Labels), len(want))
	}
	for k, w := range want {
		if v.Labels[k] != w {
			t.Errorf("yolo_labels[%q] = %q, want %q", k, v.Labels[k], w)
		}
		if strings.ContainsAny(w, "—–") {
			t.Errorf("yolo_labels[%q] has a dash character", k)
		}
	}
	for _, m := range v.Modes {
		if strings.EqualFold(m, "yolo") {
			t.Errorf("chat_modes lists %q: YOLO is a toggle, not a mode", m)
		}
	}
}
