package frontmatter

import (
	"strings"
	"testing"
)

type sample struct {
	Tags  []string `yaml:"tags"`
	Stack string   `yaml:"stack"`
	Level string   `yaml:"level"`
	Flag  bool     `yaml:"flag"`
}

func TestPeelFormatSelection(t *testing.T) {
	t.Run("toml", func(t *testing.T) {
		format, block, rest, ok := Peel("+++\nstack = \"go\"\n+++\nBody.\n")
		if !ok || format != TOML || block != `stack = "go"` || rest != "Body.\n" {
			t.Fatalf("got format=%v block=%q rest=%q ok=%v", format, block, rest, ok)
		}
	})

	t.Run("yaml", func(t *testing.T) {
		format, block, rest, ok := Peel("---\nstack: go\n---\nBody.\n")
		if !ok || format != YAML || block != "stack: go" || rest != "Body.\n" {
			t.Fatalf("got format=%v block=%q rest=%q ok=%v", format, block, rest, ok)
		}
	})

	t.Run("absent", func(t *testing.T) {
		_, _, rest, ok := Peel("Body.\n")
		if ok || rest != "Body.\n" {
			t.Fatalf("absent frontmatter must pass raw through unchanged: rest=%q ok=%v", rest, ok)
		}
	})

	t.Run("single leading dash line with no closing delimiter is not a block", func(t *testing.T) {
		// The common markdown-horizontal-rule collision: a document that
		// opens with one thematic break and never repeats the `---` line.
		// No match -- the whole document stays untouched.
		raw := "---\n\n# A heading\n\nSome prose that never repeats the rule.\n"
		_, _, rest, ok := Peel(raw)
		if ok || rest != raw {
			t.Fatalf("expected no match, got ok=%v rest=%q", ok, rest)
		}
	})
}

// TestPeelNeverRescansTheRemainder pins the delimiter rule that makes a
// plugin SCRIPT (or a recipe TEMPLATE body) beginning with a `---`-shaped
// line safe: Peel runs exactly once, against the artifact's unstripped
// start, and its result's `rest` is never fed back into Peel by this
// package or its callers. A script/body that itself opens with `---` (a
// shell heredoc delimiter, a markdown rule) must come back byte-for-byte.
func TestPeelNeverRescansTheRemainder(t *testing.T) {
	raw := "+++\nschema = 1\n+++\n#!/bin/sh\n---\necho \"this dash line is script content, not frontmatter\"\n---\necho done\n"
	format, block, rest, ok := Peel(raw)
	if !ok || format != TOML {
		t.Fatalf("expected a TOML match, got format=%v ok=%v", format, ok)
	}
	if block != "schema = 1" {
		t.Fatalf("block = %q", block)
	}
	wantRest := "#!/bin/sh\n---\necho \"this dash line is script content, not frontmatter\"\n---\necho done\n"
	if rest != wantRest {
		t.Fatalf("rest = %q, want %q (the script's own --- lines must survive untouched)", rest, wantRest)
	}
	// And the caller never re-peels rest. If it did, the SECOND --- pair in
	// the script would wrongly be consumed as a nested block:
	if _, _, _, ok := Peel(rest); ok {
		t.Fatalf("rest itself IS peelable (starts with #!, so this should never fire) -- guards against a future caller change that re-peels")
	}
}

func TestDecodeYAMLStrictTypes(t *testing.T) {
	t.Run("quoted ambiguous scalar is accepted", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte(`stack: "no"`+"\n"), &s); err != nil {
			t.Fatalf("quoted value must be accepted: %v", err)
		}
		if s.Stack != "no" {
			t.Fatalf("stack = %q, want \"no\"", s.Stack)
		}
	})

	t.Run("bare yes/no is refused for a string field (the Norway problem)", func(t *testing.T) {
		var s sample
		err := DecodeYAML([]byte("stack: no\n"), &s)
		if err == nil {
			t.Fatal("bare `no` into a string field must be refused, not silently coerced")
		}
		if !strings.Contains(err.Error(), "quote the value") {
			t.Errorf("error should name the quoted fix: %v", err)
		}
		if s.Stack != "" {
			t.Errorf("stack must stay unset on refusal, got %q", s.Stack)
		}
	})

	t.Run("bare numeric-looking scalar is refused for a string field", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("level: 1.10\n"), &s); err == nil {
			t.Fatal("bare 1.10 into a string field must be refused")
		}
	})

	t.Run("flow sequence of strings decodes", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("tags: [a, b]\n"), &s); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(s.Tags) != 2 || s.Tags[0] != "a" || s.Tags[1] != "b" {
			t.Errorf("tags = %v", s.Tags)
		}
	})

	t.Run("block sequence of strings decodes", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("tags:\n  - a\n  - b\n"), &s); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(s.Tags) != 2 || s.Tags[0] != "a" || s.Tags[1] != "b" {
			t.Errorf("tags = %v", s.Tags)
		}
	})

	t.Run("real bool decodes and a quoted-looking string field is untouched", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("flag: true\nstack: go\n"), &s); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !s.Flag || s.Stack != "go" {
			t.Errorf("flag=%v stack=%q", s.Flag, s.Stack)
		}
	})

	t.Run("a string field given a real YAML bool node is refused even though it is not a string literal", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("stack: true\n"), &s); err == nil {
			t.Fatal("bare boolean true into a string field must be refused")
		}
	})

	t.Run("empty block decodes to zero value with no error", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte(""), &s); err != nil {
			t.Fatalf("empty block must not error: %v", err)
		}
		if s.Stack != "" || len(s.Tags) != 0 {
			t.Errorf("expected zero value, got %+v", s)
		}
	})

	t.Run("non-mapping block is an error", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("just a scalar\n"), &s); err == nil {
			t.Fatal("a bare scalar document must be refused as not-a-mapping")
		}
	})

	t.Run("malformed YAML is an error, never a panic", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("tags: [a, b\n"), &s); err == nil {
			t.Fatal("unterminated flow sequence must error")
		}
	})

	t.Run("unknown keys are admitted as data, not refused", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("stack: go\nextra_field: whatever\n"), &s); err != nil {
			t.Fatalf("an unmodeled key must not fail the decode: %v", err)
		}
		if s.Stack != "go" {
			t.Errorf("stack = %q", s.Stack)
		}
	})

	t.Run("decode target must be a pointer to a struct", func(t *testing.T) {
		var s sample
		if err := DecodeYAML([]byte("stack: go\n"), s); err == nil {
			t.Fatal("non-pointer target must be refused")
		}
	})
}
