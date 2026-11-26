// Package stepnote parses and renders notes shared by roadmap storage and the Admiral.
package stepnote

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

const stepNoteFence = "```owner-step"

// MaxStepNoteMessageBytes is the Admiral chat budget for note content.
const MaxStepNoteMessageBytes = 1200

const (
	maxStepFields = 8
	maxLabelBytes = 96
	maxValueBytes = 768
	maxNextBytes  = 256
)

// FieldKind determines how an owner-step field appears in the Admiral chat.
type FieldKind string

const (
	FieldCopy   FieldKind = "copy"
	FieldLink   FieldKind = "link"
	FieldPath   FieldKind = "path"
	FieldInline FieldKind = "inline"
)

// Field describes a single labeled value in a typed owner-step note.
type Field struct {
	Label string    `json:"label"`
	Value string    `json:"value"`
	Kind  FieldKind `json:"kind"`
}

// StepNote contains a note's prose and optional typed fields. In a roadmap
// task note, the structured fields are one JSON object inside an owner-step
// Markdown fence. Unfenced notes keep their original text and behavior.
type StepNote struct {
	Text            string  `json:"-"`
	Fields          []Field `json:"fields"`
	WhatHappensNext string  `json:"what_happens_next"`
}

// Parse removes the typed block from the prose and validates its fields.
// Legacy notes are returned verbatim. A literal owner-step fence inside another
// Markdown code block does not opt in to the typed format.
func Parse(text string) (StepNote, error) {
	if !strings.Contains(text, stepNoteFence) {
		return checkedNote(StepNote{Text: text}, false)
	}
	lines := strings.Split(text, "\n")
	var note *StepNote
	var prose []string
	inFence := false
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if inFence || line != stepNoteFence {
			if strings.HasPrefix(line, "```") {
				inFence = !inFence
			}
			prose = append(prose, lines[i])
			continue
		}
		if note != nil {
			return StepNote{}, invalidNote(text, "owner step note allows one owner-step block")
		}
		start := i + 1
		for i = start; i < len(lines) && strings.TrimSpace(lines[i]) != "```"; i++ {
		}
		if i == len(lines) {
			return StepNote{}, invalidNote(text, "owner-step block needs a closing fence")
		}
		note = new(StepNote)
		if err := privacyrecovery.DecodeStrictJSON([]byte(strings.Join(lines[start:i], "\n")), note); err != nil {
			return StepNote{}, invalidNote(text, "invalid owner-step JSON")
		}
	}
	if note == nil {
		return checkedNote(StepNote{Text: text}, false)
	}
	note.Text = strings.Join(prose, "\n")
	return checkedNote(*note, true)
}

func checkedNote(note StepNote, typed bool) (StepNote, error) {
	if err := checkCredentials(note); err != nil {
		return StepNote{}, err
	}
	if typed {
		if err := note.validate(); err != nil {
			return StepNote{}, err
		}
	}
	return note, nil
}

func invalidNote(raw, reason string) error {
	if containsCredential(raw) {
		return credentialRefusal("note prose")
	}
	return errors.New(reason)
}

func (n StepNote) validate() error {
	if !noteLine(n.WhatHappensNext) {
		return fmt.Errorf("owner-step block requires one nonempty what_happens_next line")
	}
	if len(n.WhatHappensNext) > maxNextBytes {
		return fmt.Errorf("owner-step what_happens_next is limited to %d bytes", maxNextBytes)
	}
	if len(n.Fields) > maxStepFields {
		return fmt.Errorf("owner-step block allows at most %d fields", maxStepFields)
	}
	for i, field := range n.Fields {
		if !noteLine(field.Label) || !noteLine(field.Value) {
			return fmt.Errorf("owner-step field %d requires single-line label and value", i+1)
		}
		if len(field.Label) > maxLabelBytes || len(field.Value) > maxValueBytes {
			return fmt.Errorf("owner-step field %d allows %d bytes for its label and %d for its value", i+1, maxLabelBytes, maxValueBytes)
		}
		switch field.Kind {
		case FieldCopy, FieldPath:
			if strings.HasPrefix(strings.TrimSpace(field.Value), "```") {
				return fmt.Errorf("owner-step field %d cannot start with a Markdown fence", i+1)
			}
		case FieldLink:
			u, err := url.Parse(field.Value)
			if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(field.Value, "<>\\ ") {
				return fmt.Errorf("owner-step field %d requires an absolute HTTP or HTTPS URL", i+1)
			}
		case FieldInline:
		default:
			return fmt.Errorf("owner-step field %d kind must be copy, link, path, or inline", i+1)
		}
	}
	if len(RenderStepFields(n.Fields, n.WhatHappensNext)) > MaxStepNoteMessageBytes {
		return fmt.Errorf("rendered owner-step fields and what_happens_next exceed %d bytes", MaxStepNoteMessageBytes)
	}
	return nil
}

func noteLine(value string) bool {
	return strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) == -1
}

var noteMarkdown = strings.NewReplacer(
	"\\", `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "{", `\{`, "}", `\}`,
	"[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "~", `\~`,
)

// RenderStepFields renders the typed portion of a validated note. Commandem's
// existing transcript renderer provides Copy on the text fences.
func RenderStepFields(fields []Field, next string) string {
	var blocks []string
	for _, field := range fields {
		label := noteMarkdown.Replace(field.Label)
		switch field.Kind {
		case FieldCopy, FieldPath:
			blocks = append(blocks, "**"+label+"**\n\n```text\n"+field.Value+"\n```")
		case FieldLink:
			blocks = append(blocks, "["+label+"](<"+field.Value+">)")
		case FieldInline:
			blocks = append(blocks, "**"+label+"** "+noteMarkdown.Replace(field.Value))
		}
	}
	if next != "" {
		blocks = append(blocks, "**What happens next**\n"+noteMarkdown.Replace(next))
	}
	return strings.Join(blocks, "\n\n")
}
