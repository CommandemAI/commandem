package match

import (
	"errors"
	"testing"
)

func TestMatch(t *testing.T) {
	names := []string{"Polaris", "polaris-docs", "Claimer", "beacon"}

	tests := []struct {
		name     string
		pattern  string
		wantIdx  int
		wantErr  bool
		errType  string // "ambiguous" | "notfound" | ""
		wantKind string // for ambiguous: "prefix" or "substring"
	}{
		{
			name:    "exact match",
			pattern: "Polaris",
			wantIdx: 0,
		},
		{
			name:    "exact match case sensitive",
			pattern: "Claimer",
			wantIdx: 2,
		},
		{
			name:    "unique prefix case insensitive",
			pattern: "clai",
			wantIdx: 2,
		},
		{
			name:    "unique prefix case insensitive beacon",
			pattern: "Bea",
			wantIdx: 3,
		},
		{
			name:    "unique substring",
			pattern: "aim",
			wantIdx: 2,
		},
		{
			name:    "unique substring case insensitive",
			pattern: "AIM",
			wantIdx: 2,
		},
		{
			name:     "ambiguous prefix",
			pattern:  "pol",
			wantIdx:  -1,
			wantErr:  true,
			errType:  "ambiguous",
			wantKind: "prefix",
		},
		{
			name:    "no match",
			pattern: "zzz",
			wantIdx: -1,
			wantErr: true,
			errType: "notfound",
		},
		{
			name:     "ambiguous substring",
			pattern:  "a",
			wantIdx:  -1,
			wantErr:  true,
			errType:  "ambiguous",
			wantKind: "substring",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			idx, err := Match(tc.pattern, names)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got index %d", tc.pattern, idx)
				}
				if idx != -1 {
					t.Errorf("index = %d on error, want -1", idx)
				}
				switch tc.errType {
				case "ambiguous":
					var ae *AmbiguousError
					if !errors.As(err, &ae) {
						t.Fatalf("expected AmbiguousError, got %T: %v", err, err)
					}
					if ae.Kind != tc.wantKind {
						t.Errorf("kind = %q, want %q", ae.Kind, tc.wantKind)
					}
					if len(ae.Candidates) < 2 {
						t.Errorf("candidates = %v, want >= 2", ae.Candidates)
					}
				case "notfound":
					var nf *NotFoundError
					if !errors.As(err, &nf) {
						t.Fatalf("expected NotFoundError, got %T: %v", err, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if idx != tc.wantIdx {
				t.Errorf("index = %d, want %d", idx, tc.wantIdx)
			}
		})
	}
}

func TestMatchEmptyNames(t *testing.T) {
	idx, err := Match("anything", nil)
	if err == nil {
		t.Fatal("expected error on empty names")
	}
	if idx != -1 {
		t.Errorf("index = %d, want -1", idx)
	}
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Errorf("expected NotFoundError on empty list, got %T", err)
	}
}

func TestMatchExactTakesPriority(t *testing.T) {
	// "go" is both an exact match and a prefix/substring of "golang".
	names := []string{"golang", "go"}
	idx, err := Match("go", names)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if idx != 1 {
		t.Errorf("exact match should win: got index %d, want 1", idx)
	}
}

func TestMatchSingleName(t *testing.T) {
	// A single-element list should always match by prefix or substring.
	names := []string{"polaris"}
	tests := []struct {
		name    string
		pattern string
		wantIdx int
	}{
		{"exact", "polaris", 0},
		{"prefix", "pol", 0},
		{"substring", "lar", 0},
		{"case-insensitive prefix", "POL", 0},
		{"case-insensitive substring", "LAR", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			idx, err := Match(tc.pattern, names)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if idx != tc.wantIdx {
				t.Errorf("index = %d, want %d", idx, tc.wantIdx)
			}
		})
	}

	// Non-matching pattern should still fail.
	_, err := Match("zzz", names)
	if err == nil {
		t.Fatal("expected error for non-matching pattern on single-name list")
	}
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Errorf("expected NotFoundError, got %T", err)
	}
}

func TestMatchPrefixBeatsSubstring(t *testing.T) {
	// When pattern matches one name by prefix and a different name only
	// by substring, the prefix match should win (prefix tier runs first).
	names := []string{"my-api-service", "api-gateway"}
	// "api" is a prefix of "api-gateway" (index 1) and a substring of
	// "my-api-service" (index 0). Prefix should win.
	idx, err := Match("api", names)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if idx != 1 {
		t.Errorf("prefix match should win over substring: got index %d, want 1", idx)
	}
}

func TestMatchEmptyPattern(t *testing.T) {
	// An empty string is a prefix and substring of every name, so it
	// should be ambiguous when multiple names exist.
	names := []string{"alpha", "beta", "gamma"}
	idx, err := Match("", names)
	if err == nil {
		t.Fatalf("expected error for empty pattern, got index %d", idx)
	}
	var ae *AmbiguousError
	if !errors.As(err, &ae) {
		t.Fatalf("expected AmbiguousError for empty pattern, got %T: %v", err, err)
	}
	if ae.Kind != "prefix" {
		t.Errorf("kind = %q, want %q (empty string is a prefix of everything)", ae.Kind, "prefix")
	}
	if len(ae.Candidates) != 3 {
		t.Errorf("candidates = %d, want 3", len(ae.Candidates))
	}

	// Single name: empty pattern should match (unique prefix).
	idx, err = Match("", []string{"solo"})
	if err != nil {
		t.Fatalf("empty pattern on single name: unexpected error: %v", err)
	}
	if idx != 0 {
		t.Errorf("index = %d, want 0", idx)
	}
}
