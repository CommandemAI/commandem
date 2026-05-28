package main

import "testing"

func TestDequeueQueueLineTable(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantItem string
		wantRest string
		wantOK   bool
	}{
		{
			name:     "single line",
			content:  "make test",
			wantItem: "make test",
			wantRest: "",
			wantOK:   true,
		},
		{
			name:     "multiple lines returns first",
			content:  "first\nsecond\nthird",
			wantItem: "first",
			wantRest: "second\nthird",
			wantOK:   true,
		},
		{
			name:     "blank lines skipped",
			content:  "\n\nactual line\nafter",
			wantItem: "actual line",
			wantRest: "\n\nafter",
			wantOK:   true,
		},
		{
			name:     "comment lines skipped",
			content:  "# this is a comment\nreal task\nmore",
			wantItem: "real task",
			wantRest: "# this is a comment\nmore",
			wantOK:   true,
		},
		{
			name:     "mixed blanks and comments before first real line",
			content:  "\n# comment\n  \n# another\ndo stuff\nthen more",
			wantItem: "do stuff",
			wantRest: "\n# comment\n  \n# another\nthen more",
			wantOK:   true,
		},
		{
			name:     "all blank and comments returns not ok",
			content:  "\n# comment\n  \n# another\n",
			wantItem: "",
			wantRest: "\n# comment\n  \n# another\n",
			wantOK:   false,
		},
		{
			name:     "empty string",
			content:  "",
			wantItem: "",
			wantRest: "",
			wantOK:   false,
		},
		{
			name:     "trailing newline preserved in rest",
			content:  "first\nsecond\n",
			wantItem: "first",
			wantRest: "second\n",
			wantOK:   true,
		},
		{
			name:     "whitespace-only line skipped",
			content:  "   \ntask here",
			wantItem: "task here",
			wantRest: "   ",
			wantOK:   true,
		},
		{
			name:     "item is trimmed",
			content:  "  padded task  \nnext",
			wantItem: "padded task",
			wantRest: "next",
			wantOK:   true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			item, rest, ok := dequeueQueueLine(tc.content)
			if item != tc.wantItem {
				t.Errorf("item = %q, want %q", item, tc.wantItem)
			}
			if rest != tc.wantRest {
				t.Errorf("rest = %q, want %q", rest, tc.wantRest)
			}
			if ok != tc.wantOK {
				t.Errorf("ok = %v, want %v", ok, tc.wantOK)
			}
		})
	}
}

func TestLogSlugTable(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"lowercase passthrough", "polaris", "polaris"},
		{"uppercase to lowercase", "Polaris", "polaris"},
		{"mixed case", "MyProject", "myproject"},
		{"spaces become dashes", "my project", "my-project"},
		{"special characters become dashes", "foo@bar!baz", "foo-bar-baz"},
		{"digits preserved", "project123", "project123"},
		{"empty string", "", ""},
		{"unicode becomes dashes", "café", "caf-"},
		{"all special", "!@#$%", "-----"},
		{"dots and underscores become dashes", "my_project.v2", "my-project-v2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := logSlug(tc.in); got != tc.want {
				t.Errorf("logSlug(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestShortID(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want string
	}{
		{"normal UUID", "a1b2c3d4-e5f6-7890-abcd-ef1234567890", "a1b2c3d4"},
		{"no dashes short", "abcdef", "abcdef"},
		{"no dashes long truncates to 8", "abcdef1234567890", "abcdef12"},
		{"empty string", "", ""},
		{"single segment with dash", "abc-def", "abc"},
		{"leading dash not treated as split point", "-abc-def", "-abc-def"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortID(tc.id); got != tc.want {
				t.Errorf("shortID(%q) = %q, want %q", tc.id, got, tc.want)
			}
		})
	}
}
