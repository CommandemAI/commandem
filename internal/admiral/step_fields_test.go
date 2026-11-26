package admiral

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/ownerask/stepnote"
	"github.com/CommandemAI/commandem/internal/rules"
)

func TestTypedOwnerStepFieldsAreProjectedAndRendered(t *testing.T) {
	s := step("alpha", "t-1", "", rules.StepKindDecision)
	s.Note = "Choose a result.\n\n```owner-step\n" + `{
  "fields": [
    {"label":"Artifact", "value":"/workspace/Release Files/Build.zip", "kind":"path"},
    {"label":"Version", "value":"2.0", "kind":"inline"},
    {"label":"Reference", "value":"abc123", "kind":"copy"},
    {"label":"Console", "value":"https://example.invalid/builds", "kind":"link"}
  ],
  "what_happens_next": "The lane records the selected result."
}` + "\n```\n\n```options\nApprove\nDecline\n```"
	q := BuildStepQueue([]rules.OwnerStep{s}, time.Time{}, "Admiral")
	r := q.Steps[0]
	if q.NextID != s.ID() || r.Note != s.Note || !slices.Equal(r.Options, []string{"Approve", "Decline"}) {
		t.Errorf("pending row changed note or options: %+v", r)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Fields []struct {
			Label string `json:"label"`
			Value string `json:"value"`
			Kind  string `json:"kind"`
		} `json:"fields"`
		WhatHappensNext string `json:"what_happens_next"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Fields) != 4 || wire.WhatHappensNext != "The lane records the selected result." {
		t.Fatalf("missing typed row projection: %s", data)
	}
	path := wire.Fields[0]
	if path.Label != "Artifact" || path.Value != "/workspace/Release Files/Build.zip" || path.Kind != "path" {
		t.Errorf("incorrect projected path: %+v", path)
	}
	for _, fragment := range []string{
		"```text\n/workspace/Release Files/Build.zip\n```", "**Version** 2.0", "```text\nabc123\n```",
		"[Console](<https://example.invalid/builds>)", "**What happens next**\nThe lane records the selected result.",
		"```options\nApprove\nDecline\n```",
	} {
		if !strings.Contains(r.Message, fragment) {
			t.Errorf("Admiral message lacks %q:\n%s", fragment, r.Message)
		}
	}
	if strings.Contains(r.Message, "```owner-step") || strings.Contains(r.Message, "```text\n2.0") {
		t.Errorf("raw typed block or inline value rendered as code:\n%s", r.Message)
	}
}

func TestTypedOwnerStepMissingNextDoesNotBlockQueue(t *testing.T) {
	invalid := step("alpha", "t-1", "", rules.StepKindDecision)
	invalid.Note = "```owner-step\n" + `{"fields":[{"label":"Artifact","value":"/workspace/out","kind":"path"}]}` + "\n```"
	valid := step("beta", "t-2", "", rules.StepKindDecision)
	q := BuildStepQueue([]rules.OwnerStep{invalid, valid}, time.Time{}, "Admiral")
	r := q.Steps[0]
	if q.NextID != valid.ID() || r.Message != "" || q.Awaiting != 0 {
		t.Errorf("invalid note was queued or blocked the next valid step: %+v", q)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		NoteError string `json:"note_error"`
	}
	if err := json.Unmarshal(data, &wire); err != nil || !strings.Contains(wire.NoteError, "what_happens_next") {
		t.Errorf("invalid note diagnostics %s, %v", data, err)
	}
}

func TestLegacyOwnerStepJSONUnchanged(t *testing.T) {
	s := step("alpha", "t-1", "", rules.StepKindDecision)
	s.Note = "Pick a result.\nOptions:\n- Apply\n- Wait"
	data, err := json.MarshalIndent(BuildStepQueue([]rules.OwnerStep{s}, time.Time{}, "Admiral"), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/owner-step-legacy.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != strings.TrimSpace(string(want)) {
		t.Errorf("legacy queue JSON changed:\ngot  %s\nwant %s", data, want)
	}
}

func TestTypedOwnerStepKeepsCopyBlockWhenProseIsClipped(t *testing.T) {
	s := step("alpha", "t-1", "", rules.StepKindDecision)
	const path = "/workspace/Release Files/Build.zip"
	s.Note = strings.Repeat("Long prose. ", 150) + "\n```owner-step\n" + `{
	  "fields": [{"label":"Artifact","value":"` + path + `","kind":"path"}],
	  "what_happens_next": "The lane records the result."
	}` + "\n```"
	q := BuildStepQueue([]rules.OwnerStep{s}, time.Time{}, "Admiral")
	_, payload, _ := strings.Cut(q.Steps[0].Message, "Project: alpha | Kind: decision\n\n")
	copyBlock := "```text\n" + path + "\n```"
	if !strings.Contains(payload, copyBlock) || !strings.HasSuffix(payload, "...") || len(payload) > stepnote.MaxStepNoteMessageBytes {
		t.Errorf("typed note payload was not clipped around an intact copy block: %d bytes, %q", len(payload), payload)
	}
}

func TestAdmiralQueueDoesNotEchoLegacyCredentialNote(t *testing.T) {
	secret := "ghp_" + strings.Repeat("S", 36)
	legacy := step("alpha", "t-1", "", rules.StepKindTask)
	legacy.Note = "Old note " + secret
	next := step("beta", "t-2", "", rules.StepKindTask)
	q := BuildStepQueue([]rules.OwnerStep{legacy, next}, time.Time{}, "Admiral")
	if q.NextID != next.ID() || q.Steps[0].Message != "" || !strings.Contains(q.Steps[0].NoteError, "note prose") {
		t.Error("legacy credential note was eligible to be asked or suppressed the next step")
	}
	b, err := json.Marshal(q)
	if err != nil || strings.Contains(string(b), secret) {
		t.Error("credential leaked in the Admiral queue result")
	}
}
