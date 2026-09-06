package activity

import (
	"regexp"
	"strconv"
	"strings"
)

// RefSegment is one piece of a linkified string. A segment is either PLAIN
// TEXT (Project == "" and Number == 0) or a project/issue REFERENCE of the
// form "<project>#<N>" (Project + Number set). Text always holds the literal
// source span for the segment, so concatenating the Text of every segment
// LinkifyRefs returns reproduces the original input byte-for-byte -- a caller
// rendering a link for each ref never has to re-derive the surrounding prose.
type RefSegment struct {
	Text    string `json:"text"`
	Project string `json:"project,omitempty"`
	Number  int    `json:"number,omitempty"`
}

// IsRef reports whether the segment is a parsed reference (vs plain text).
func (s RefSegment) IsRef() bool { return s.Project != "" && s.Number > 0 }

// refPattern matches a "<project>#<N>" reference: a run of identifier
// characters (the project name -- letters, digits, '-' or '_', matching the
// registry's kebab-case names), a literal '#', then one or more digits.
var refPattern = regexp.MustCompile(`[A-Za-z0-9_-]+#[0-9]+`)

// LinkifyRefs splits text into a sequence of plain-text and reference
// segments. A reference is "<project>#<N>" (e.g. "commandem#42"): the project
// name is any run of letters, digits, '-' or '_', and N is a POSITIVE integer
// (issue/PR numbers start at 1, so "#0" is treated as plain text). The
// function is PURE -- no I/O, no package state mutated -- so it is safe to
// call from any render path. It never returns nil: text with no references
// yields a single plain-text segment, and "" yields an empty slice.
// Concatenating every returned segment's Text reproduces the input exactly.
func LinkifyRefs(text string) []RefSegment {
	if text == "" {
		return []RefSegment{}
	}
	segs := []RefSegment{}
	last := 0
	for _, loc := range refPattern.FindAllStringIndex(text, -1) {
		start, end := loc[0], loc[1]
		match := text[start:end]
		hash := strings.IndexByte(match, '#')
		num, err := strconv.Atoi(match[hash+1:])
		if err != nil || num <= 0 {
			// A non-positive or overflowing number is not a real reference:
			// leave `last` untouched so the match's bytes fold into the next
			// plain-text span (or the trailing one), preserving reconstruction.
			continue
		}
		if start > last {
			segs = append(segs, RefSegment{Text: text[last:start]})
		}
		segs = append(segs, RefSegment{Text: match, Project: match[:hash], Number: num})
		last = end
	}
	if last < len(text) {
		segs = append(segs, RefSegment{Text: text[last:]})
	}
	return segs
}
