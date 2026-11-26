package ownerask

import (
	"strings"
	"testing"
)

func TestParseStepNoteLeavesLegacyFencesVerbatim(t *testing.T) {
	text := "Keep this example.\n```text\n```owner-step\n````\n\n```options\nYes\nNo\n```"
	note, err := ParseStepNote(text)
	if err != nil || note.Text != text || len(note.Fields) != 0 || note.WhatHappensNext != "" {
		t.Errorf("legacy note changed: %+v, %v", note, err)
	}
}

func TestParseStepNoteRejectsUnsafeFields(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		want  string
	}{
		{"multiline path", `{"label":"Build", "value":"/out/build\nextra", "kind":"path"}`, "single-line"},
		{"fence-shaped copy", `{"label":"Build", "value":"  ` + "```options" + `", "kind":"copy"}`, "Markdown fence"},
		{"non-web link", `{"label":"Build", "value":"file:///out/build", "kind":"link"}`, "HTTP or HTTPS"},
		{"unknown kind", `{"label":"Build", "value":"/out/build", "kind":"open"}`, "kind must be"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := stepNoteFence + "\n" + `{"fields":[` + tc.field + `],"what_happens_next":"The lane resumes."}` + "\n```"
			_, err := ParseStepNote(text)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ParseStepNote error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTypedStepNoteFitsTheAdmiralBudget(t *testing.T) {
	field := Field{Label: "Artifact", Value: "file", Kind: FieldPath}
	for _, tc := range []struct {
		name   string
		fields []Field
		next   string
	}{
		{"too many fields", append(make([]Field, maxStepFields), field), "The lane resumes."},
		{"large label", []Field{{Label: strings.Repeat("x", maxLabelBytes+1), Value: "value", Kind: FieldInline}}, "The lane resumes."},
		{"large value", []Field{{Label: "Artifact", Value: strings.Repeat("x", maxValueBytes+1), Kind: FieldPath}}, "The lane resumes."},
		{"large next", []Field{field}, strings.Repeat("x", maxNextBytes+1)},
		{"aggregate render", []Field{
			{Label: "One", Value: strings.Repeat("x", maxValueBytes), Kind: FieldCopy},
			{Label: "Two", Value: strings.Repeat("x", maxValueBytes), Kind: FieldCopy},
		}, "The lane resumes."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			note := StepNote{Fields: tc.fields, WhatHappensNext: tc.next}
			if err := note.validate(); err == nil {
				t.Error("oversized typed note was accepted")
			}
		})
	}
}
