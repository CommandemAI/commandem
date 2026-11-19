package activity

import (
	"reflect"
	"strings"
	"testing"
)

// TestLinkifyRefs is table-driven across the four classes the parser must get
// right: NONE (no refs / empty), SINGLE (one ref, at each position), MULTI
// (several refs, incl. adjacent), and EDGE (malformed near-refs that must stay
// plain, plus punctuation/identifier boundaries). Every case also asserts the
// round-trip invariant: joining the segments' Text reproduces the input.
func TestLinkifyRefs(t *testing.T) {
	ref := func(text, project string, n int) RefSegment {
		return RefSegment{Text: text, Project: project, Number: n}
	}
	plain := func(text string) RefSegment { return RefSegment{Text: text} }

	tests := []struct {
		name string
		in   string
		want []RefSegment
	}{
		// --- none ---
		{"none/empty", "", []RefSegment{}},
		{"none/plain", "just plain text, no refs here", []RefSegment{plain("just plain text, no refs here")}},

		// --- single ---
		{"single/mid", "see commandem#42 for details", []RefSegment{
			plain("see "), ref("commandem#42", "commandem", 42), plain(" for details"),
		}},
		{"single/at-start", "commandem#1 landed", []RefSegment{
			ref("commandem#1", "commandem", 1), plain(" landed"),
		}},
		{"single/at-end", "fixed in beacon#7", []RefSegment{
			plain("fixed in "), ref("beacon#7", "beacon", 7),
		}},
		{"single/whole", "commandem#123", []RefSegment{ref("commandem#123", "commandem", 123)}},
		{"single/hyphen-underscore-project", "landed my-proj_2#12 today", []RefSegment{
			plain("landed "), ref("my-proj_2#12", "my-proj_2", 12), plain(" today"),
		}},

		// --- multi ---
		{"multi/two", "commandem#1 and beacon#2", []RefSegment{
			ref("commandem#1", "commandem", 1), plain(" and "), ref("beacon#2", "beacon", 2),
		}},
		{"multi/adjacent", "a#1b#2", []RefSegment{
			ref("a#1", "a", 1), ref("b#2", "b", 2),
		}},
		{"multi/three-with-punct", "(commandem#3, beacon#4; sampletool#5)", []RefSegment{
			plain("("), ref("commandem#3", "commandem", 3), plain(", "),
			ref("beacon#4", "beacon", 4), plain("; "), ref("sampletool#5", "sampletool", 5), plain(")"),
		}},

		// --- edge ---
		{"edge/no-project", "#42 is a count", []RefSegment{plain("#42 is a count")}},
		{"edge/no-number", "see commandem# here", []RefSegment{plain("see commandem# here")}},
		{"edge/non-digit-suffix", "commandem#abc", []RefSegment{plain("commandem#abc")}},
		{"edge/zero-number", "commandem#0 skipped", []RefSegment{plain("commandem#0 skipped")}},
		{"edge/trailing-char", "commandem#42x", []RefSegment{
			ref("commandem#42", "commandem", 42), plain("x"),
		}},
		{"edge/leading-zeros", "beacon#007", []RefSegment{ref("beacon#007", "beacon", 7)}},
		{"edge/skipped-then-valid", "commandem#0 and beacon#2", []RefSegment{
			plain("commandem#0 and "), ref("beacon#2", "beacon", 2),
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := LinkifyRefs(tc.in)
			if got == nil {
				t.Fatalf("LinkifyRefs returned nil (must never be nil)")
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("LinkifyRefs(%q)\n  got:  %+v\n  want: %+v", tc.in, got, tc.want)
			}
			// Round-trip: the segments must reconstruct the input byte-for-byte.
			var sb strings.Builder
			for _, s := range got {
				sb.WriteString(s.Text)
			}
			if sb.String() != tc.in {
				t.Errorf("round-trip mismatch for %q: got %q", tc.in, sb.String())
			}
			// IsRef must agree with the presence of Project+Number.
			for _, s := range got {
				if s.IsRef() != (s.Project != "" && s.Number > 0) {
					t.Errorf("IsRef disagrees for segment %+v", s)
				}
			}
		})
	}
}
