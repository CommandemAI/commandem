package stepnote

import (
	"strings"
	"testing"
)

func TestParseStepNoteLeavesLegacyFencesVerbatim(t *testing.T) {
	text := "Keep this example.\n```text\n```owner-step\n````\n\n```options\nYes\nNo\n```"
	note, err := Parse(text)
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
			_, err := Parse(text)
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

func TestParseRejectsAmbiguousStructuredContent(t *testing.T) {
	for _, body := range []string{
		`{"fields":[],"what_happens_next":"The lane resumes.","extra":"ignored"}`,
		`{"fields":[{"label":"Tag","value":"hidden","value":"visible","kind":"inline"}],"what_happens_next":"The lane resumes."}`,
		`{"fields":[],"what_happens_next":"hidden","What_Happens_Next":"The lane resumes."}`,
	} {
		_, err := Parse(stepNoteFence + "\n" + body + "\n```")
		if err == nil || err.Error() != "invalid owner-step JSON" {
			t.Error("ambiguous owner-step JSON lacked a content-free refusal")
		}
	}
}

func TestExplicitShortPasswordRefusesEvenIfFieldIsMarkedAsPath(t *testing.T) {
	value := "tiny" + "42"
	note := StepNote{Fields: []Field{{Label: "Database password", Value: value, Kind: FieldPath}}}
	err := checkCredentials(note)
	if err == nil || !strings.Contains(err.Error(), "field 1") || strings.Contains(err.Error(), value) {
		t.Error("short password labeled as a path did not safely refuse")
	}
	note = StepNote{Text: "Password: " + value}
	if err := checkCredentials(note); err == nil || !strings.Contains(err.Error(), "note prose") || strings.Contains(err.Error(), value) {
		t.Error("short password assignment did not safely refuse")
	}
}
